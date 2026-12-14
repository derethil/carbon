package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/costpoint"
	"github.com/urfave/cli/v3"
)

var syncCmd = &cli.Command{
	Name:  "sync",
	Usage: "Set Costpoint hours from the current Workforce total for one date",
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "date", Aliases: []string{"d"}, Value: time.Now().Format(time.DateOnly), Usage: "Work date (YYYY-MM-DD)"},
		&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "Skip the sync confirmation"},
	},
	Action: func(ctx context.Context, cmd *cli.Command) error {
		date, err := parseEntryDate(strings.TrimSpace(cmd.String("date")))
		if err != nil {
			return fmt.Errorf("--date: %w", err)
		}
		err = reconcileCostpointDate(ctx, cmd, date, func(customer string, date time.Time) (int, error) {
			page, err := openWorkforceTimeEntries(ctx, cmd)
			if err != nil {
				return 0, err
			}
			defer page.Close()
			stop := cliutil.StartProgress(cmd.Writer, "Reading the current Workforce total")
			defer stop()
			return page.CustomerTotal(customer, date)
		}, false)
		if cliutil.IsUserAbort(err) {
			return nil
		}
		return err
	},
}

func reconcileCostpointDate(ctx context.Context, cmd *cli.Command, date time.Time, readTotal func(string, time.Time) (int, error), warnSignedMismatch bool) error {
	cfg := config.FromContext(ctx)
	customer := strings.TrimSpace(cfg.Costpoint.WorkforceCustomer)
	if customer == "" {
		return errors.New("set costpoint.workforce_customer to identify the Workforce project to sync")
	}
	browser, err := costpoint.FromConfig(cfg)
	if err != nil {
		return err
	}
	if !cmd.Bool("yes") {
		confirmed, err := confirmCostpointAction(ctx, "Sync Costpoint for "+date.Format(time.DateOnly)+"?",
			fmt.Sprintf("Set the Costpoint hours to the current Workforce total for %s, including zero if there are no entries.", customer), "Sync")
		if err != nil || !confirmed {
			return err
		}
	}

	minutes, err := readTotal(customer, date)
	if err != nil {
		return err
	}

	fmt.Fprintf(cmd.Writer, "Workforce has %s for %s.\n", formatEntryMinutes(minutes), date.Format(time.DateOnly))
	sync := costpointSync{browser: browser, updates: []costpoint.DailyHours{{Date: date, Minutes: minutes}}}
	return sync.write(ctx, cmd, warnSignedMismatch)
}
