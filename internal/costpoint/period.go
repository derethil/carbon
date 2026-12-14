package costpoint

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/chromedp/chromedp"
)

type timesheetPeriod struct {
	Ending  string
	Dates   []string
	Problem string
}

func parseCostpointDate(value string) (time.Time, error) {
	for _, layout := range []string{"1/2/2006", "1/2/06"} {
		if date, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return date, nil
		}
	}
	return time.Time{}, fmt.Errorf("could not read Costpoint date %q", value)
}

func (b Browser) openPeriodForDate(tab context.Context, date time.Time) error {
	ctx, cancel := context.WithTimeout(tab, 20*time.Second)
	defer cancel()
	if date.IsZero() {
		return errors.New("enter a Costpoint work date")
	}

	var previous time.Time
	var backwards bool
	var lastPeriod string
	for {
		read := costpointPageScript(b.origin, "false", timesheetElements+timesheetColumns+timesheetSaveControl+`
			if (dismissRegistrationPrompt() || !visible(grid) || !visible(period) || busy() || period.value === `+strconv.Quote(lastPeriod)+`) return false;
			if (!cleanSheet()) return {Problem: 'Costpoint timesheet has unsaved changes or an open dialog'};
			const dates = dayColumns().map(day => day.date);
			if (!dates.length) return false;
			const parse = date => date.split('/').map(Number);
			const end = parse(period.value);
			const last = parse(dates.at(-1));
			if (!last.every((value, index) => value === end[index] || (index === 2 && value % 100 === end[index] % 100))) return false;
			return {Ending: period.value, Dates: dates};
		`)
		period, err := chromedp.Run(ctx, chromedp.Poll[timesheetPeriod](read))
		if err != nil {
			return fmt.Errorf("find the Costpoint timesheet for %s: %w", date.Format(time.DateOnly), err)
		}
		if period.Problem != "" {
			return errors.New(period.Problem)
		}
		ending, err := parseCostpointDate(period.Ending)
		if err != nil {
			return err
		}
		first, err := parseCostpointDate(period.Dates[0])
		if err != nil {
			return err
		}
		if !date.Before(first) && !date.After(ending) {
			return nil
		}
		if !previous.IsZero() && (backwards != date.Before(first) ||
			(backwards && !ending.Before(previous)) || (!backwards && !ending.After(previous))) {
			return fmt.Errorf("the Costpoint period for %s could not be reached", date.Format(time.DateOnly))
		}
		previous, lastPeriod = ending, period.Ending
		backwards = date.Before(first)
		button, action := "nxtBttn", "scrLnDn"
		if backwards {
			button, action = "prvsBttn", "scrLnUp"
		}
		move := costpointPageScript(b.origin, "false", timesheetElements+timesheetSaveControl+`
			if (period?.value !== `+strconv.Quote(lastPeriod)+` || !cleanSheet()) return false;
			const buttons = [...app.querySelectorAll('[id="rsLevelToolbarBtns"] [id="`+button+`"][name="`+action+`"]')]
				.filter(button => visible(button) && !button.disabled && button.getAttribute('dis') !== '1' &&
					button.getAttribute('aria-disabled') !== 'true' && button.getAttribute('cp_uid')?.startsWith('TMMTIMESHEET-TMMTS-'));
			if (buttons.length !== 1) return false;
			buttons[0].click();
			return true;
		`)
		moved, err := chromedp.Run(ctx, chromedp.Evaluate[bool](move))
		if err != nil {
			return fmt.Errorf("open the Costpoint period for %s: %w", date.Format(time.DateOnly), err)
		}
		if !moved {
			return fmt.Errorf("the Costpoint period for %s is outside the displayed sheet and the period control is unavailable", date.Format(time.DateOnly))
		}
	}
}
