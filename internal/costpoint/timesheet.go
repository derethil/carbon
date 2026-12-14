package costpoint

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/derethil/carbon/internal/chromium"
)

type ChargeLine struct {
	Project     string
	Location    string
	Description string
}

func (c ChargeLine) trimmed() ChargeLine {
	return ChargeLine{
		Project: strings.TrimSpace(c.Project), Location: strings.TrimSpace(c.Location), Description: strings.TrimSpace(c.Description),
	}
}

type DailyHours struct {
	Date    time.Time
	Minutes int
}

type SignedHoursMismatch struct {
	Date           time.Time
	Status         string
	CostpointHours string
	WorkforceHours string
}

func (m SignedHoursMismatch) Error() string {
	return fmt.Sprintf("%s has %s hours on the %s Costpoint sheet and %s hours in Workforce", m.Date.Format(time.DateOnly), m.CostpointHours, strings.ToLower(m.Status), m.WorkforceHours)
}

func signedStatus(status string) bool {
	return status == "Signed" || status == "Approved" || status == "Processed"
}

// SetDailyHours updates an existing charge line and reports the verified dates.
func (b Browser) SetDailyHours(ctx context.Context, readCredentials func() (Credentials, error), charge ChargeLine, days []DailyHours, warnMismatch func(SignedHoursMismatch)) ([]DailyHours, error) {
	if len(days) == 0 {
		return nil, nil
	}
	charge = charge.trimmed()

	tab, closeTab, err := b.openTimesheetTab(ctx, readCredentials)
	if err != nil {
		return nil, err
	}
	defer closeTab()

	var verified []DailyHours
	var updateErr error
	var reload bool
	for _, day := range days {
		if reload {
			// A failed edit may leave dirty fields. Start the next date from a fresh sheet.
			if err := b.loadTimesheet(tab, readCredentials); err != nil {
				return verified, errors.Join(updateErr, err)
			}
		}
		if warnMismatch != nil {
			if err := b.openPeriodForDate(tab, day.Date); err != nil {
				return verified, errors.Join(updateErr, err)
			}
		}
		err := b.updateDay(tab, readCredentials, charge, day)
		var mismatch SignedHoursMismatch
		if warnMismatch != nil && errors.As(err, &mismatch) {
			warnMismatch(mismatch)
			continue
		}
		reload = err != nil
		if err != nil {
			updateErr = errors.Join(updateErr, fmt.Errorf("%s: %w", day.Date.Format(time.DateOnly), err))
			continue
		}
		verified = append(verified, day)
	}
	return verified, errors.Join(updateErr, finishLogin(tab))
}

func (b Browser) openTimesheetTab(ctx context.Context, readCredentials func() (Credentials, error)) (context.Context, func(), error) {
	tab, closeTab, err := chromium.Open(ctx, b.executable, b.profile, false)
	if err != nil {
		return nil, nil, err
	}
	// Costpoint hides charge columns when the grid is too narrow.
	if err := chromedp.Do(tab, chromedp.EmulateViewport(1740, 1000)); err != nil {
		closeTab()
		return nil, nil, fmt.Errorf("size the Costpoint grid: %w", err)
	}
	if err := b.loadTimesheet(tab, readCredentials); err != nil {
		closeTab()
		return nil, nil, err
	}
	return tab, closeTab, nil
}

func (b Browser) updateDay(tab context.Context, readCredentials func() (Credentials, error), charge ChargeLine, day DailyHours) error {
	if day.Date.IsZero() {
		return errors.New("enter a Costpoint work date")
	}
	if day.Minutes < 0 || day.Minutes > 24*60 {
		return errors.New("Costpoint hours must be between zero and 24 for one day")
	}
	date := time.Date(day.Date.Year(), day.Date.Month(), day.Date.Day(), 0, 0, 0, 0, day.Date.Location())
	target := hourTarget{ChargeLine: charge, Date: date, Dates: []string{
		date.Format("1/2/06"), date.Format("01/02/06"), date.Format("1/2/2006"), date.Format("01/02/2006"),
	}}
	hours := decimalHours(day.Minutes)
	before, changed, err := b.setHours(tab, target, hours)
	if err != nil || !changed {
		return err
	}
	target.ChargeLine = before.Charge
	if err := b.verifyHours(tab, target, before.Period, hours, readCredentials); err != nil {
		return fmt.Errorf("Costpoint may have saved the hours. Could not verify the saved value: %w", err)
	}
	return nil
}

func (b Browser) loadTimesheet(tab context.Context, readCredentials func() (Credentials, error)) error {
	if _, err := b.signIn(tab, SignInOptions{ReadCredentials: readCredentials}); err != nil {
		return err
	}
	return b.openTimesheet(tab)
}

// A session can start at the application menu or with Timesheet already open.
func (b Browser) openTimesheet(tab context.Context) error {
	ctx, cancel := context.WithTimeout(tab, 20*time.Second)
	defer cancel()

	open := costpointPageScript(b.origin, "false", timesheetElements+`
		if (dismissRegistrationPrompt()) return false;
		if (visible(grid) && visible(period) && visible(status)) return true;
		if (visible(app)) return false;
		const ids = ['mi:-TC', 'mi:-TC:-TM', 'mi:-TC:-TM:-Timesheets', 'mi:-TC:-TM:-Timesheets:-TMMTIMESHEET'];
		for (let i=0; i<ids.length; i++) {
			const entry = document.getElementById(ids[i]);
			if (!visible(entry)) return false;
			if (i+1 === ids.length || !visible(document.getElementById(ids[i+1]))) entry.click();
		}
		return true;
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](open)); err != nil {
		return fmt.Errorf("open Timesheet from the Costpoint menu: %w", err)
	}

	ready := costpointPageScript(b.origin, "false", timesheetElements+`
		if (dismissRegistrationPrompt()) return false;
		return !!(visible(grid) && visible(period) && visible(status) && period.value && status.innerText.trim() && !busy());
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](ready)); err != nil {
		return fmt.Errorf("load the Costpoint timesheet grid: %w", err)
	}
	return nil
}

func decimalHours(minutes int) string {
	hundredths := (minutes*100 + 30) / 60
	return fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100)
}

func hoursMatch(actual, expected string) bool {
	actual = strings.TrimSpace(actual)
	if actual == "" {
		actual = "0"
	}
	a, aErr := strconv.ParseFloat(actual, 64)
	e, eErr := strconv.ParseFloat(expected, 64)
	return aErr == nil && eErr == nil && a == e
}

// Reopen the period to verify the persisted value instead of the edited input.
func (b Browser) verifyHours(tab context.Context, target hourTarget, period, hours string, readCredentials func() (Credentials, error)) error {
	if err := b.loadTimesheet(tab, readCredentials); err != nil {
		return err
	}
	if err := b.openPeriodForDate(tab, target.Date); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(tab, 5*time.Second)
	defer cancel()
	cell, err := b.readHourCell(ctx, target)
	if err != nil {
		return err
	}
	if cell.Period != period || cell.Charge != target.ChargeLine || !hoursMatch(cell.Hours, hours) {
		return fmt.Errorf("the reopened Costpoint timesheet shows %q hours for period ending %s", cell.Hours, cell.Period)
	}
	return nil
}
