package cmd

import (
	"context"
	"fmt"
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
		&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "Skip the final save confirmation"},
	},
	Action: func(ctx context.Context, cmd *cli.Command) error {
		err := saveWorkforceEntry(ctx, cmd)
		if cliutil.IsUserAbort(err) {
			fmt.Fprintln(cmd.Writer, "Time entry canceled.")
			return nil
		}
		return err
	},
}

func saveWorkforceEntry(ctx context.Context, cmd *cli.Command) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cfg := config.FromContext(ctx)
	cache, err := workforce.ReadOptionCache(config.CacheDir, cfg.Workforce.Profile)
	if err != nil {
		if cache == nil {
			return err
		}
		fmt.Fprintln(cmd.ErrWriter, err)
	}
	options := startEntryOptions(ctx, workforce.FromConfig(cfg), cache)
	defer options.Close()
	defer options.saveCache(cmd)

	draft, err := readWorkforceEntry(ctx, cmd, options, cfg.Entry)
	if err != nil {
		return err
	}
	if !draft.confirmed {
		fmt.Fprintln(cmd.Writer, "Time entry canceled.")
		return nil
	}
	services, err := options.servicesFor(ctx, draft.customer)
	if err != nil {
		return err
	}
	service, found := findLiveChoice(services, draft.service)
	if !found {
		return fmt.Errorf("service %q is no longer in the Workforce list for %q", draft.service.Label, draft.customer.Label)
	}
	form := options.live.form
	if err := form.SelectService(ctx, service); err != nil {
		return err
	}
	values, err := form.Fill(draft.values)
	if err != nil {
		return err
	}

	stop := cliutil.StartProgress(cmd.Writer, "Saving Workforce time entry")
	err = form.Save()
	stop()
	if err != nil {
		return err
	}
	cache.RecordLastCustomer(options.live.employer, draft.customer, time.Now())
	fmt.Fprintf(cmd.Writer, "Saved %s for %s in Workforce.\n", formatEntryMinutes(values.Minutes), values.Date.Format(time.DateOnly))
	return nil
}
