package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/derethil/carbon/internal/cliutil"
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
	page, err := openWorkforceTimeEntries(ctx, cmd)
	if err != nil {
		return err
	}
	defer page.Close()

	stop := cliutil.StartProgress(cmd.Writer, "Reading recent Workforce time entries")
	entries, err := page.Recent()
	stop()
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(cmd.Writer, "No recent Workforce time entries found.")
		return nil
	}

	entry, confirmed, err := confirmWorkforceDeletion(ctx, entries)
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
	fmt.Fprintf(cmd.Writer, "Deleted %s from Workforce.\n", timeEntryLabel(entry))
	return nil
}

func confirmWorkforceDeletion(ctx context.Context, entries []workforce.TimeEntry) (workforce.TimeEntry, bool, error) {
	var selected workforce.TimeEntry
	choices := make([]huh.Option[workforce.TimeEntry], 0, len(entries)+1)
	choices = append(choices, huh.NewOption("Choose an option", selected))
	for _, entry := range entries {
		label := timeEntryLabel(entry)
		if entry.Notes != "" {
			label += "\n" + timeEntryNoteStyle.Render(entry.Notes)
		}
		choices = append(choices, huh.NewOption(label, entry))
	}

	const pickerHeight = 17
	_, height, _ := term.GetSize(os.Stdout.Fd())
	if height > 0 {
		height = min(pickerHeight, max(1, height-3))
	} else {
		height = pickerHeight
	}
	confirmed := false
	navigation := entryNavigation{ctx: ctx, confirmed: &confirmed}
	confirmation := huh.NewConfirm().Title("Delete this time entry?").
		Affirmative("Delete").Negative("Cancel").Value(&confirmed)
	picker := huh.NewSelect[workforce.TimeEntry]().Title("Time entry to delete").Options(choices...).Value(&selected).Height(height).
		Validate(validateEntryField(&navigation.goingBack, func(entry workforce.TimeEntry) error {
			if entry.ID == "" {
				return errors.New("choose a time entry")
			}
			confirmation.Description(deleteConfirmationDetails(entry, height))
			return nil
		}))

	if err := navigation.run(huh.NewForm(huh.NewGroup(picker), huh.NewGroup(confirmation))); err != nil {
		return workforce.TimeEntry{}, false, err
	}
	if !confirmed {
		return workforce.TimeEntry{}, false, nil
	}
	return selected, true, nil
}

func deleteConfirmationDetails(entry workforce.TimeEntry, pickerHeight int) string {
	width, height, err := term.GetSize(os.Stdout.Fd())
	if err != nil || width < 1 || height < 1 {
		width, height = 80, 24
	}
	// Reserve space for the heading, buttons, and keyboard help.
	detailRows := max(1, min(height, pickerHeight)-5)
	details := ansi.Wrap(timeEntryLabel(entry), max(1, width-2), "")
	lines := strings.Split(details, "\n")
	if len(lines) >= detailRows {
		return strings.Join(lines[:detailRows], "\n")
	}
	notes := ansi.Wrap(entry.Notes, max(1, width-2-timeEntryNoteStyle.GetHorizontalFrameSize()), "")
	if notes != "" && len(lines)+strings.Count(notes, "\n")+1 <= detailRows {
		details += "\n" + timeEntryNoteStyle.Render(notes)
	}
	return details
}
