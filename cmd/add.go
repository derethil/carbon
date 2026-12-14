package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var addCmd = &cli.Command{
	Name:  "add",
	Usage: "Save a single time entry in Workforce",
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "date", Aliases: []string{"d"}, Usage: "Work date (YYYY-MM-DD)"},
		&cli.StringFlag{Name: "hours", Aliases: []string{"H"}, Usage: "Duration in hours or H:MM"},
		&cli.StringFlag{Name: "customer", Aliases: []string{"C"}, Usage: "Workforce customer name"},
		&cli.StringFlag{Name: "service", Aliases: []string{"s"}, Usage: "Workforce service name"},
		&cli.StringFlag{Name: "note", Aliases: []string{"n"}, Usage: "Notes for the time entry"},
		&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "Skip save and sync confirmations and the Thursday review prompt"},
	},
	Action: func(ctx context.Context, cmd *cli.Command) error {
		saved, err := saveWorkforceEntry(ctx, cmd)
		if cliutil.IsUserAbort(err) {
			if !saved {
				fmt.Fprintln(cmd.Writer, "Time entry canceled.")
			}
			return nil
		}
		if err != nil || !saved {
			return err
		}
		return offerThursdayReview(ctx, cmd, time.Now())
	},
}

func saveWorkforceEntry(ctx context.Context, cmd *cli.Command) (bool, error) {
	cfg := config.FromContext(ctx)
	cache, err := readEntryOptionCache(ctx, cmd)
	if err != nil {
		return false, err
	}
	options := startEntryOptions(ctx, workforce.FromConfig(cfg), cache)
	defer options.Close()
	defer options.saveCache(cmd)

	draft, err := readWorkforceEntry(ctx, cmd, options, entryDefaults{
		date:     time.Now().Format(time.DateOnly),
		hours:    cfg.Entry.Hours,
		customer: cfg.Entry.Customer,
		service:  cfg.Entry.Service,
	})
	if err != nil {
		return false, err
	}
	if !draft.confirmed {
		fmt.Fprintln(cmd.Writer, "Time entry canceled.")
		return false, nil
	}
	values, err := fillWorkforceEntry(ctx, options, draft)
	if err != nil {
		return false, err
	}

	stop := cliutil.StartProgress(cmd.Writer, "Saving Workforce time entry")
	err = options.live.form.Save()
	stop()
	if err != nil {
		return false, err
	}
	cache.RecordLastCustomer(options.live.employer, draft.customer, time.Now())
	fmt.Fprintf(cmd.Writer, "Saved %s for %s in Workforce.\n", formatEntryMinutes(values.Minutes), values.Date.Format(time.DateOnly))
	if strings.TrimSpace(cfg.Costpoint.URL) != "" && matchesCostpointCustomer(cfg.Costpoint.WorkforceCustomer, draft.customer.Label) {
		err := reconcileCostpointDate(ctx, cmd, values.Date, func(customer string, date time.Time) (int, error) {
			stop := cliutil.StartProgress(cmd.Writer, "Reading the current Workforce total")
			defer stop()
			return options.live.form.CustomerTotal(customer, date)
		}, true)
		if err != nil {
			return true, fmt.Errorf("Workforce entry saved. Costpoint sync: %w", err)
		}
	}
	return true, nil
}

func fillWorkforceEntry(ctx context.Context, options *entryOptions, draft entryDraft) (workforce.EntryValues, error) {
	services, err := options.servicesFor(ctx, draft.customer)
	if err != nil {
		return workforce.EntryValues{}, err
	}
	service, found := findLiveChoice(services, draft.service)
	if !found {
		return workforce.EntryValues{}, fmt.Errorf("service %q is no longer in the Workforce list for %q", draft.service.Label, draft.customer.Label)
	}
	form := options.live.form
	if err := form.SelectService(ctx, service); err != nil {
		return workforce.EntryValues{}, err
	}
	return form.Fill(draft.values)
}
