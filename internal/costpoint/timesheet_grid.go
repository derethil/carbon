package costpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

const timesheetElements = `
	const visible = node => node && node.getClientRects().length > 0 &&
		getComputedStyle(node).visibility === 'visible';
	const app = document.getElementById('TMMTIMESHEET');
	const grid = app?.querySelector('[id="dTbl"][role="grid"]');
	const period = app?.querySelector('input[id="END_DT"]');
	const status = app?.querySelector('[id="S_STATUS_CD"]');
	const busy = () => window.RequestBroker?.isBusy?.() ||
		window.MasterClient?.isClientEnabled?.() === false;
	const dialog = () => (window.MP?.openModalDialogs?.length ?? 0) > 0 ||
		[...document.querySelectorAll('dialog[open]')].some(visible);
	const dismissRegistrationPrompt = () => {
		const prompt = document.querySelector('dialog#pDlg[open]');
		const later = prompt?.querySelector('button#pdlgNo');
		if (!visible(later) || later.disabled || later.innerText.trim() !== 'Maybe later' ||
			!prompt.innerText.includes('register Costpoint as an application on this computer.')) return false;
		later.click();
		return true;
	};
`

// Costpoint omits hidden headers but retains their cells. The tableLabel index
// identifies the corresponding gridcell even when other columns are hidden.
const timesheetColumns = `
	const headers = [...(grid?.querySelectorAll('[role="columnheader"] [id^="tableLabel"]') ?? [])];
	const text = node => node.textContent.trim().replace(/\s+/g,' ');
	const headerIndex = header => Number(/^tableLabel(\d+)$/.exec(header.id)?.[1] ?? -1);
	const dayColumns = () => headers.map(header => ({
		index: headerIndex(header), date: /\d{1,2}\/\d{1,2}\/\d{2,4}$/.exec(text(header))?.[0],
	})).filter(day => day.date).sort((a,b) => a.index - b.index);
	const column = matches => {
		const candidates = headers.filter(header => matches(text(header)));
		return candidates.length === 1 ? headerIndex(candidates[0]) : -1;
	};
	const project = column(label => label === 'Project');
	const locationColumn = column(label => label === 'Location');
	const description = column(label => label === 'Description');
	const inputAt = (row,index) => row.querySelectorAll(':scope > [role="gridcell"]')[index]?.querySelector('input');
	const chargeAt = row => ({
		Project: inputAt(row, project)?.value.trim() ?? '',
		Location: inputAt(row, locationColumn)?.value.trim() ?? '',
		Description: inputAt(row, description)?.value.trim() ?? '',
	});
	const timeRows = () => [...grid.querySelectorAll('[role="row"]')].filter(row => /^row\d+$/.test(row.id) && visible(row));
`

const timesheetHourCell = timesheetColumns + `
	const day = column(label => target.Dates.includes(/\d{1,2}\/\d{1,2}\/\d{2,4}$/.exec(label)?.[0]));
	const state = {Period: period?.value.trim() ?? '', Status: status?.innerText.trim() ?? '', Problem: ''};
	let field;
	if (!grid || !state.Period || !state.Status) {
		state.Problem = 'the Costpoint timesheet grid is unavailable';
	} else if (day < 0) {
		state.Problem = 'the requested date is outside the displayed Costpoint grid';
	} else if (project < 0 || (target.Location && locationColumn < 0) || (target.Description && description < 0)) {
		state.Problem = 'the Costpoint charge columns are unavailable';
	} else {
		const rows = timeRows().map(row => ({row, charge: chargeAt(row)})).filter(({charge}) =>
			charge.Project && (!target.Project || charge.Project === target.Project) &&
			(!target.Location || charge.Location === target.Location) &&
			(!target.Description || charge.Description === target.Description));
		if (rows.length !== 1) {
			state.Problem = rows.length ? 'multiple Costpoint charge lines match. Set costpoint.project, location, or description to select one' : 'the Costpoint charge line was not found';
		} else {
			field = inputAt(rows[0].row,day);
			if (!field || !/^DAY\d+_HRS-/.test(field.id) || !visible(field)) {
				state.Problem = 'the Costpoint hour cell is unavailable';
			} else {
				state.ID = field.id;
				state.Charge = rows[0].charge;
				state.Hours = field.value;
				state.Editable = !field.readOnly && !field.disabled && !field.closest('.cllRO');
			}
		}
	}
`

const timesheetSaveControl = `
	const saveControls = [
		['svBttn', 'Save (F5)'],
		['svCntBttn', 'Save & Continue (F6)'],
	].flatMap(([id, title]) => {
		const button = document.getElementById(id);
		return button?.title === title ? [button] : [];
	});
	const enabledSaves = saveControls.filter(button => !button.disabled &&
		button.getAttribute('dis') !== '1' && button.getAttribute('aria-disabled') !== 'true');
	const hasUnsavedChanges = enabledSaves.length > 0;
	const saveButton = enabledSaves.find(visible);
	const cleanSheet = () => saveControls.length > 0 && !hasUnsavedChanges && !busy() && !dialog();
`

type hourTarget struct {
	ChargeLine
	Date  time.Time `json:"-"`
	Dates []string
}

type hourCell struct {
	ID       string
	Period   string
	Status   string
	Hours    string
	Charge   ChargeLine
	Problem  string
	Editable bool
}

