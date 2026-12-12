package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/charmbracelet/x/term"
	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/costpoint"
	"github.com/urfave/cli/v3"
)

var reviewCmd = &cli.Command{
	Name:  "review",
	Usage: "Review the current Costpoint timesheet alongside Workforce and optionally sign it",
	Action: func(ctx context.Context, cmd *cli.Command) error {
		err := reviewTimesheet(ctx, cmd, time.Now())
		if cliutil.IsUserAbort(err) {
			return nil
		}
		return err
	},
}

func offerThursdayReview(ctx context.Context, cmd *cli.Command, now time.Time) error {
	cfg := config.FromContext(ctx)
	if now.Weekday() != time.Thursday || cmd.Bool("yes") || strings.TrimSpace(cfg.Costpoint.URL) == "" ||
		!term.IsTerminal(os.Stdin.Fd()) {
		return nil
	}
	confirmed, err := confirmCostpointAction(ctx, "It's Thursday. Review and sign your Costpoint hours?", "", "Review")
	if cliutil.IsUserAbort(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Workforce entry saved. Could not open the review prompt: %w", err)
	}
	if !confirmed {
		return nil
	}
	if err := reviewTimesheet(ctx, cmd, now); err != nil && !cliutil.IsUserAbort(err) {
		return fmt.Errorf("Workforce entry saved. Costpoint review: %w", err)
	}
	return nil
}

func reviewTimesheet(ctx context.Context, cmd *cli.Command, now time.Time) error {
	cfg := config.FromContext(ctx)
	browser, err := costpoint.FromConfig(cfg)
	if err != nil {
		return err
	}
	stop := cliutil.StartProgress(cmd.Writer, "Opening the Costpoint timesheet")
	readCredentials, saveCredentials := costpointCredentials(ctx, func() { stop() })
	review, err := browser.OpenReview(ctx, readCredentials)
	stop()
	if err != nil {
		return err
	}
	defer review.Close()
	sheet, err := review.Read()
	if err != nil {
		return err
	}
	if err := saveCredentials(); err != nil {
		return err
	}

	page, err := openWorkforceTimeEntries(ctx, cmd)
	if err != nil {
		return err
	}
	stop = cliutil.StartProgress(cmd.Writer, "Reading Workforce entries for the Costpoint period")
	entries, err := page.EntriesForDates(sheet.Dates)
	stop()
	page.Close()
	if err != nil {
		return err
	}
	period := fmt.Sprintf("%s to %s", sheet.Dates[0].Format(time.DateOnly), sheet.Ending.Format(time.DateOnly))
	if err := printWorkforceEntries(cmd.Writer, "Workforce ("+period+")", entries); err != nil {
		return err
	}
	if err := printCostpointHours(cmd.Writer, sheet); err != nil {
		return err
	}
	if sheet.Status != "Open" || !term.IsTerminal(os.Stdin.Fd()) {
		return nil
	}

	friday := reviewFriday(now, sheet.Dates)
	if !friday.IsZero() {
		fmt.Fprintln(cmd.Writer)
		minutes, confirmed, err := readFridayHours(ctx, friday, cfg.Entry.Hours)
		if err != nil {
			return err
		}
		if confirmed {
			stop = cliutil.StartProgress(cmd.Writer, "Saving Friday's hours in Costpoint")
			err = review.SetHours(sheet, costpointCharge(cfg), costpoint.DailyHours{Date: friday, Minutes: minutes})
			stop()
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.Writer, "Costpoint has %s for %s.\n", formatEntryMinutes(minutes), friday.Format(time.DateOnly))
			sheet, err = review.Read()
			if err != nil {
				return err
			}
			if err := printCostpointHours(cmd.Writer, sheet); err != nil {
				return err
			}
		}
	}

	fmt.Fprintln(cmd.Writer)
	confirmed, err := confirmCostpointAction(ctx, "Sign Costpoint timesheet ending "+sheet.Ending.Format(time.DateOnly)+"?",
		"Signing submits the displayed Costpoint timesheet for approval.", "Sign")
	if err != nil || !confirmed {
		return err
	}
	stop = cliutil.StartProgress(cmd.Writer, "Signing the Costpoint timesheet")
	signed, err := review.Sign(sheet, func(message string) (bool, error) {
		stop()
		return confirmCostpointAction(ctx, "Confirm the Costpoint signature?", message, "Sign")
	})
	stop()
	if err != nil {
		return err
	}
	if signed {
		_, err := fmt.Fprintf(cmd.Writer, "\nSigned: Yes (period ending %s)\n", sheet.Ending.Format(time.DateOnly))
		return err
	}
	return nil
}

func reviewFriday(now time.Time, dates []time.Time) time.Time {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, date := range dates {
		if date.Weekday() == time.Friday && !date.Before(today) {
			return date
		}
	}
	return time.Time{}
}

func readFridayHours(ctx context.Context, friday time.Time, defaultHours string) (int, bool, error) {
	confirmed, err := confirmCostpointAction(ctx, "Set Friday's hours in Costpoint?",
		"Set the day's total for "+friday.Format(time.DateOnly)+". Enter the actual time in Workforce separately.", "Enter hours")
	if err != nil || !confirmed {
		return 0, false, err
	}
	hours := defaultHours
	input := huh.NewInput().Title("Friday's total hours (8, 7.5, or 7:30)").Value(&hours).
		Validate(func(value string) error {
			_, err := parseEntryMinutes(strings.TrimSpace(value))
			return err
		})
	if err := cliutil.RunForm(ctx, huh.NewForm(huh.NewGroup(input))); err != nil {
		return 0, false, err
	}
	minutes, err := parseEntryMinutes(strings.TrimSpace(hours))
	return minutes, err == nil, err
}

func confirmCostpointAction(ctx context.Context, title, description, affirmative string) (bool, error) {
	var confirmed bool
	question := huh.NewConfirm().Title(title).Description(description).
		Affirmative(affirmative).Negative("Skip").Value(&confirmed)
	err := cliutil.RunForm(ctx, huh.NewForm(huh.NewGroup(question)))
	return confirmed, err
}

func printCostpointHours(out io.Writer, sheet costpoint.Timesheet) error {
	if _, err := fmt.Fprint(out, "\nCostpoint\n"); err != nil {
		return err
	}
	if len(sheet.Lines) == 0 {
		if _, err := fmt.Fprintln(out, "  No Costpoint charge lines."); err != nil {
			return err
		}
	}
	for _, line := range sheet.Lines {
		parts := []string{line.Project}
		for _, value := range []string{line.Description, line.Location} {
			if value != "" {
				parts = append(parts, value)
			}
		}
		if _, err := fmt.Fprintln(out, "  "+strings.Join(parts, " · ")); err != nil {
			return err
		}
		for i, hours := range line.Hours {
			if hours == "" {
				hours = "—"
			}
			if _, err := fmt.Fprintf(out, "    %s  %s\n", sheet.Dates[i].Format("Mon 2006-01-02"), hours); err != nil {
				return err
			}
		}
	}
	signed := "No"
	if sheet.IsSigned() {
		signed = "Yes"
	}
	if sheet.Status != "Signed" {
		signed += " (" + sheet.Status + ")"
	}
	_, err := fmt.Fprintf(out, "\nSigned: %s\n", signed)
	return err
}
