package workforce

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

type timeEntryPeriod struct {
	Period string
	Dates  string
	Active bool
}

func (f *EntryForm) DailyCustomerTotals(customer string, dates []string) (map[string]int, error) {
	entries := TimeEntries{tab: f.tab}
	return entries.DailyCustomerTotals(customer, dates)
}

func (f *EntryForm) CustomerTotal(customer string, date time.Time) (int, error) {
	return customerTotal(customer, date, f.DailyCustomerTotals)
}

// DailyCustomerTotals reads fresh Workforce entries before the confirmed change is sent.
func (p *TimeEntries) DailyCustomerTotals(customer string, dates []string) (map[string]int, error) {
	// Keep the pending form or selected entry open while loading fresh totals.
	tab, closeTab := chromedp.NewContext(p.tab)
	defer closeTab()
	if err := chromedp.Do(tab); err != nil {
		return nil, fmt.Errorf("open a Workforce tab to read the current hours: %w", err)
	}
	stage, err := openTimePage(tab, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("open Workforce to read the current hours: %w", err)
	}
	if stage != signInComplete {
		return nil, ErrSignInRequired
	}
	current := EntryForm{tab: p.tab}
	lookupPage := EntryForm{tab: tab}
	employer, currentErr := current.Employer()
	lookupEmployer, lookupErr := lookupPage.Employer()
	if err := errors.Join(currentErr, lookupErr); err != nil {
		return nil, err
	}
	if employer != lookupEmployer {
		return nil, errors.New("Workforce opened a different employer while reading the current hours")
	}
	lookup := TimeEntries{tab: tab}
	return lookup.customerTotals(customer, dates)
}

// CustomerTotal reads one day's project hours from an open Workforce time-entries page.
func (p *TimeEntries) CustomerTotal(customer string, date time.Time) (int, error) {
	return customerTotal(customer, date, p.customerTotals)
}

func customerTotal(customer string, date time.Time, read func(string, []string) (map[string]int, error)) (int, error) {
	key := date.Format(time.DateOnly)
	totals, err := read(customer, []string{key})
	if err != nil {
		return 0, err
	}
	minutes, ok := totals[key]
	if !ok {
		return 0, fmt.Errorf("could not verify the Workforce total for %s", key)
	}
	return minutes, nil
}

func (p *TimeEntries) customerTotals(customer string, dates []string) (map[string]int, error) {
	entries, readErr := p.entriesByDate(dates, "totals")
	customer = strings.Join(strings.Fields(customer), " ")
	totals := make(map[string]int, len(entries))
	for _, date := range dates {
		day, ok := entries[date]
		if !ok {
			continue
		}
		minutes, err := totalCustomerMinutes(day, customer, date)
		if err != nil {
			readErr = errors.Join(readErr, err)
			continue
		}
		totals[date] = minutes
	}
	return totals, readErr
}

// EntriesForDates lists entries for the requested days regardless of pay-period boundaries.
func (p *TimeEntries) EntriesForDates(dates []time.Time) ([]TimeEntry, error) {
	keys := make([]string, len(dates))
	for i, date := range dates {
		keys[i] = date.Format(time.DateOnly)
	}
	byDate, err := p.entriesByDate(keys, "review")
	var entries []TimeEntry
	for _, key := range keys {
		entries = append(entries, byDate[key]...)
	}
	sortTimeEntries(entries)
	return entries, err
}

func (p *TimeEntries) entriesByDate(dates []string, action string) (map[string][]TimeEntry, error) {
	periods, err := p.availablePeriods()
	if err != nil {
		return nil, err
	}

	type snapshot struct {
		entries []TimeEntry
		err     error
	}
	snapshots := make(map[string]snapshot)
	entries := make(map[string][]TimeEntry, len(dates))
	var readErr error
	for _, date := range dates {
		period := coveringPeriod(periods, date)
		if period == "" {
			readErr = errors.Join(readErr, fmt.Errorf("no Workforce date range covers %s", date))
			continue
		}
		page, ok := snapshots[period]
		if !ok {
			page.entries, page.err = p.entriesForPeriod(period, action, nil)
			snapshots[period] = page
		}
		if page.err != nil {
			readErr = errors.Join(readErr, fmt.Errorf("%s: %w", date, page.err))
			continue
		}
		entries[date] = nil
		for _, entry := range page.entries {
			if entry.Date == date {
				entries[date] = append(entries[date], entry)
			}
		}
	}
	return entries, readErr
}

func (p *TimeEntries) availablePeriods() ([]timeEntryPeriod, error) {
	ctx, cancel := context.WithTimeout(p.tab, 20*time.Second)
	defer cancel()
	if err := openDateRange(ctx); err != nil {
		return nil, err
	}
	read := timeEntriesScript(`
		const options = dateOptions();
		if (!options.length) return false;
		return options.map(option => {
			const [period, ...dates] = option.innerText.trim().split('\n');
			const range = dates.join(' ').trim();
			return {Period: period, Dates: range, Active: dateInput().value === range};
		});
	`)
	periods, err := chromedp.Run(ctx, chromedp.Poll[[]timeEntryPeriod](read))
	if err != nil {
		return nil, fmt.Errorf("read Workforce date ranges: %w", err)
	}
	for _, period := range periods {
		if period.Active {
			p.period, p.dates = period.Period, period.Dates
			break
		}
	}
	return periods, nil
}

func coveringPeriod(periods []timeEntryPeriod, date string) string {
	var chosen string
	var shortest time.Duration
	for _, period := range periods {
		if span, covers := rangeSpan(period.Dates, date); covers && (chosen == "" || span < shortest) {
			chosen, shortest = period.Period, span
		}
	}
	return chosen
}

func rangeSpan(dates, date string) (time.Duration, bool) {
	bounds := strings.FieldsFunc(dates, func(r rune) bool { return r == '-' || r == '–' || r == '—' })
	if len(bounds) != 2 {
		return 0, false
	}
	day, dayErr := time.Parse(time.DateOnly, date)
	start, startErr := parsePeriodDate(bounds[0])
	end, endErr := parsePeriodDate(bounds[1])
	return end.Sub(start), dayErr == nil && startErr == nil && endErr == nil && !day.Before(start) && !day.After(end)
}

func parsePeriodDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	date, err := time.Parse("1/2/2006", value)
	if err != nil {
		return time.Parse("1/2/06", value)
	}
	return date, nil
}

func totalCustomerMinutes(entries []TimeEntry, customer, date string) (int, error) {
	var total int
	for _, entry := range entries {
		if entry.TimeOff || entry.Date != date || entry.Customer != customer {
			continue
		}
		minutes, err := entry.Duration()
		if err != nil {
			return 0, fmt.Errorf("read Workforce hours %q for %s: %w", entry.Hours, date, err)
		}
		total += minutes
	}
	return total, nil
}

func (entry TimeEntry) Duration() (int, error) {
	if entry.Minutes != nil && *entry.Minutes >= 0 && *entry.Minutes <= 24*60 {
		return *entry.Minutes, nil
	}
	if strings.Contains(entry.Hours, ":") {
		if entry.Hours == "0:00" || entry.Hours == "00:00" {
			return 0, nil
		}
		return readDuration(entry.Hours)
	}
	hours, err := strconv.ParseFloat(entry.Hours, 64)
	if err != nil || math.IsNaN(hours) || hours < 0 || hours > 24 {
		return 0, errors.New("invalid Workforce duration")
	}
	return int(math.Round(hours * 60)), nil
}
