package costpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/chromedp/chromedp"
)

type Timesheet struct {
	Ending time.Time
	Dates  []time.Time
	Status string
	Lines  []TimesheetLine

	snapshot string
	employee string
}

func (sheet Timesheet) IsSigned() bool {
	return signedStatus(sheet.Status)
}

type TimesheetLine struct {
	ChargeLine
	Hours []string
}

type TimesheetReview struct {
	browser         Browser
	tab             context.Context
	closeTab        func()
	readCredentials func() (Credentials, error)
}

func (b Browser) OpenReview(ctx context.Context, readCredentials func() (Credentials, error)) (*TimesheetReview, error) {
	tab, closeTab, err := b.openTimesheetTab(ctx, readCredentials)
	if err != nil {
		return nil, err
	}
	return &TimesheetReview{browser: b, tab: tab, closeTab: closeTab, readCredentials: readCredentials}, nil
}

func (r *TimesheetReview) Close() {
	r.closeTab()
}

const reviewGrid = timesheetElements + timesheetColumns + timesheetSaveControl + `
	const readSheet = (confirming = false) => {
		if (!visible(grid) || !period?.value || !status?.innerText.trim()) return 'Costpoint timesheet is unavailable';
		if (confirming ? hasUnsavedChanges : !cleanSheet()) return 'Costpoint timesheet has unsaved changes or an open dialog';
		const days = dayColumns();
		if (project < 0 || !days.length) return 'Costpoint timesheet dates or projects are unavailable';
		const lines = [];
		for (const row of timeRows()) {
			const projectField = inputAt(row, project);
			const hours = days.map(day => inputAt(row,day.index));
			if (!projectField || hours.some(field => !field || !/^DAY\d+_HRS-/.test(field.id) || !visible(field))) {
				return 'Could not read every Costpoint charge line and hour cell';
			}
			lines.push({
				...chargeAt(row), Hours: hours.map(field => field.value.trim()),
			});
		}
		return {
			Ending: period.value.trim(), Dates: days.map(day => day.date), Status: status.innerText.trim(), Lines: lines,
			Employee: app.querySelector('input[id="EMPL_ID"]')?.value.trim() || window.userid,
		};
	};
`

func (r *TimesheetReview) script(otherwise, script string) string {
	return costpointPageScript(r.browser.origin, otherwise, reviewGrid+script)
}

func (r *TimesheetReview) Read() (Timesheet, error) {
	ctx, cancel := context.WithTimeout(r.tab, 8*time.Second)
	defer cancel()
	read := r.script(`"Costpoint timesheet moved to another site"`, `
		const sheet = readSheet();
		return typeof sheet === 'string' ? sheet : JSON.stringify(sheet);
	`)
	raw, err := chromedp.Run(ctx, chromedp.Evaluate[string](read))
	if err != nil {
		return Timesheet{}, fmt.Errorf("read the Costpoint timesheet: %w", err)
	}
	if raw == "" || raw[0] != '{' {
		return Timesheet{}, fmt.Errorf("read the Costpoint timesheet: %s", raw)
	}
	var view struct {
		Ending, Status, Employee string
		Dates                    []string
		Lines                    []TimesheetLine
	}
	if err := json.Unmarshal([]byte(raw), &view); err != nil {
		return Timesheet{}, fmt.Errorf("read the Costpoint timesheet: %w", err)
	}
	ending, err := parseCostpointDate(view.Ending)
	if err != nil {
		return Timesheet{}, err
	}
	const daysInWeek = 7
	if len(view.Dates) != daysInWeek {
		return Timesheet{}, fmt.Errorf("could not read all seven date columns for the Costpoint week ending %s", ending.Format(time.DateOnly))
	}
	sheet := Timesheet{Ending: ending, Status: view.Status, Lines: view.Lines, snapshot: raw, employee: view.Employee}
	for i, label := range view.Dates {
		date, err := parseCostpointDate(label)
		if err != nil {
			return Timesheet{}, err
		}
		expected := ending.AddDate(0, 0, i+1-len(view.Dates))
		if !date.Equal(expected) {
			return Timesheet{}, errors.New("Costpoint hour columns do not match the displayed period")
		}
		sheet.Dates = append(sheet.Dates, date)
	}
	return sheet, nil
}

