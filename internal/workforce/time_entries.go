package workforce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/chromedp/chromedp"
)

var ErrSignInRequired = errors.New("Workforce sign-in is required")

const dateRangeInput = `input[aria-label="Select a date range"]`

type TimeEntries struct {
	tab      context.Context
	closeTab func()
	period   string
	dates    string
}

type TimeEntry struct {
	ID       string
	Version  string
	Date     string
	Time     string
	Hours    string
	Customer string
	Service  string
	Notes    string
	period   string
}

func (b Browser) OpenTimeEntries(ctx context.Context) (*TimeEntries, error) {
	tab, closeTab, err := b.open(ctx, false)
	if err != nil {
		return nil, err
	}
	stage, err := openTimePage(tab, 30*time.Second)
	if err != nil {
		closeTab()
		return nil, fmt.Errorf("open Workforce Time entries: %w", err)
	}
	if stage != signInComplete {
		closeTab()
		return nil, ErrSignInRequired
	}
	return &TimeEntries{tab: tab, closeTab: closeTab}, nil
}

func (p *TimeEntries) Close() {
	p.closeTab()
}

func (p *TimeEntries) Recent() ([]TimeEntry, error) {
	const limit = 10
	entries, err := p.entriesForPeriod("This month", func(entries []TimeEntry) bool { return len(entries) >= limit })
	if err != nil {
		return nil, err
	}
	if remaining := limit - len(entries); remaining > 0 {
		previous, err := p.entriesForPeriod("Last month", func(entries []TimeEntry) bool { return len(entries) >= remaining })
		if err != nil {
			return nil, err
		}
		entries = append(entries, previous...)
	}
	sortTimeEntries(entries)
	return entries[:min(limit, len(entries))], nil
}

func (p *TimeEntries) ListPeriod(last bool) ([]TimeEntry, string, error) {
	presets := []string{"Last pay period", "Previous pay period"}
	if !last {
		presets = []string{"This pay period", "Current pay period", "This week"}
	}
	if err := p.selectPeriod(presets...); err != nil {
		return nil, "", err
	}
	entries, err := p.listEntries()
	return entries, fmt.Sprintf("%s (%s)", p.period, p.dates), err
}

func (p *TimeEntries) listEntries() ([]TimeEntry, error) {
	entries, err := p.readPages(false, nil)
	if err != nil {
		return nil, err
	}
	sortTimeEntries(entries)
	return entries, nil
}

func sortTimeEntries(entries []TimeEntry) {
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Date > entries[j].Date })
}

func (p *TimeEntries) entriesForPeriod(period string, enough func([]TimeEntry) bool) ([]TimeEntry, error) {
	if err := p.selectPeriod(period); err != nil {
		return nil, err
	}
	entries, err := p.readPages(true, enough)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		entries[i].period = period
	}
	return entries, nil
}

func (p *TimeEntries) readPages(deletableOnly bool, enough func([]TimeEntry) bool) ([]TimeEntry, error) {
	page, err := p.readEntries(deletableOnly)
	if err != nil {
		return nil, err
	}
	for page.More && (enough == nil || !enough(page.Entries)) {
		page, err = p.loadMoreEntries(page.Rows, deletableOnly)
		if err != nil {
			return nil, err
		}
	}
	return page.Entries, nil
}

func (p *TimeEntries) selectPeriod(periods ...string) error {
	if len(periods) == 1 && p.period == periods[0] {
		return nil
	}
	ctx, cancel := context.WithTimeout(p.tab, 20*time.Second)
	defer cancel()
	if err := openDateRange(ctx); err != nil {
		return err
	}
	names, err := json.Marshal(periods)
	if err != nil {
		return err
	}
	selectPeriod := timeEntriesScript(`
		const options = dateOptions();
		const periods = ` + string(names) + `;
		for (const period of periods) {
			const matches = options.filter(option => option.innerText.trim().split('\n')[0] === period);
			if (matches.length !== 1) continue;
			const dates = matches[0].innerText.trim().split('\n').slice(1).join(' ').trim();
			if (!dates) return false;
			savePreviousList(dates);
			matches[0].click();
			return { Period: period, Dates: dates };
		}
		return false;
	`)
	selected, err := chromedp.Run(ctx, chromedp.Poll[struct{ Period, Dates string }](selectPeriod))
	if err != nil {
		return fmt.Errorf("select Workforce date range %q: %w", periods[0], err)
	}
	if err := waitForDateRange(ctx, selected.Dates); err != nil {
		return fmt.Errorf("load Workforce time entries for %q: %w", selected.Period, err)
	}
	p.period, p.dates = selected.Period, selected.Dates
	return nil
}

