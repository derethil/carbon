package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var addCmd = &cli.Command{
	Name:  "add",
	Usage: "Fill a single Workforce time entry without saving it",
	Action: func(ctx context.Context, cmd *cli.Command) error {
		values, err := fillWorkforceEntry(ctx, cmd)
		if cliutil.IsUserAbort(err) {
			fmt.Fprintln(cmd.Writer, "Time entry canceled.")
			return nil
		}
		if err != nil {
			return err
		}

		fmt.Fprintf(cmd.Writer, "Filled Workforce time entry for %s\n", values.Date.Format(time.DateOnly))
		fmt.Fprintf(cmd.Writer, "Hours     %s\n", formatEntryMinutes(values.Minutes))
		fmt.Fprintf(cmd.Writer, "Customer  %s\n", values.Customer)
		fmt.Fprintf(cmd.Writer, "Service   %s\n", values.Service)
		fmt.Fprintf(cmd.Writer, "Notes     %s\n", values.Notes)
		fmt.Fprintln(cmd.Writer, "Workforce entry was not saved.")
		return nil
	},
}

func fillWorkforceEntry(ctx context.Context, cmd *cli.Command) (workforce.EntryValues, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cfg := config.FromContext(ctx)
	cache, err := workforce.ReadOptionCache(config.CacheDir, cfg.Workforce.Profile)
	if err != nil {
		if cache == nil {
			return workforce.EntryValues{}, err
		}
		fmt.Fprintln(cmd.ErrWriter, err)
	}
	options := startEntryOptions(ctx, workforce.FromConfig(cfg), cache)
	defer options.Close()

	dateText, err := cliutil.PromptForValue(ctx, "Work date (YYYY-MM-DD)", time.Now().Format(time.DateOnly), func(value string) error {
		_, err := parseEntryDate(value)
		return err
	})
	if err != nil {
		return workforce.EntryValues{}, err
	}
	date, err := parseEntryDate(dateText)
	if err != nil {
		return workforce.EntryValues{}, err
	}

	hoursText, err := cliutil.PromptForValue(ctx, "Hours (8, 7.5, or 7:30)", cfg.Entry.Hours, func(value string) error {
		_, err := parseEntryMinutes(value)
		return err
	})
	if err != nil {
		return workforce.EntryValues{}, err
	}
	minutes, err := parseEntryMinutes(hoursText)
	if err != nil {
		return workforce.EntryValues{}, err
	}

	customer, employer, err := options.chooseCustomer(ctx, cmd, cfg.Entry.Customer)
	if err != nil {
		return workforce.EntryValues{}, err
	}
	service, liveServices, err := options.chooseService(ctx, cmd, customer, employer, cfg.Entry)
	if err != nil {
		return workforce.EntryValues{}, err
	}

	notes, err := cliutil.PromptForInput(ctx, "Notes")
	if err != nil {
		return workforce.EntryValues{}, err
	}

	if liveServices.form == nil {
		liveServices, err = options.servicesFor(ctx, cmd, customer, employer, cfg.Entry.Customer)
		if err != nil {
			return workforce.EntryValues{}, err
		}
		if _, found := findLiveChoice(liveServices.choices, service); !found || liveServices.customerChanged {
			fmt.Fprintln(cmd.Writer, "Choose a service from the current Workforce list.")
			service, _, err = chooseEntryOption(ctx, cmd, "Service", liveOptions(liveServices.choices), cfg.Entry.Service, false)
			if err != nil {
				return workforce.EntryValues{}, err
			}
		}
	}
	liveService, found := findLiveChoice(liveServices.choices, service)
	if !found {
		return workforce.EntryValues{}, errors.New("the selected service is no longer in the Workforce list")
	}
	form := liveServices.form
	if err := form.SelectService(liveService); err != nil {
		return workforce.EntryValues{}, err
	}
	return form.Fill(workforce.EntryValues{
		Date:     date,
		Minutes:  minutes,
		Customer: liveServices.customer.Value,
		Service:  liveService.Value,
		Notes:    notes,
	})
}

func signInAndOpenEntryForm(ctx context.Context, cmd *cli.Command, browser workforce.Browser) (*workforce.EntryForm, error) {
	fmt.Fprintln(cmd.Writer, "Sign in to Workforce to continue.")
	options := workforce.SignInOptions{
		ReadCode: func() (string, error) {
			return cliutil.PromptForHiddenInput(ctx, "Intuit verification code", validateVerificationCode)
		},
	}
	ask := func(key string) (string, error) { return promptForCredential(ctx, key) }
	if err := runWorkforceLogin(ctx, browser, options, ask, false); err != nil {
		return nil, err
	}
	return browser.OpenTimeEntry(ctx)
}
