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
	"github.com/derethil/carbon/internal/credentials"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

type customerHoursChange struct {
	date          string
	before, after int
}

type costpointSync struct {
	browser costpoint.Browser
	updates []costpoint.DailyHours
	err     error
}

func matchesCostpointCustomer(customer, name string) bool {
	customer = strings.Join(strings.Fields(customer), " ")
	return customer != "" && customer == strings.Join(strings.Fields(name), " ")
}

func matchesPreviousCostpointCustomer(customer string, entry workforce.TimeEntry) (bool, error) {
	if entry.CustomerColumnHidden && strings.TrimSpace(customer) != "" {
		return false, errors.New("show the Customer column in Workforce to identify the entry's project")
	}
	return matchesCostpointCustomer(customer, entry.Customer), nil
}

func prepareCostpointSync(ctx context.Context, cmd *cli.Command, read func(string, []string) (map[string]int, error), changes ...customerHoursChange) costpointSync {
	var sync costpointSync
	cfg := config.FromContext(ctx)
	dates := make([]string, 0, len(changes))
	for _, change := range changes {
		if change.before != change.after {
			dates = append(dates, change.date)
		}
	}
	if len(dates) == 0 {
		return sync
	}
	browser, err := costpoint.FromConfig(cfg)
	if err != nil {
		sync.err = err
		return sync
	}
	sync.browser = browser
	stop := cliutil.StartProgress(cmd.Writer, "Reading current Workforce totals")
	totals, readErr := read(cfg.Costpoint.WorkforceCustomer, dates)
	stop()
	sync.err = readErr
	for _, change := range changes {
		if change.before == change.after {
			continue
		}
		minutes, ok := totals[change.date]
		if !ok && readErr != nil {
			continue
		}
		if !ok || minutes < change.before {
			sync.err = errors.Join(sync.err, fmt.Errorf("could not verify the previous Workforce total for %s", change.date))
			continue
		}
		date, err := parseEntryDate(change.date)
		if err != nil {
			sync.err = errors.Join(sync.err, err)
			continue
		}
		sync.updates = append(sync.updates, costpoint.DailyHours{Date: date, Minutes: minutes - change.before + change.after})
	}
	return sync
}

func (sync costpointSync) apply(ctx context.Context, cmd *cli.Command, warnSignedMismatch bool) error {
	if err := sync.write(ctx, cmd, warnSignedMismatch); err != nil {
		return fmt.Errorf("Workforce change saved. Costpoint sync failed: %w", err)
	}
	return nil
}

func (sync costpointSync) write(ctx context.Context, cmd *cli.Command, warnSignedMismatch bool) error {
	if len(sync.updates) == 0 {
		return sync.err
	}
	cfg := config.FromContext(ctx)

	stop := cliutil.StartProgress(cmd.Writer, "Syncing Costpoint hours")
	readCredentials, saveCredentials := costpointCredentials(ctx, stop)
	var warn func(costpoint.SignedHoursMismatch)
	if warnSignedMismatch {
		warn = func(mismatch costpoint.SignedHoursMismatch) {
			stop()
			fmt.Fprintf(cmd.ErrWriter, "Warning: %s.\n", mismatch)
		}
	}
	synced, err := sync.browser.SetDailyHours(ctx, readCredentials, costpointCharge(cfg), sync.updates, warn)
	stop()
	for _, day := range synced {
		fmt.Fprintf(cmd.Writer, "Costpoint has %s for %s.\n", formatEntryMinutes(day.Minutes), day.Date.Format(time.DateOnly))
	}
	syncErr := errors.Join(sync.err, err)
	if err == nil || len(synced) > 0 {
		syncErr = errors.Join(syncErr, saveCredentials())
	}
	return syncErr
}

func costpointCredentials(ctx context.Context, beforePrompt func()) (func() (costpoint.Credentials, error), func() error) {
	var login credentials.Costpoint
	var credentialsLoaded bool
	readCredentials := func() (costpoint.Credentials, error) {
		if !credentialsLoaded {
			loaded, err := credentials.LoadCostpoint(false, func(key string) (string, error) {
				beforePrompt()
				return promptForCostpointCredential(ctx, key)
			})
			if cliutil.IsUserAbort(err) {
				return costpoint.Credentials{}, errors.New("Costpoint sign-in canceled")
			}
			if err != nil {
				return costpoint.Credentials{}, err
			}
			login, credentialsLoaded = loaded, true
		}
		return costpoint.Credentials{Username: login.Username, Password: login.Password}, nil
	}
	return readCredentials, func() error { return login.Save() }
}

func costpointCharge(cfg config.Config) costpoint.ChargeLine {
	return costpoint.ChargeLine{
		Project:     cfg.Costpoint.Project,
		Location:    cfg.Costpoint.Location,
		Description: cfg.Costpoint.Description,
	}
}
