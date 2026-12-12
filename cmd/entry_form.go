package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/derethil/carbon/internal/config/section"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

type entryDraft struct {
	values    workforce.EntryValues
	customer  workforce.CachedChoice
	service   workforce.CachedChoice
	confirmed bool
}

func readWorkforceEntry(ctx context.Context, cmd *cli.Command, options *entryOptions, defaults section.EntryConfig) (entryDraft, error) {
	dateText, hoursText := time.Now().Format(time.DateOnly), defaults.Hours
	var notes string
	navigation := entryNavigation{ctx: ctx}
	dateField, err := entryInput(cmd, "date", "Work date (YYYY-MM-DD)", &dateText, &navigation.goingBack, parseEntryDate)
	if err != nil {
		return entryDraft{}, err
	}
	hoursField, err := entryInput(cmd, "hours", "Hours (8, 7.5, or 7:30)", &hoursText, &navigation.goingBack, parseEntryMinutes)
	if err != nil {
		return entryDraft{}, err
	}
	noteField, err := entryNoteInput(cmd, &notes, &navigation.goingBack)
	if err != nil {
		return entryDraft{}, err
	}

	if err := options.open(ctx, cmd); err != nil {
		return entryDraft{}, err
	}

	draft := entryDraft{confirmed: cmd.Bool("yes")}
	customerField, serviceField, err := entryChoiceFields(cmd, options, defaults, &draft, &navigation)
	if err != nil {
		return entryDraft{}, err
	}
	var confirmation huh.Field
	if !draft.confirmed {
		navigation.confirmed = &draft.confirmed
		confirmation = huh.NewConfirm().Title("Save this time entry in Workforce?").
			Affirmative("Save").Negative("Cancel").Inline(true).Value(&draft.confirmed)
	}

	var groups []*huh.Group
	for _, field := range []huh.Field{dateField, hoursField, customerField, serviceField, noteField, confirmation} {
		if field != nil {
			groups = append(groups, huh.NewGroup(field))
		}
	}
	if len(groups) > 0 {
		if err := navigation.run(huh.NewForm(groups...)); err != nil {
			return entryDraft{}, err
		}
	}

	date, err := parseEntryDate(strings.TrimSpace(dateText))
	if err != nil {
		return entryDraft{}, err
	}
	minutes, err := parseEntryMinutes(strings.TrimSpace(hoursText))
	if err != nil {
		return entryDraft{}, err
	}
	draft.values = workforce.EntryValues{
		Date:     date,
		Minutes:  minutes,
		Customer: draft.customer.Value,
		Service:  draft.service.Value,
		Notes:    strings.TrimSpace(notes),
	}
	return draft, nil
}

var refreshEntryChoice = workforce.CachedChoice{Label: "Refresh options from Workforce"}

