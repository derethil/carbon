package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var listCmd = &cli.Command{
	Name:  "list",
	Usage: "List entries for the current Workforce pay period, or this week when unavailable",
	Flags: []cli.Flag{
		&cli.BoolFlag{Name: "last", Usage: "Show the last pay period"},
	},
	Action: func(ctx context.Context, cmd *cli.Command) error {
		err := listWorkforceEntries(ctx, cmd)
		if cliutil.IsUserAbort(err) {
			return nil
		}
		return err
	},
}

func listWorkforceEntries(ctx context.Context, cmd *cli.Command) error {
	page, err := openWorkforceTimeEntries(ctx, cmd)
	if err != nil {
		return err
	}
	defer page.Close()

	stop := cliutil.StartProgress(cmd.Writer, "Reading Workforce time entries")
	entries, dates, err := page.ListPeriod(cmd.Bool("last"))
	stop()
	if err != nil {
		return err
	}
	return printWorkforceEntries(cmd.Writer, dates, entries)
}

func printWorkforceEntries(out io.Writer, dates string, entries []workforce.TimeEntry) error {
	const optionIndent = "  "
	var styles huh.FieldStyles
	noteStyle := timeEntryNoteStyle.UnsetForeground()
	width := 0
	indent := ""
	if terminal, ok := out.(*os.File); ok && term.IsTerminal(terminal.Fd()) {
		styles = huh.ThemeCharm(true).Focused
		noteStyle = timeEntryNoteStyle
		indent = optionIndent
		columns, _, err := term.GetSize(terminal.Fd())
		if err != nil || columns < 1 {
			columns = 80
		}
		width = max(1, columns-styles.Base.GetHorizontalFrameSize()-len(indent))
		out = colorprofile.NewWriter(out, os.Environ())
	}

	var lines []string
	if len(entries) == 0 {
		lines = append(lines, styles.Description.Render(ansi.Wrap("No Workforce time entries found for the selected dates.", width, "")))
	}
	noteWidth := width
	if noteWidth > 0 {
		noteWidth = max(1, noteWidth-noteStyle.GetHorizontalFrameSize())
	}
	for _, entry := range entries {
		lines = append(lines, ansi.Wrap(timeEntryLabel(entry), width, ""))
		if entry.Notes != "" {
			lines = append(lines, noteStyle.Render(ansi.Wrap(entry.Notes, noteWidth, "")))
		}
	}
	body := indent + strings.ReplaceAll(strings.Join(lines, "\n"), "\n", "\n"+indent)
	title := styles.Title.Render(ansi.Wrap(dates, width+len(indent), ""))
	_, err := fmt.Fprintln(out, styles.Base.Render(title+"\n"+body))
	return err
}
