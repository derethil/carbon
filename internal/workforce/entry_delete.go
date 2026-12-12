package workforce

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

const deleteMenu = `ul[role="menu"][class*="ComboLink-menuList"]`

const deleteConfirmation = `
	const dialog = [...document.querySelectorAll('[role="dialog"], [role="alertdialog"]')].filter(element =>
		visible(element) && text(element).includes('Are you sure you want to delete this time entry?'));
	const buttons = dialog.length === 1 ? [...dialog[0].querySelectorAll('button')].filter(button =>
		visible(button) && !button.disabled && button.getAttribute('aria-disabled') !== 'true' && text(button) === 'Yes') : [];
`

func (p *TimeEntries) Delete(entry TimeEntry) error {
	found := func(entries []TimeEntry) bool {
		return slices.ContainsFunc(entries, func(candidate TimeEntry) bool { return candidate.ID == entry.ID })
	}
	if _, err := p.entriesForPeriod(entry.period, found); err != nil {
		return err
	}
	expected, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("identify Workforce time entry: %w", err)
	}
	selectEntry := `
		const expected = ` + string(expected) + `;
		const list = table();
		if (!list) return false;
		const matches = rows(list, true).filter(row => row.details.ID === expected.ID);
		if (matches.length !== 1 || !Object.keys(expected).every(key => matches[0].details[key] === expected[key])) return false;
		const button = matches[0].button;
		const menus = [...document.querySelectorAll('` + deleteMenu + `')].filter(visible);
	`
	ctx, cancel := context.WithTimeout(p.tab, 12*time.Second)
	defer cancel()
	openMenu := timeEntriesScript(selectEntry + `
		if (menus.length !== 0) return false;
		window.carbonDeleteMenuButton = button;
		button.click();
		return true;
	`)
	opened, err := chromedp.Run(ctx, chromedp.Evaluate[bool](openMenu))
	if err != nil {
		return fmt.Errorf("open actions for the selected Workforce entry: %w", err)
	}
	if !opened {
		return errors.New("the selected Workforce entry or its available actions changed. Choose the entry again")
	}

	openConfirmation := timeEntriesScript(selectEntry + `
		if (button !== window.carbonDeleteMenuButton || menus.length !== 1) return false;
		const controls = button.getAttribute('aria-controls');
		if (controls && menus[0].id !== controls) return false;
		const actions = [...menus[0].querySelectorAll('[role="menuitem"]')].filter(item =>
			visible(item) && item.getAttribute('aria-disabled') !== 'true' && text(item) === 'Delete');
		if (actions.length !== 1) return false;
		actions[0].click();
		return true;
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](openConfirmation)); err != nil {
		return fmt.Errorf("Workforce did not offer Delete for the selected entry: %w", err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](timeEntriesScript(deleteConfirmation+`return buttons.length === 1;`))); err != nil {
		return fmt.Errorf("open the Workforce time entry delete confirmation: %w", err)
	}

	confirm, cancelConfirm := context.WithTimeout(p.tab, 20*time.Second)
	defer cancelConfirm()
	confirmed, err := chromedp.Run(confirm, chromedp.Evaluate[bool](timeEntriesScript(selectEntry+deleteConfirmation+`
		if (button !== window.carbonDeleteMenuButton) return false;
		if (buttons.length !== 1) return false;
		buttons[0].click();
		return true;
	`)))
	if err != nil {
		return fmt.Errorf("could not confirm the Workforce Delete click: %w. Check Time entries before retrying", err)
	}
	if !confirmed {
		return errors.New("the Workforce delete confirmation changed. Choose the entry again")
	}
	return p.verifyDeletion(confirm, entry.ID)
}

func (p *TimeEntries) verifyDeletion(ctx context.Context, id string) error {
	read := timeEntriesScript(`
		const id = ` + strconv.Quote(id) + `;
		const notices = [...document.querySelectorAll('[role="alert"], [role="status"], [class*="ToastMessage"], [class*="PageMessage"]')]
			.filter(visible).map(text);
		const error = notices.find(message => /couldn.t delete your time entry|time entry can.t be deleted/i.test(message));
		if (error) return { Error: error };
		if (!notices.some(message => message.includes('Time entry deleted.'))) return false;
		const list = table();
		if (list && [...committedRows(list).values()].some(record => String(record.entry.timeData?.id) === id)) return false;
		return { Deleted: true };
	`)
	result, err := chromedp.Run(ctx, chromedp.Poll[struct {
		Deleted bool
		Error   string
	}](read))
	if err != nil {
		return fmt.Errorf("Workforce did not confirm the deletion: %w. Check Time entries before retrying", err)
	}
	if result.Error != "" {
		return fmt.Errorf("Workforce reported a delete error: %s\nCheck Time entries before retrying", result.Error)
	}
	if !result.Deleted {
		return errors.New("Workforce did not confirm the deletion. Check Time entries before retrying")
	}
	return nil
}
