package cmd

import (
	"context"
	"errors"
	"os"
	"strings"

	"charm.land/bubbles/v2/list"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/term"
	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var timeEntryNoteStyle = list.NewDefaultItemStyles(true).NormalDesc
var errTimeEntryRequired = errors.New("choose a time entry")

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

func timeEntryPicker(title string, entries []workforce.TimeEntry, selected *workforce.TimeEntry, height int) *huh.Select[workforce.TimeEntry] {
	choices := make([]huh.Option[workforce.TimeEntry], 0, len(entries)+1)
	choices = append(choices, huh.NewOption("Choose an option", workforce.TimeEntry{}))
	for _, entry := range entries {
		label := timeEntryLabel(entry)
		if entry.Notes != "" {
			label += "\n" + timeEntryNoteStyle.Render(entry.Notes)
		}
		choices = append(choices, huh.NewOption(label, entry))
	}
	return huh.NewSelect[workforce.TimeEntry]().Title(title).Options(choices...).Value(selected).Height(height)
}

func timeEntryPickerHeight() int {
	const pickerHeight = 17
	_, height, _ := term.GetSize(os.Stdout.Fd())
	if height > 0 {
		height = min(pickerHeight, max(1, height-3))
	} else {
		height = pickerHeight
	}
	return height
}
