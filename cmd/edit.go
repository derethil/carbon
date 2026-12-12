package cmd

import (
	"context"
	"fmt"
	"time"

	"charm.land/huh/v2"
	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var editCmd = &cli.Command{
	Name:  "edit",
	Usage: "Update a recent Workforce duration entry with an assigned customer and service",
	Action: func(ctx context.Context, cmd *cli.Command) error {
		err := editWorkforceEntry(ctx, cmd)
		if cliutil.IsUserAbort(err) {
			fmt.Fprintln(cmd.Writer, "Edit canceled.")
			return nil
		}
		return err
	},
}

func editWorkforceEntry(ctx context.Context, cmd *cli.Command) error {
	page, err := openWorkforceTimeEntries(ctx, cmd)
	if err != nil {
		return err
	}
	defer page.Close()

	stop := cliutil.StartProgress(cmd.Writer, "Reading recent Workforce time entries")
	entries, err := page.RecentEditable()
	stop()
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(cmd.Writer, "No recent editable Workforce time entries found.")
		return nil
	}

	var selected workforce.TimeEntry
	picker := timeEntryPicker("Time entry to edit", entries, &selected, timeEntryPickerHeight()).
		Validate(func(entry workforce.TimeEntry) error {
			if entry.ID == "" {
				return errTimeEntryRequired
			}
			return nil
		})
	if err := cliutil.RunForm(ctx, huh.NewForm(huh.NewGroup(picker))); err != nil {
		return err
	}

	stop = cliutil.StartProgress(cmd.Writer, "Opening the selected Workforce entry")
	form, existing, err := page.OpenEdit(selected)
	stop()
	if err != nil {
		return err
	}

	cache, err := readEntryOptionCache(ctx, cmd)
	if err != nil {
		return err
	}
	employer, err := form.Employer()
	if err != nil {
		return err
	}
	options := &entryOptions{cache: cache, live: &entryLookup{form: form, employer: employer}}
	defer options.saveCache(cmd)

	draft, err := readWorkforceEntry(ctx, cmd, options, entryDefaults{
		date:          existing.Date.Format(time.DateOnly),
		hours:         formatEntryMinutes(existing.Minutes),
		customer:      existing.Customer,
		customerLabel: selected.Customer,
		service:       existing.Service,
		serviceLabel:  selected.Service,
		notes:         existing.Notes,
		editing:       true,
	})
	if err != nil {
		return err
	}
	if !draft.confirmed {
		fmt.Fprintln(cmd.Writer, "Edit canceled.")
		return nil
	}

	values, err := fillWorkforceEntry(ctx, options, draft)
	if err != nil {
		return err
	}
	date := values.Date.Format(time.DateOnly)
	customer := config.FromContext(ctx).Costpoint.WorkforceCustomer
	matched, syncErr := matchesPreviousCostpointCustomer(customer, selected)
	sync := costpointSync{err: syncErr}
	if syncErr == nil {
		var before, after int
		if matched {
			before = existing.Minutes
		}
		if matchesCostpointCustomer(customer, draft.customer.Label) {
			after = values.Minutes
		}
		changes := []customerHoursChange{{date: date, before: before, after: after}}
		if selected.Date != date {
			changes = []customerHoursChange{{date: selected.Date, before: before}, {date: date, after: after}}
		}
		sync = prepareCostpointSync(ctx, cmd, page.DailyCustomerTotals, changes...)
	}
	stop = cliutil.StartProgress(cmd.Writer, "Updating Workforce time entry")
	err = form.Save()
	stop()
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.Writer, "Updated %s for %s in Workforce.\n", formatEntryMinutes(values.Minutes), date)
	return sync.apply(ctx, cmd, false)
}