func entryChoiceFields(cmd *cli.Command, options *entryOptions, defaults section.EntryConfig, draft *entryDraft, navigation *entryNavigation) (huh.Field, huh.Field, error) {
	employer := options.live.employer
	lastCustomer := options.cache.LastCustomer(employer)
	var customer, service workforce.CachedChoice
	customerField := huh.NewSelect[workforce.CachedChoice]().Title("Customer").Height(9)
	serviceField := huh.NewSelect[workforce.CachedChoice]().Title("Service").Height(9)
	serviceFlag := cmd.IsSet("service")

	var serviceChoices []workforce.CachedChoice
	servicesCached := false
	showServices := func() {
		setEntryChoices(serviceField, &service, serviceChoices, defaults.Service, workforce.CachedChoice{}, servicesCached)
	}
	useCustomer := func(choice workforce.CachedChoice, choices []workforce.CachedChoice, cached bool) error {
		if serviceFlag {
			selected, err := entryChoiceFromFlag("service", cmd.String("service"), choices)
			if err != nil {
				return err
			}
			draft.service = selected
		}
		draft.customer = choice
		serviceChoices, servicesCached = choices, cached
		if !serviceFlag {
			showServices()
		}
		return nil
	}
	loadCustomer := func(choice workforce.CachedChoice) error {
		if choice == draft.customer {
			return nil
		}
		list := options.cache.Services(employer, choice)
		if !serviceFlag && !list.Stale(time.Now()) {
			return useCustomer(choice, list.Choices, true)
		}
		return navigation.load(func(ctx context.Context) ([]workforce.EntryChoice, error) {
			return options.servicesFor(ctx, choice)
		}, func(choices []workforce.CachedChoice) error {
			return useCustomer(choice, choices, false)
		})
	}

	customerList := options.cache.Customers(employer)
	customersCached := !cmd.IsSet("customer") && !customerList.Stale(time.Now())
	customerChoices := customerList.Choices
	showCustomers := func() {
		setEntryChoices(customerField, &customer, customerChoices, defaults.Customer, lastCustomer, customersCached)
	}
	loadCustomers := func(refresh bool) error {
		return navigation.load(func(ctx context.Context) ([]workforce.EntryChoice, error) {
			return options.customers(ctx, refresh)
		}, func(choices []workforce.CachedChoice) error {
			customerChoices, customersCached = choices, false
			if refresh {
				showCustomers()
				return errors.New("choose a customer from the current Workforce list")
			}
			return nil
		})
	}

	if !customersCached {
		if err := loadCustomers(false); err != nil {
			return nil, nil, err
		}
	}

	var customerPrompt, servicePrompt huh.Field
	if cmd.IsSet("customer") {
		selected, err := entryChoiceFromFlag("customer", cmd.String("customer"), customerChoices)
		if err != nil {
			return nil, nil, err
		}
		if err := loadCustomer(selected); err != nil {
			return nil, nil, err
		}
	} else {
		showCustomers()
		customerPrompt = customerField.Validate(navigation.validateChoice(func(choice workforce.CachedChoice) error {
			if choice.Value == "" && choice != refreshEntryChoice {
				return errors.New("choose a customer")
			}
			if customersCached || choice == refreshEntryChoice {
				if err := loadCustomers(choice == refreshEntryChoice); err != nil {
					return err
				}
			}
			if !slices.Contains(customerChoices, choice) {
				showCustomers()
				return errors.New("choose a customer from the current Workforce list")
			}
			return loadCustomer(choice)
		}))
	}

	if !serviceFlag {
		servicePrompt = serviceField.Validate(navigation.validateChoice(func(choice workforce.CachedChoice) error {
			if choice.Value == "" && choice != refreshEntryChoice {
				return errors.New("choose a service")
			}
			if servicesCached || choice == refreshEntryChoice {
				customer := draft.customer
				if err := navigation.load(func(ctx context.Context) ([]workforce.EntryChoice, error) {
					return options.servicesFor(ctx, customer)
				}, func(choices []workforce.CachedChoice) error {
					serviceChoices, servicesCached = choices, false
					if !slices.Contains(choices, choice) {
						showServices()
						return errors.New("choose a service from the current Workforce list")
					}
					return nil
				}); err != nil {
					return err
				}
			}
			if !slices.Contains(serviceChoices, choice) {
				showServices()
				return errors.New("choose a service from the current Workforce list")
			}
			draft.service = choice
			return nil
		}))
	}

	return customerPrompt, servicePrompt, nil
}

func setEntryChoices(field *huh.Select[workforce.CachedChoice], value *workforce.CachedChoice, choices []workforce.CachedChoice, preset string, lastChoice workforce.CachedChoice, cached bool) {
	var options []huh.Option[workforce.CachedChoice]
	index := entryDefaultIndex(choices, preset)
	if preset == "" && lastChoice.Value != "" {
		if lastIndex := slices.Index(choices, lastChoice); lastIndex >= 0 {
			index = lastIndex
		}
	}
	var selected workforce.CachedChoice
	if index < 0 {
		options = append(options, huh.NewOption("Choose an option", selected))
	} else {
		selected = choices[index]
	}
	if cached {
		options = append(options, huh.NewOption(refreshEntryChoice.Label, refreshEntryChoice))
	}
	for _, choice := range choices {
		options = append(options, huh.NewOption(choice.Label, choice))
	}
	field.Options(options...)
	*value = selected
	field.Value(value)
}
