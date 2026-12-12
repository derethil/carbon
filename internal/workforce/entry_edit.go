package workforce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

func (p *TimeEntries) OpenEdit(entry TimeEntry) (*EntryForm, EntryValues, error) {
	if err := p.locateEntry(entry, "edit"); err != nil {
		return nil, EntryValues{}, err
	}
	match, err := matchTimeEntry(entry, "edit")
	if err != nil {
		return nil, EntryValues{}, err
	}

	ctx, cancel := context.WithTimeout(p.tab, 15*time.Second)
	defer cancel()
	open := timeEntriesScript(match + `
		matches[0].button.click();
		return true;
	`)
	opened, err := chromedp.Run(ctx, chromedp.Evaluate[bool](open))
	if err != nil {
		return nil, EntryValues{}, fmt.Errorf("open the selected Workforce time entry: %w", err)
	}
	if !opened {
		return nil, EntryValues{}, errors.New("the selected Workforce entry changed or is no longer editable. Choose the entry again")
	}
	if err := chromedp.Do(ctx, chromedp.WaitVisible(chromedp.CSS(notesField))); err != nil {
		return nil, EntryValues{}, fmt.Errorf("wait for the Workforce Edit dialog: %w", err)
	}

	form := &EntryForm{tab: p.tab, original: &entry}
	raw, err := form.readValues()
	if err != nil {
		return nil, EntryValues{}, err
	}
	if strings.TrimSpace(raw.Customer) == "" || strings.TrimSpace(raw.Service) == "" {
		return nil, EntryValues{}, errors.New("editing requires an existing Workforce customer and service")
	}
	date, err := time.ParseInLocation("1/2/2006", raw.Date, time.Local)
	if err != nil || date.Format(time.DateOnly) != entry.Date {
		return nil, EntryValues{}, errors.New("Workforce opened an edit form with a different date. Choose the entry again")
	}
	minutes, err := readDuration(raw.Duration)
	if err != nil {
		return nil, EntryValues{}, fmt.Errorf("read the current Workforce duration: %w", err)
	}
	return form, EntryValues{Date: date, Minutes: minutes, Customer: raw.Customer, Service: raw.Service, Notes: raw.Notes}, nil
}

func (p *TimeEntries) locateEntry(entry TimeEntry, action string) error {
	_, err := p.entriesForPeriod(entry.period, action, func(entries []TimeEntry) bool {
		return slices.ContainsFunc(entries, func(candidate TimeEntry) bool { return candidate.ID == entry.ID })
	})
	return err
}

func matchTimeEntry(entry TimeEntry, action string) (string, error) {
	expected, err := json.Marshal(entry)
	if err != nil {
		return "", fmt.Errorf("identify Workforce time entry: %w", err)
	}
	return `
		const expected = ` + string(expected) + `;
		const list = table();
		if (!list) return false;
		const matches = rows(list, ` + strconv.Quote(action) + `).filter(row => row.details.ID === expected.ID);
		if (matches.length !== 1 || !Object.keys(expected).every(key => matches[0].details[key] === expected[key])) return false;
	`, nil
}