func (r *TimesheetReview) refresh() error {
	return r.browser.loadTimesheet(r.tab, r.readCredentials)
}

func (r *TimesheetReview) SetHours(sheet Timesheet, charge ChargeLine, day DailyHours) error {
	if err := r.refresh(); err != nil {
		return err
	}
	current, err := r.Read()
	if err != nil {
		return err
	}
	if current.snapshot != sheet.snapshot {
		return errors.New("the Costpoint timesheet changed after review. Run review again")
	}
	return r.browser.updateDay(r.tab, r.readCredentials, charge.trimmed(), day)
}

const signControls = `
	const signLabel = node => (node.value || node.innerText || node.getAttribute('aria-label') ||
		node.getAttribute('title') || '').trim().replace(/\s+/g,' ');
	const enabled = node => visible(node) && !node.disabled && node.getAttribute('dis') !== '1' &&
		node.getAttribute('aria-disabled') !== 'true';
	const buttons = 'button, input[type="button"], input[type="submit"], [role="button"], .actBtn, .rsTbBtn';
	const signDialogs = () => {
		const active = window.MP?.openModalDialogs?.at(-1)?.dlgDivRef;
		if (visible(active)) return [active];
		return [...document.querySelectorAll('[role="alertdialog"], [role="dialog"], dialog[open], [aria-modal="true"]')]
			.filter(visible).filter((node, _, all) => !all.some(child => child !== node && node.contains(child)));
	};
	const signMessage = node => node.innerText.trim().replace(/\s+/g,' ');
	const signingPrompt = /^(?:(?:do you|are you sure you) want to )?sign (?:this|the|your) timesheet\?$/i;
	const signatureConfirmation = node => {
		if (node.id !== 'confirmDiv') return null;
		const messages = [...node.querySelectorAll('[id="confirmText"]')].filter(visible);
		const controls = [...node.querySelectorAll('[id="confirmOkBtn"]')].filter(enabled);
		if (messages.length !== 1 || controls.length !== 1) return null;
		const content = signMessage(node);
		const button = controls[0];
		if (!signingPrompt.test(signMessage(messages[0])) || !/^(sign(?: timesheet)?|yes|ok)$/i.test(signLabel(button)) ||
			/\b(?:unsign|undo|revoke|warning|unsaved|unable|error)\b/i.test(content)) return null;
		return {button, content};
	};
`

func (r *TimesheetReview) Sign(sheet Timesheet, confirmDialog func(string) (bool, error)) (bool, error) {
	if sheet.Status != "Open" || sheet.snapshot == "" {
		return false, errors.New("only an open, reviewed Costpoint timesheet can be signed")
	}
	if err := r.refresh(); err != nil {
		return false, err
	}
	result, err := r.requestSignature(sheet, confirmDialog)
	if err != nil {
		return false, err
	}
	if !result.Done {
		if result.Message == "" {
			return false, nil
		}
		confirmed, err := confirmDialog(result.Message)
		if err != nil || !confirmed {
			return false, err
		}
		if err := r.confirmSignature(sheet, result.Message); err != nil {
			return false, err
		}
	}
	if err := r.refresh(); err != nil {
		return false, fmt.Errorf("Costpoint may have signed the timesheet. Could not verify: %w", err)
	}
	persisted, err := r.Read()
	if err != nil {
		return false, fmt.Errorf("Costpoint may have signed the timesheet. Could not verify: %w", err)
	}
	if !persisted.Ending.Equal(sheet.Ending) || persisted.employee != sheet.employee || !persisted.IsSigned() {
		return false, fmt.Errorf("could not verify the signature on the Costpoint timesheet ending %s", sheet.Ending.Format(time.DateOnly))
	}
	if !matchesReviewedHours(sheet, persisted) {
		return false, errors.New("Costpoint shows a signed timesheet with hours or charge lines that differ from the review. Check the signed sheet in Costpoint")
	}
	return true, nil
}

