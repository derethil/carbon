package cmd

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

type entryDraft struct {
	values    workforce.EntryValues
	customer  workforce.CachedChoice
	service   workforce.CachedChoice
	confirmed bool
}

type entryDefaults struct {
	date, hours, notes          string
	customer, service           string
	customerLabel, serviceLabel string
	editing                     bool
}

func (d entryDefaults) choiceIndex(choices []workforce.CachedChoice, value, label string) int {
	if !d.editing {
		return entryDefaultIndex(choices, value)
	}

	// The editor may show a short project name while the table includes its parent.
	var byValue, byLabel []int
	for i, choice := range choices {
		if choice.Value == value {
			byValue = append(byValue, i)
			if label != value && choice.Label == label {
				byLabel = append(byLabel, i)
			}
		}
	}
	if len(byLabel) == 1 {
		return byLabel[0]
	}
	if len(byValue) == 1 {
		return byValue[0]
	}
	return -1
}

func readWorkforceEntry(ctx context.Context, cmd *cli.Command, options *entryOptions, defaults entryDefaults) (entryDraft, error) {
	dateText, hoursText, notes := defaults.date, defaults.hours, defaults.notes
	navigation := entryNavigation{ctx: ctx}
	dateField, err := entryDateInput(cmd, &dateText, &navigation.goingBack)
	if err != nil {
		return entryDraft{}, err
	}
	hoursField, err := entryInput(cmd, "hours", "Hours (8, 7.5, or 7:30)", &hoursText, &navigation.goingBack, parseEntryMinutes)
	if err != nil {
		return entryDraft{}, err
	}
	noteField, err := entryNoteInput(cmd, &notes, &navigation.goingBack, defaults.editing)
	if err != nil {
		return entryDraft{}, err
	}

	draft := entryDraft{confirmed: cmd.Bool("yes")}
	customerField := huh.NewSelect[workforce.CachedChoice]().Title("Customer").Height(9)
	serviceField := huh.NewSelect[workforce.CachedChoice]().Title("Service").Height(9)
	prepare := func(ctx context.Context) (func(), error) {
		choices, err := readInitialEntryChoices(ctx, cmd, options, defaults.editing)
		if err != nil {
			return nil, err
		}
		return func() {
			configureEntryChoices(cmd, options, defaults, &draft, &navigation, customerField, serviceField, choices)
		}, nil
	}

	var loading *huh.Group
	if options.live == nil && os.Getenv("TERM") != "dumb" && (dateField != nil || hoursField != nil) {
		preparation := &entryPreparation{
			field: huh.NewNote().Title("Loading Workforce options…"),
			read:  prepare,
			signIn: func() error {
				return options.signIn(ctx, cmd)
			},
		}
		navigation.preparation = preparation
		loading = huh.NewGroup(preparation.field).WithHideFunc(func() bool { return preparation.ready })
	} else {
		if err := options.open(ctx, cmd); err != nil {
			return entryDraft{}, err
		}
		apply, err := prepare(ctx)
		if err != nil {
			return entryDraft{}, err
		}
		apply()
	}
	var confirmation huh.Field
	if !draft.confirmed {
		navigation.confirmed = &draft.confirmed
		question := "Save this time entry in Workforce?"
		if defaults.editing {
			question = "Save changes to this Workforce entry?"
		}
		confirmation = huh.NewConfirm().Title(question).
			Affirmative("Save").Negative("Cancel").Inline(true).Value(&draft.confirmed)
	}

	var groups []*huh.Group
	for _, field := range []huh.Field{dateField, hoursField} {
		if field != nil {
			groups = append(groups, huh.NewGroup(field))
		}
	}
	if loading != nil {
		groups = append(groups, loading)
	}
	if !cmd.IsSet("customer") {
		groups = append(groups, huh.NewGroup(customerField))
	}
	if !cmd.IsSet("service") {
		groups = append(groups, huh.NewGroup(serviceField))
	}
	for _, field := range []huh.Field{noteField, confirmation} {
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
	if !defaults.editing {
		notes = strings.TrimSpace(notes)
	}
	draft.values = workforce.EntryValues{
		Date:     date,
		Minutes:  minutes,
		Customer: draft.customer.Value,
		Service:  draft.service.Value,
		Notes:    notes,
	}
	return draft, nil
}

var refreshEntryChoice = workforce.CachedChoice{Label: "Refresh options from Workforce"}

type initialEntryChoices struct {
	lastCustomer, selectedCustomer  workforce.CachedChoice
	customer, service               workforce.CachedChoice
	customers, services             []workforce.CachedChoice
	customersCached, servicesCached bool
}

func readInitialEntryChoices(ctx context.Context, cmd *cli.Command, options *entryOptions, editing bool) (initialEntryChoices, error) {
	var choices initialEntryChoices
	if err := options.wait(ctx); err != nil {
		return choices, err
	}
	employer := options.live.employer
	if !editing {
		choices.lastCustomer = options.cache.LastCustomer(employer)
	}
	list := options.cache.Customers(employer)
	choices.customers, choices.customersCached = list.Choices, !editing && !cmd.IsSet("customer") && !list.Stale(time.Now())
	if !choices.customersCached {
		customers, err := options.customers(ctx, false)
		if err != nil {
			return choices, err
		}
		choices.customers = liveOptions(customers)
		if editing {
			for _, customer := range customers {
				if customer.Selected {
					if choices.selectedCustomer.Value != "" {
						choices.selectedCustomer = workforce.CachedChoice{}
						break
					}
					choices.selectedCustomer = workforce.CacheChoice(customer)
				}
			}
		}
	}
	if !cmd.IsSet("customer") {
		return choices, nil
	}
	customer, err := entryChoiceFromFlag("customer", cmd.String("customer"), choices.customers)
	if err != nil {
		return choices, err
	}
	choices.customer = customer
	services := options.cache.Services(employer, customer)
	if !cmd.IsSet("service") && !services.Stale(time.Now()) {
		choices.services, choices.servicesCached = services.Choices, true
		return choices, nil
	}
	live, err := options.servicesFor(ctx, customer)
	if err != nil {
		return choices, err
	}
	choices.services = liveOptions(live)
	if cmd.IsSet("service") {
		choices.service, err = entryChoiceFromFlag("service", cmd.String("service"), choices.services)
	}
	return choices, err
}

func configureEntryChoices(
	cmd *cli.Command, options *entryOptions, defaults entryDefaults, draft *entryDraft, navigation *entryNavigation,
	customerField, serviceField *huh.Select[workforce.CachedChoice], initial initialEntryChoices,
) {
	employer := options.live.employer
	var customer, service workforce.CachedChoice
	serviceFlag := cmd.IsSet("service")

	draft.customer, draft.service = initial.customer, initial.service
	serviceChoices, servicesCached := initial.services, initial.servicesCached
	showServices := func() {
		index := defaults.choiceIndex(serviceChoices, defaults.service, defaults.serviceLabel)
		setEntryChoices(serviceField, &service, serviceChoices, index, servicesCached)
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

	customerChoices, customersCached := initial.customers, initial.customersCached
	showCustomers := func() {
		index := defaults.choiceIndex(customerChoices, defaults.customer, defaults.customerLabel)
		if defaults.editing && initial.selectedCustomer.Value == defaults.customer {
			if selected := slices.Index(customerChoices, initial.selectedCustomer); selected >= 0 {
				index = selected
			}
		}
		if defaults.customer == "" && initial.lastCustomer.Value != "" {
			if last := slices.Index(customerChoices, initial.lastCustomer); last >= 0 {
				index = last
			}
		}
		setEntryChoices(customerField, &customer, customerChoices, index, customersCached)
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

	if !cmd.IsSet("customer") {
		showCustomers()
		customerField.Validate(navigation.validateChoice(func(choice workforce.CachedChoice) error {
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
		if cmd.IsSet("customer") {
			showServices()
		}
		serviceField.Validate(navigation.validateChoice(func(choice workforce.CachedChoice) error {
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

}

func setEntryChoices(field *huh.Select[workforce.CachedChoice], value *workforce.CachedChoice, choices []workforce.CachedChoice, index int, cached bool) {
	var options []huh.Option[workforce.CachedChoice]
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
