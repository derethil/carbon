package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config/section"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

type entryLookup struct {
	form      *workforce.EntryForm
	employer  string
	customers []workforce.EntryChoice
	err       error
}

type entryOptions struct {
	browser           workforce.Browser
	cache             *workforce.OptionCache
	pending           <-chan entryLookup
	live              *entryLookup
	customersRecorded bool
}

func startEntryOptions(ctx context.Context, browser workforce.Browser, cache *workforce.OptionCache) *entryOptions {
	pending := make(chan entryLookup)
	refreshCustomers := cache.Customers(cache.LastEmployer()).Stale(time.Now())
	go func() {
		result := loadEntryOptions(ctx, browser, refreshCustomers)
		select {
		case pending <- result:
		case <-ctx.Done():
			if result.form != nil {
				result.form.Close()
			}
		}
	}()
	return &entryOptions{browser: browser, cache: cache, pending: pending}
}

func loadEntryOptions(ctx context.Context, browser workforce.Browser, refreshCustomers bool) entryLookup {
	form, err := browser.OpenTimeEntry(ctx)
	if err != nil {
		return entryLookup{err: err}
	}
	employer, err := form.Employer()
	if err != nil {
		form.Close()
		return entryLookup{err: err}
	}
	result := entryLookup{form: form, employer: employer}
	if refreshCustomers {
		// A failed prefetch is retried in the foreground when the list is needed.
		result.customers, _ = form.Customers()
	}
	return result
}

func (o *entryOptions) Close() {
	if o.live != nil {
		o.live.form.Close()
	}
}

func (o *entryOptions) customerChoices(ctx context.Context, cmd *cli.Command) (*entryLookup, error) {
	if o.live == nil {
		stop := cliutil.StartProgress(cmd.Writer, "Opening Workforce time entry")
		var result entryLookup
		select {
		case result = <-o.pending:
		case <-ctx.Done():
			stop()
			return nil, ctx.Err()
		}
		stop()
		if errors.Is(result.err, workforce.ErrSignInRequired) {
			if err := signInForTimeEntries(ctx, cmd, o.browser); err != nil {
				return nil, err
			}
			form, err := o.browser.OpenTimeEntry(ctx)
			if err != nil {
				return nil, err
			}
			employer, err := form.Employer()
			if err != nil {
				form.Close()
				return nil, err
			}
			result = entryLookup{form: form, employer: employer}
		}
		if result.err != nil {
			return nil, result.err
		}
		o.live = &result
	}
	if len(o.live.customers) == 0 {
		customers, err := o.live.form.Customers()
		if err != nil {
			return nil, err
		}
		o.live.customers = customers
	}
	if !o.customersRecorded {
		o.cache.RecordCustomers(o.live.employer, o.live.customers, time.Now())
		o.customersRecorded = true
		o.saveCache(cmd)
	}
	return o.live, nil
}

type entryServiceOptions struct {
	form            *workforce.EntryForm
	customer        workforce.EntryChoice
	choices         []workforce.EntryChoice
	customerChanged bool
}

func (o *entryOptions) servicesFor(ctx context.Context, cmd *cli.Command, customer workforce.CachedChoice, employer, customerDefault string) (entryServiceOptions, error) {
	live, err := o.customerChoices(ctx, cmd)
	if err != nil {
		return entryServiceOptions{}, err
	}
	selected, found := findLiveChoice(live.customers, customer)
	employerChanged := employer != live.employer
	customerChanged := !found || employerChanged
	if customerChanged {
		if employerChanged {
			fmt.Fprintln(cmd.Writer, "The Workforce employer changed. Choose a customer for the current employer.")
		} else {
			fmt.Fprintln(cmd.Writer, "The selected customer is no longer in Workforce. Choose again.")
		}
		customer, _, err = chooseEntryOption(ctx, cmd, "Customer", liveOptions(live.customers), customerDefault, false)
		if err != nil {
			return entryServiceOptions{}, err
		}
		selected, _ = findLiveChoice(live.customers, customer)
	}
	if err := live.form.SelectCustomer(selected); err != nil {
		return entryServiceOptions{}, err
	}
	services, err := live.form.Services()
	if err != nil {
		return entryServiceOptions{}, err
	}
	o.cache.RecordServices(live.employer, customer, services, time.Now())
	o.saveCache(cmd)
	return entryServiceOptions{form: live.form, customer: selected, choices: services, customerChanged: customerChanged}, nil
}

