package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var deleteCmd = &cli.Command{
	Name:  "delete",
	Usage: "Choose and delete a recent Workforce time entry",
	Action: func(ctx context.Context, cmd *cli.Command) error {
		err := deleteWorkforceEntry(ctx, cmd)
		if cliutil.IsUserAbort(err) {
			fmt.Fprintln(cmd.Writer, "Deletion canceled.")
			return nil
		}
		return err
	},
}

func deleteWorkforceEntry(ctx context.Context, cmd *cli.Command) error {
	browser := workforce.FromConfig(config.FromContext(ctx))
	stop := cliutil.StartProgress(cmd.Writer, "Opening Workforce time entries")
	page, err := browser.OpenTimeEntries(ctx)
	stop()
	if errors.Is(err, workforce.ErrSignInRequired) {
		if err := signInForTimeEntries(ctx, cmd, browser); err != nil {
			return err
		}
		page, err = browser.OpenTimeEntries(ctx)
	}
	if err != nil {
		return err
	}
	defer page.Close()

	stop = cliutil.StartProgress(cmd.Writer, "Reading recent Workforce time entries")
	entries, err := page.Recent()
	stop()
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(cmd.Writer, "No recent Workforce time entries found.")
		return nil
	}

	choices := make([]cliutil.Choice, len(entries))
	for i, entry := range entries {
		choices[i] = cliutil.Choice{Label: deleteEntryLabel(entry), Description: entry.Notes}
	}
	index, err := cliutil.PromptForChoiceItems(ctx, "Time entry to delete", choices, -1)
	if err != nil {
		return err
	}
	entry := entries[index]
	label := choices[index].Label
	if entry.Notes != "" {
		fmt.Fprintf(cmd.Writer, "Notes  %s\n", entry.Notes)
	}
	confirmed, err := cliutil.PromptForConfirmation(ctx, "Delete "+label+"?")
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Fprintln(cmd.Writer, "Deletion canceled.")
		return nil
	}

	stop = cliutil.StartProgress(cmd.Writer, "Deleting Workforce time entry")
	err = page.Delete(entry)
	stop()
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.Writer, "Deleted %s from Workforce.\n", label)
	return nil
}

func deleteEntryLabel(entry workforce.TimeEntry) string {
	parts := []string{entry.Date, entry.Hours}
	for _, detail := range []string{entry.Time, entry.Customer, entry.Service} {
		if detail != "" && detail != "-" && detail != "—" {
			parts = append(parts, detail)
		}
	}
	return strings.Join(parts, " · ")
}