func (b Browser) hourScript(target hourTarget, otherwise, action string) string {
	selection, _ := json.Marshal(target)
	return costpointPageScript(b.origin, otherwise,
		"const target = "+string(selection)+";"+timesheetElements+timesheetHourCell+action)
}

func (b Browser) readHourCell(ctx context.Context, target hourTarget) (hourCell, error) {
	read := b.hourScript(target, `{Problem: "the Costpoint timesheet moved to another site"}`, timesheetSaveControl+`
		if (dismissRegistrationPrompt() || busy()) return false;
		if (!state.Problem && !cleanSheet()) {
			state.Problem = dialog() ? 'an open Costpoint dialog blocks the hour cell' :
				'the Costpoint timesheet has unsaved changes or is not ready to read';
		}
		return state;
	`)
	cell, err := chromedp.Run(ctx, chromedp.Poll[hourCell](read))
	if err != nil {
		return hourCell{}, fmt.Errorf("read the Costpoint hour cell: %w", err)
	}
	if cell.Problem != "" {
		return cell, errors.New(cell.Problem)
	}
	var ending time.Time
	for _, layout := range []string{"1/2/2006", "1/2/06"} {
		if parsed, err := time.ParseInLocation(layout, cell.Period, target.Date.Location()); err == nil {
			ending = parsed
			break
		}
	}
	// Costpoint can abbreviate years in column headers. Anchor the header
	// match to the period's year so it cannot match a different century.
	if ending.IsZero() || target.Date.After(ending) ||
		target.Date.Year() < ending.Year()-1 {
		return cell, errors.New("the requested date does not match the displayed Costpoint period")
	}
	return cell, nil
}

func (b Browser) setHours(tab context.Context, target hourTarget, hours string) (hourCell, bool, error) {
	ctx, cancel := context.WithTimeout(tab, 25*time.Second)
	defer cancel()
	cell, err := b.readHourCell(ctx, target)
	if err != nil {
		return hourCell{}, false, err
	}
	if hoursMatch(cell.Hours, hours) {
		return cell, false, nil
	}
	if signedStatus(cell.Status) {
		actual := cell.Hours
		if actual == "" {
			actual = "0.00"
		}
		return cell, false, SignedHoursMismatch{Date: target.Date, Status: cell.Status, CostpointHours: actual, WorkforceHours: hours}
	}
	if cell.Status != "" && cell.Status != "Open" {
		return hourCell{}, false, fmt.Errorf("the Costpoint timesheet ending %s is %s", cell.Period, cell.Status)
	}
	if !cell.Editable {
		return hourCell{}, false, errors.New("the selected Costpoint hour cell is read-only")
	}

	target.ChargeLine = cell.Charge
	match := `
		const sameCell = !state.Problem && state.Editable && state.Status === 'Open' && state.Period === ` +
		strconv.Quote(cell.Period) + ` && state.ID === ` + strconv.Quote(cell.ID) + ` &&
		Object.keys(state.Charge).every(key => state.Charge[key] === target[key]);
	`
	focus := b.hourScript(target, `'the Costpoint timesheet moved to another site'`, match+timesheetSaveControl+`
		if (dismissRegistrationPrompt() || busy()) return false;
		if (dialog()) return 'an open Costpoint dialog blocks the hour cell';
		if (!sameCell || state.Hours !== `+strconv.Quote(cell.Hours)+`) return 'the Costpoint hour cell changed';
		if (!cleanSheet()) return 'the Costpoint timesheet has unsaved changes or is not ready to edit';
		field.scrollIntoView({block: 'nearest', inline: 'nearest'});
		field.focus();
		field.select();
		return document.activeElement === field ? 'focused' : 'Costpoint did not focus the hour cell';
	`)
	focused, err := chromedp.Run(ctx, chromedp.Poll[string](focus))
	if err != nil {
		return hourCell{}, false, fmt.Errorf("focus the Costpoint hour cell: %w", err)
	}
	if focused != "focused" {
		return hourCell{}, false, errors.New(focused)
	}

	edit := chromedp.Func(func(ctx context.Context, tab *chromedp.Target) error {
		_, err := cdp.Call(ctx, tab, input.InsertText, input.InsertTextParams{Text: hours})
		return err
	})
	if err := chromedp.Do(ctx, edit, chromedp.KeyEvent(kb.Tab)); err != nil {
		return hourCell{}, false, fmt.Errorf("enter Costpoint hours: %w", err)
	}

	submit := b.hourScript(target, "false", match+timesheetSaveControl+`
		if (!sameCell || dialog() || busy() || !saveButton || Number(state.Hours) !== `+hours+`) return false;
		saveButton.click();
		return true;
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](submit)); err != nil {
		return hourCell{}, false, fmt.Errorf("Costpoint did not accept the edit or enable Save: %w", err)
	}

	saved := costpointPageScript(b.origin, "false", timesheetElements+timesheetSaveControl+`
		if (dialog()) return 'dialog';
		return cleanSheet() ? 'finished' : false;
	`)
	result, err := chromedp.Run(ctx, chromedp.Poll[string](saved))
	if err != nil {
		return hourCell{}, false, fmt.Errorf("Costpoint did not confirm the save: %w", err)
	}
	if result != "finished" {
		return hourCell{}, false, errors.New("Costpoint opened a dialog during Save. Review the timesheet in Costpoint")
	}
	return cell, true, nil
}
