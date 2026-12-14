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
	ID                   string
	Version              string
	Date                 string
	Time                 string
	Hours                string
	Minutes              *int `json:",omitempty"`
	Customer             string
	CustomerColumnHidden bool `json:",omitempty"`
	TimeOff              bool `json:",omitempty"`
	Service              string
	Notes                string
	period               string
}

func (b Browser) OpenTimeEntries(ctx context.Context) (*TimeEntries, error) {
	page, _, err := b.openTimeEntries(ctx, nil)
	return page, err
}

// OpenAuthenticatedTimeEntries keeps the signed-in tab open for the operation that requested it.
func (b Browser) OpenAuthenticatedTimeEntries(ctx context.Context, options SignInOptions) (*TimeEntries, SignInOutcome, error) {
	return b.openTimeEntries(ctx, &options)
}

func (b Browser) openTimeEntries(ctx context.Context, options *SignInOptions) (*TimeEntries, SignInOutcome, error) {
	tab, closeTab, err := b.open(ctx, options != nil && options.Visible)
	if err != nil {
		return nil, 0, err
	}
	stage, err := openTimePage(tab, 30*time.Second)
	if err != nil {
		closeTab()
		return nil, 0, fmt.Errorf("open Workforce Time entries: %w", err)
	}
	page := &TimeEntries{tab: tab, closeTab: func() {
		// Let Chromium save any renewed session cookies before releasing the profile.
		if tab.Err() == nil {
			_ = closeLoginBrowser(tab)
		}
		closeTab()
	}}
	if stage == signInComplete {
		return page, ReusedSession, nil
	}
	if options == nil {
		closeTab()
		return nil, 0, ErrSignInRequired
	}
	outcome, err := b.signIn(tab, stage, *options)
	if err != nil {
		closeTab()
		return nil, 0, err
	}
	return page, outcome, nil
}

func (p *TimeEntries) Close() {
	p.closeTab()
}

func (p *TimeEntries) Recent() ([]TimeEntry, error) {
	return p.recent("delete")
}

func (p *TimeEntries) RecentEditable() ([]TimeEntry, error) {
	return p.recent("edit")
}

func (p *TimeEntries) recent(action string) ([]TimeEntry, error) {
	const limit = 10
	entries, err := p.entriesForPeriod("This month", action, func(entries []TimeEntry) bool { return len(entries) >= limit })
	if err != nil {
		return nil, err
	}
	if remaining := limit - len(entries); remaining > 0 {
		previous, err := p.entriesForPeriod("Last month", action, func(entries []TimeEntry) bool { return len(entries) >= remaining })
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
	entries, err := p.readPages("", nil)
	if err != nil {
		return nil, err
	}
	sortTimeEntries(entries)
	return entries, nil
}

func sortTimeEntries(entries []TimeEntry) {
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Date > entries[j].Date })
}

func (p *TimeEntries) entriesForPeriod(period, action string, enough func([]TimeEntry) bool) ([]TimeEntry, error) {
	if err := p.selectPeriod(period); err != nil {
		return nil, err
	}
	entries, err := p.readPages(action, enough)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		entries[i].period = period
	}
	return entries, nil
}