func (o *entryOptions) chooseCustomer(ctx context.Context, cmd *cli.Command, preset string) (workforce.CachedChoice, string, error) {
	employer := o.cache.LastEmployer()
	if cached := o.cache.Customers(employer); !cmd.IsSet("customer") && !cached.Stale(time.Now()) {
		choice, refresh, err := chooseEntryOption(ctx, cmd, "Customer", cached.Choices, preset, true)
		if err != nil || !refresh {
			return choice, employer, err
		}
	}
	live, err := o.customerChoices(ctx, cmd)
	if err != nil {
		return workforce.CachedChoice{}, "", err
	}
	choices := liveOptions(live.customers)
	if cmd.IsSet("customer") {
		choice, err := entryChoiceFromFlag("customer", cmd.String("customer"), choices)
		return choice, live.employer, err
	}
	choice, _, err := chooseEntryOption(ctx, cmd, "Customer", choices, preset, false)
	return choice, live.employer, err
}

func (o *entryOptions) chooseService(ctx context.Context, cmd *cli.Command, customer workforce.CachedChoice, employer string, defaults section.EntryConfig) (workforce.CachedChoice, entryServiceOptions, error) {
	if cached := o.cache.Services(employer, customer); !cmd.IsSet("service") && !cached.Stale(time.Now()) {
		choice, refresh, err := chooseEntryOption(ctx, cmd, "Service", cached.Choices, defaults.Service, true)
		if err != nil || !refresh {
			return choice, entryServiceOptions{}, err
		}
	}

	live, err := o.servicesFor(ctx, cmd, customer, employer, defaults.Customer)
	if err != nil {
		return workforce.CachedChoice{}, entryServiceOptions{}, err
	}
	choices := liveOptions(live.choices)
	if cmd.IsSet("service") {
		choice, err := entryChoiceFromFlag("service", cmd.String("service"), choices)
		return choice, live, err
	}
	choice, _, err := chooseEntryOption(ctx, cmd, "Service", choices, defaults.Service, false)
	return choice, live, err
}

func (o *entryOptions) saveCache(cmd *cli.Command) {
	if err := o.cache.Save(); err != nil {
		fmt.Fprintf(cmd.ErrWriter, "Could not save Workforce option cache: %v\n", err)
	}
}

func chooseEntryOption(ctx context.Context, cmd *cli.Command, label string, choices []workforce.CachedChoice, preset string, refresh bool) (workforce.CachedChoice, bool, error) {
	index := entryDefaultIndex(choices, preset)
	if index < 0 && preset != "" {
		fmt.Fprintf(cmd.Writer, "Default %s %q is unavailable or ambiguous. Choose an option.\n", strings.ToLower(label), preset)
	}

	labels := make([]string, 0, len(choices)+1)
	if refresh {
		labels = append(labels, "Refresh options from Workforce")
		if index >= 0 {
			index++
		}
	}
	for _, choice := range choices {
		labels = append(labels, choice.Label)
	}
	i, err := cliutil.PromptForChoice(ctx, label, labels, index)
	if err != nil {
		return workforce.CachedChoice{}, false, err
	}
	if refresh {
		if i == 0 {
			return workforce.CachedChoice{}, true, nil
		}
		i--
	}
	return choices[i], false, nil
}

func entryChoiceFromFlag(flag, value string, choices []workforce.CachedChoice) (workforce.CachedChoice, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return workforce.CachedChoice{}, fmt.Errorf("--%s: enter a value", flag)
	}
	index := entryDefaultIndex(choices, value)
	if index < 0 {
		return workforce.CachedChoice{}, fmt.Errorf("--%s: %q is unavailable or ambiguous in Workforce", flag, value)
	}
	return choices[index], nil
}

func entryDefaultIndex(choices []workforce.CachedChoice, preset string) int {
	if preset == "" {
		if len(choices) == 1 {
			return 0
		}
		return -1
	}

	labelIndex, valueIndex := -1, -1
	labels, values := 0, 0
	for i, choice := range choices {
		if choice.Label == preset {
			labelIndex = i
			labels++
		}
		if strings.EqualFold(choice.Value, preset) {
			valueIndex = i
			values++
		}
	}
	if labels == 1 {
		return labelIndex
	}
	if labels == 0 && values == 1 {
		return valueIndex
	}
	return -1
}

func liveOptions(choices []workforce.EntryChoice) []workforce.CachedChoice {
	result := make([]workforce.CachedChoice, len(choices))
	for i, choice := range choices {
		result[i] = workforce.CacheChoice(choice)
	}
	return result
}

func findLiveChoice(choices []workforce.EntryChoice, selected workforce.CachedChoice) (workforce.EntryChoice, bool) {
	for _, choice := range choices {
		if workforce.CacheChoice(choice) == selected {
			return choice, true
		}
	}
	return workforce.EntryChoice{}, false
}