type signatureResponse struct {
	Done             bool
	Message, Problem string
}

func (r *TimesheetReview) clickSign(ctx context.Context, sheet Timesheet) (signatureResponse, error) {
	start := r.script(`"Costpoint timesheet moved to another site"`, signControls+`
		const current = readSheet();
		if (typeof current === 'string') return current;
		if (JSON.stringify(current) !== `+strconv.Quote(sheet.snapshot)+`) return 'the Costpoint timesheet changed after review';
		const matches = [...app.querySelectorAll(buttons)].filter(button =>
			enabled(button) && /^Sign(?: Timesheet)?$/i.test(signLabel(button)));
		if (matches.length !== 1) return 'could not identify one enabled Sign control on the Costpoint timesheet';
		matches[0].click();
		return '';
	`)
	if problem, err := chromedp.Run(ctx, chromedp.Evaluate[string](start)); err != nil {
		return signatureResponse{}, fmt.Errorf("click Costpoint Sign: %w. Check the sheet before retrying", err)
	} else if problem != "" {
		return signatureResponse{}, errors.New(problem)
	}
	followup := r.script(`{Problem: "Costpoint moved to another site during signing"}`, signControls+`
		if (['Signed', 'Approved', 'Processed'].includes(status?.innerText.trim())) return {Done: true};
		const dialogs = signDialogs();
		if (!dialog() && !dialogs.length) return false;
		if (dialogs.length !== 1) return {Problem: 'Costpoint displayed an unrecognized signing dialog'};
		const confirmation = signatureConfirmation(dialogs[0]);
		if (!confirmation) {
			return {Problem: signMessage(dialogs[0]) || 'Costpoint displayed an unrecognized signing dialog'};
		}
		return {Message: confirmation.content};
	`)
	result, err := chromedp.Run(ctx, chromedp.Poll[signatureResponse](followup))
	if err != nil {
		return signatureResponse{}, fmt.Errorf("Costpoint did not confirm signing: %w. Check the sheet before retrying", err)
	}
	if result.Problem != "" {
		return signatureResponse{}, fmt.Errorf("Costpoint could not confirm signing: %s", result.Problem)
	}
	return result, nil
}

func matchesReviewedHours(reviewed, saved Timesheet) bool {
	return slices.EqualFunc(reviewed.Dates, saved.Dates, time.Time.Equal) &&
		slices.EqualFunc(reviewed.Lines, saved.Lines, func(a, b TimesheetLine) bool {
			return a.ChargeLine == b.ChargeLine && slices.EqualFunc(a.Hours, b.Hours, func(before, after string) bool {
				if before == after {
					return true
				}
				if before == "" {
					before = "0"
				}
				return hoursMatch(after, before)
			})
		})
}

func (r *TimesheetReview) confirmSignature(sheet Timesheet, message string) error {
	ctx, cancel := context.WithTimeout(r.tab, 20*time.Second)
	defer cancel()
	confirm := r.script("false", signControls+`
		if (JSON.stringify(readSheet(true)) !== `+strconv.Quote(sheet.snapshot)+`) return false;
		const dialogs = signDialogs();
		if (dialogs.length !== 1) return false;
		const confirmation = signatureConfirmation(dialogs[0]);
		if (!confirmation || confirmation.content !== `+strconv.Quote(message)+`) return false;
		confirmation.button.click();
		return true;
	`)
	if ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](confirm)); err != nil {
		return fmt.Errorf("confirm the Costpoint signature: %w. Check the sheet before retrying", err)
	} else if !ok {
		return errors.New("Costpoint's signature confirmation changed")
	}
	signed := r.script("false", `
		return ['Signed', 'Approved', 'Processed'].includes(status?.innerText.trim());
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](signed)); err != nil {
		return fmt.Errorf("Costpoint did not confirm the signature: %w. Check the sheet before retrying", err)
	}
	return nil
}