func openDateRange(ctx context.Context) error {
	open := timeEntriesScript(`
		const input = dateInput();
		if ((!table() && !emptyMessage()) || !input || !visible(input)) return false;
		if (input.getAttribute('aria-expanded') !== 'true') {
			const toggle = input.nextElementSibling;
			(toggle?.matches('[role="button"], button') ? toggle : input).click();
		}
		return true;
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](open)); err != nil {
		return fmt.Errorf("open Workforce date range: %w", err)
	}
	return nil
}

func waitForDateRange(ctx context.Context, dates string) error {
	ready := timeEntriesScript(`
		return dateInput()?.value === ` + strconv.Quote(dates) + ` &&
			!window.carbonPreviousTimeList?.isConnected && (table() !== undefined || emptyMessage() !== undefined);
	`)
	_, err := chromedp.Run(ctx, chromedp.Poll[bool](ready))
	return err
}

type timeEntryPage struct {
	Entries []TimeEntry
	Rows    int
	More    bool
}

func (p *TimeEntries) readEntries(deletableOnly bool) (timeEntryPage, error) {
	ctx, cancel := context.WithTimeout(p.tab, 20*time.Second)
	defer cancel()
	read := timeEntriesScript(`
		const list = table();
		if (!list) return emptyMessage() ? {} : false;
		return { Entries: rows(list, ` + strconv.FormatBool(deletableOnly) + `).map(row => row.details), Rows: entryRowCount(list), More: !!moreButton(list) };
	`)
	page, err := chromedp.Run(ctx, chromedp.Poll[timeEntryPage](read))
	if err != nil {
		return timeEntryPage{}, fmt.Errorf("read Workforce time entries: %w", err)
	}
	return page, nil
}

func (p *TimeEntries) loadMoreEntries(previousRows int, deletableOnly bool) (timeEntryPage, error) {
	ctx, cancel := context.WithTimeout(p.tab, 20*time.Second)
	defer cancel()
	showMore := timeEntriesScript(`
		const list = table();
		const button = list && moreButton(list);
		if (!button || button.disabled || button.getAttribute('aria-disabled') === 'true') return false;
		button.click();
		return true;
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](showMore)); err != nil {
		return timeEntryPage{}, fmt.Errorf("open the next page of Workforce time entries: %w", err)
	}
	loaded := timeEntriesScript(`
		const list = table();
		if (!list) return false;
		const count = entryRowCount(list);
		const button = moreButton(list);
		const finished = text(list.tFoot) === 'All timesheets displayed';
		if (!button && !finished) return false;
		if (button && (button.disabled || button.getAttribute('aria-disabled') === 'true')) return false;
		if (count <= ` + strconv.Itoa(previousRows) + ` && !finished) return false;
		return { Entries: rows(list, ` + strconv.FormatBool(deletableOnly) + `).map(row => row.details), Rows: count, More: !!button };
	`)
	page, err := chromedp.Run(ctx, chromedp.Poll[timeEntryPage](loaded))
	if err != nil {
		return timeEntryPage{}, fmt.Errorf("read the next page of Workforce time entries: %w", err)
	}
	return page, nil
}

func timeEntriesScript(action string) string {
	return `(() => {
		const visible = ` + visibleElement + `;
		const text = node => node?.innerText?.replace(/\s+/g, ' ').trim() ?? '';
		const labels = table => [...table.querySelectorAll('thead th')].map(cell => text(cell));
		const table = () => [...document.querySelectorAll('table')].filter(visible).find(table => {
			const headers = labels(table);
			return ['Time', 'Hours', 'Action'].every(label => headers.includes(label));
		});
		const emptyMessage = () => [...document.querySelectorAll('h1, h2, h3, h4, p, span, strong, div')].find(element =>
			element.childElementCount === 0 && visible(element) &&
			['No time for this date range', 'No time entries found', 'No time entries yet'].includes(text(element)));
		const moreButton = list => [...list.querySelectorAll('tfoot button')].find(button =>
			visible(button) && text(button) === 'Show more');
		const entryRowCount = list => list.querySelectorAll('tbody tr').length;
		const dateInput = () => document.querySelector(` + strconv.Quote(dateRangeInput) + `);
		const dateOptions = () => {
			const menu = document.getElementById(dateInput()?.getAttribute('aria-controls'));
			return [...(menu ?? document).querySelectorAll('[role="option"]')].filter(visible);
		};
		const savePreviousList = dates => {
			window.carbonPreviousTimeList = dateInput().value === dates ? null : (table() ?? emptyMessage());
		};
	` + committedTimeRows + `
		const rows = (list, deletableOnly) => {
			const headers = labels(list);
			const entries = [];
			for (const [row, {entry, button}] of committedRows(list)) {
				if (!visible(row) || row.getAttribute('aria-hidden') === 'true') continue;
				const data = entry?.timeData;
				if (deletableOnly && (!data?.id || data.isTimeOffEntry || !button || !visible(button) ||
					button.disabled || button.getAttribute('aria-disabled') === 'true')) continue;
				const cell = label => text(row.cells[headers.indexOf(label)]);
				const date = String(entry.date ?? '').slice(0, 10);
				if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || !cell('Hours')) continue;
				entries.push({button, details: {
					ID: String(data?.id ?? entry.id), Version: String(data?.meta?.version ?? ''), Date: date,
					Time: cell('Time'), Hours: cell('Hours'), Customer: cell('Customer') || cell('Customer/Project'),
					Service: cell('Service'), Notes: cell('Notes')
				}});
			}
			return entries;
		};
	` + action + `})()`
}
