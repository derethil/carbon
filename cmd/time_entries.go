package cmd

import (
	"context"
	"errors"
	"strings"

	"charm.land/bubbles/v2/list"
	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var timeEntryNoteStyle = list.NewDefaultItemStyles(true).NormalDesc

func openWorkforceTimeEntries(ctx context.Context, cmd *cli.Command) (*workforce.TimeEntries, error) {
	browser := workforce.FromConfig(config.FromContext(ctx))
	stop := cliutil.StartProgress(cmd.Writer, "Opening Workforce time entries")
	page, err := browser.OpenTimeEntries(ctx)
	stop()
	if !errors.Is(err, workforce.ErrSignInRequired) {
		return page, err
	}
	if err := signInForTimeEntries(ctx, cmd, browser); err != nil {
		return nil, err
	}
	return browser.OpenTimeEntries(ctx)
}

func timeEntryLabel(entry workforce.TimeEntry) string {
	parts := []string{entry.Date, entry.Hours}
	for _, detail := range []string{entry.Time, entry.Customer, entry.Service} {
		if detail != "" && detail != "-" && detail != "—" {
			parts = append(parts, detail)
		}
	}
	return strings.Join(parts, " · ")
}