func (p *TimeEntries) readPages(action string, enough func([]TimeEntry) bool) ([]TimeEntry, error) {
	page, err := p.readEntries(action)
	if err != nil {
		return nil, err
	}
	for page.More && (enough == nil || !enough(page.Entries)) {
		page, err = p.loadMoreEntries(page.Rows, action)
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
		if (dateOptions().some(option => option.innerText.trim().includes('\n'))) return true;
		if (input.getAttribute('aria-expanded') === 'true') return false;
		// The visible input can render before Workforce attaches its event handler.
		const now = performance.now();
		const lastClick = window.carbonDateRangeClick;
		if (lastClick?.input === input && now - lastClick.at < 250) return false;
		window.carbonDateRangeClick = {input, at: now};
		const toggle = input.nextElementSibling;
		(toggle?.matches('[role="button"], button') ? toggle : input).click();
		return false;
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
	Problem string
}

func (p *TimeEntries) readEntries(action string) (timeEntryPage, error) {
	ctx, cancel := context.WithTimeout(p.tab, 20*time.Second)
	defer cancel()
	read := timeEntriesScript(`
		const list = table();
		if (!list) return emptyMessage() ? {} : false;
		return readPage(list, ` + strconv.Quote(action) + `);
	`)
	page, err := chromedp.Run(ctx, chromedp.Poll[timeEntryPage](read))
	if err != nil {
		return timeEntryPage{}, fmt.Errorf("read Workforce time entries: %w", err)
	}
	return page, page.err()
}

func (p *TimeEntries) loadMoreEntries(previousRows int, action string) (timeEntryPage, error) {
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
		return readPage(list, ` + strconv.Quote(action) + `);
	`)
	page, err := chromedp.Run(ctx, chromedp.Poll[timeEntryPage](loaded))
	if err != nil {
		return timeEntryPage{}, fmt.Errorf("read the next page of Workforce time entries: %w", err)
	}
	return page, page.err()
}

func (p timeEntryPage) err() error {
	if p.Problem != "" {
		return errors.New(p.Problem)
	}
	return nil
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
		const enabled = button => button && visible(button) && !button.disabled && button.getAttribute('aria-disabled') !== 'true';
		const rows = (list, action) => {
			const headers = labels(list);
			const hasCustomerColumn = headers.includes('Customer') || headers.includes('Customer/Project');
			const entries = [];
			for (const [row, {entry, button}] of committedRows(list)) {
				if (action !== 'totals' && (!visible(row) || row.getAttribute('aria-hidden') === 'true')) continue;
				const data = entry?.timeData;
				const cell = label => text(row.cells[headers.indexOf(label)]);
				const loggedTime = cell('Time');
				const customer = cell('Customer') || cell('Customer/Project');
				const service = cell('Service');
				let control = button;
				if (action === 'edit') {
					if (loggedTime && loggedTime !== '-' && loggedTime !== '—') continue;
					if (hasCustomerColumn && ['', '-', '—', 'No customer'].includes(customer)) continue;
					if (headers.includes('Service') && ['', '-', '—'].includes(service)) continue;
					const edits = [...(row.cells[headers.indexOf('Action')]?.querySelectorAll('button, [role="button"], a') ?? [])]
						.filter(el => enabled(el) && (text(el) === 'Edit' || el.getAttribute('aria-label') === 'Edit'));
					control = edits.length === 1 ? edits[0] : null;
				}
				if ((action === 'edit' || action === 'delete') && (!data?.id || data.isTimeOffEntry || !enabled(control))) continue;
				const date = String(entry.date ?? '').slice(0, 10);
				if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || !cell('Hours')) continue;
				entries.push({button: control, details: {
					ID: String(data?.id ?? entry.id), Version: String(data?.meta?.version ?? ''), Date: date,
					Time: loggedTime, Hours: cell('Hours'), Customer: customer, Service: service, Notes: cell('Notes'),
					CustomerColumnHidden: !hasCustomerColumn,
					TimeOff: !!data?.isTimeOffEntry,
					// Workforce reports total minutes, alongside the hours value used for display.
					Minutes: Number.isInteger(entry.minutes) ? entry.minutes : undefined
				}});
			}
			return entries;
		};
		const readCompleteEntries = (list, action) => {
			const headers = labels(list);
			if (action === 'totals' && !headers.includes('Customer') && !headers.includes('Customer/Project')) {
				return {Problem: 'Show the Customer column in Workforce to sync Costpoint hours'};
			}
			const records = [...list.querySelectorAll('tbody tr')].filter(row =>
				row.cells.length === headers.length ||
				!row.querySelector('[colspan] button[aria-expanded], [scope="row"][colspan]'));
			const entries = rows(list, 'totals').map(row => row.details);
			if (entries.length !== records.length || !entries.length) {
				return {Problem: 'Could not read all Workforce time entries for this range'};
			}
			return {Entries: entries};
		};
		const readPage = (list, action) => {
			const contents = action === 'totals' || action === 'review' ? readCompleteEntries(list, action) : {Entries: rows(list, action).map(row => row.details)};
			return {...contents, Rows: entryRowCount(list), More: !!moreButton(list)};
		};
	` + action + `})()`
}
