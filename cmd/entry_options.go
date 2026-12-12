package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

func readEntryOptionCache(ctx context.Context, cmd *cli.Command) (*workforce.OptionCache, error) {
	cache, err := workforce.ReadOptionCache(config.CacheDir, config.FromContext(ctx).Workforce.Profile)
	if err != nil {
		if cache == nil {
			return nil, err
		}
		fmt.Fprintln(cmd.ErrWriter, err)
	}
	return cache, nil
}

type entryLookup struct {
	form      *workforce.EntryForm
	employer  string
	customers []workforce.EntryChoice
	err       error
}

type entryOptions struct {
	browser      workforce.Browser
	cache        *workforce.OptionCache
	pending      <-chan entryLookup
	stop         func()
	live         *entryLookup
	cacheChanged bool
}

func startEntryOptions(ctx context.Context, browser workforce.Browser, cache *workforce.OptionCache) *entryOptions {
	ctx, cancel := context.WithCancel(ctx)
	pending := make(chan entryLookup)
	done := make(chan struct{})
	refreshCustomers := cache.Customers(cache.LastEmployer()).Stale(time.Now())
	go func() {
		defer close(done)
		result := loadEntryOptions(ctx, browser, refreshCustomers)
		select {
		case pending <- result:
		case <-ctx.Done():
			if result.form != nil {
				result.form.Close()
			}
		}
	}()
	stop := func() {
		cancel()
		<-done
	}
	return &entryOptions{browser: browser, cache: cache, pending: pending, stop: stop}
}

func loadEntryOptions(ctx context.Context, browser workforce.Browser, refreshCustomers bool) entryLookup {
	form, err := browser.OpenTimeEntry(ctx)
	if err != nil {
		return entryLookup{err: err}
	}
	return readEntryOptions(ctx, form, refreshCustomers)
}

func readEntryOptions(ctx context.Context, form *workforce.EntryForm, refreshCustomers bool) entryLookup {
	employer, err := form.Employer()
	if err != nil {
		form.Close()
		return entryLookup{err: err}
	}
	result := entryLookup{form: form, employer: employer}
	if refreshCustomers {
		// A failed prefetch is retried in the foreground when the list is needed.
		result.customers, _ = form.Customers(ctx)
	}
	return result
}

func (o *entryOptions) Close() {
	if o.live != nil {
		o.live.form.Close()
	}
	if o.stop != nil {
		o.stop()
	}
}

func (o *entryOptions) open(ctx context.Context, cmd *cli.Command) error {
	if o.live != nil {
		return nil
	}
	stop := cliutil.StartProgress(cmd.Writer, "Opening Workforce time entry")
	err := o.wait(ctx)
	stop()
	if errors.Is(err, workforce.ErrSignInRequired) {
		return o.signIn(ctx, cmd)
	}
	return err
}

func (o *entryOptions) wait(ctx context.Context) error {
	if o.live != nil {
		return nil
	}
	select {
	case result := <-o.pending:
		if result.err != nil {
			return result.err
		}
		o.live = &result
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (o *entryOptions) signIn(ctx context.Context, cmd *cli.Command) error {
	page, err := signInForTimeEntries(ctx, cmd, o.browser)
	if err != nil {
		return err
	}
	form, err := page.OpenEntryForm()
	if err != nil {
		return err
	}
	result := readEntryOptions(ctx, form, false)
	if result.err != nil {
		return result.err
	}
	o.live = &result
	return nil
}

func (o *entryOptions) customers(ctx context.Context, refresh bool) ([]workforce.EntryChoice, error) {
	choices := o.live.customers
	o.live.customers = nil
	if refresh || len(choices) == 0 {
		var err error
		choices, err = o.live.form.Customers(ctx)
		if err != nil {
			return nil, err
		}
	}
	o.cache.RecordCustomers(o.live.employer, choices, time.Now())
	o.cacheChanged = true
	return choices, nil
}

func (o *entryOptions) servicesFor(ctx context.Context, choice workforce.CachedChoice) ([]workforce.EntryChoice, error) {
	customers, err := o.customers(ctx, true)
	if err != nil {
		return nil, err
	}
	customer, found := findLiveChoice(customers, choice)
	if !found {
		return nil, fmt.Errorf("customer %q is no longer in the Workforce list", choice.Label)
	}
	if err := o.live.form.SelectCustomer(ctx, customer); err != nil {
		return nil, err
	}
	choices, err := o.live.form.Services(ctx)
	if err != nil {
		return nil, err
	}
	o.cache.RecordServices(o.live.employer, workforce.CacheChoice(customer), choices, time.Now())
	o.cacheChanged = true
	return choices, nil
}

func (o *entryOptions) saveCache(cmd *cli.Command) {
	if o.cacheChanged {
		if err := o.cache.Save(); err != nil {
			fmt.Fprintf(cmd.ErrWriter, "Could not save Workforce option cache: %v\n", err)
		}
	}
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
