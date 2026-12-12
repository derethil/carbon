package workforce

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chromedp/chromedp"
)

const saveEntryButton = `//*[@role="dialog"][.//input[@aria-label="Duration (hh:mm)"]]//button[normalize-space(.)="Save" and not(@disabled) and not(@aria-disabled="true")]`

const entrySaveFeedback = `(() => {
	const visible = element => element.getClientRects().length && getComputedStyle(element).visibility === 'visible';
	const alert = selector => [...document.querySelectorAll(selector)].find(visible);
	const failure = alert('[data-testid="SingleTimeHOCErrorPageMessage"], [data-automation-id="SingleTimeHOCErrorPageMessage"]');
	if (failure?.innerText.trim()) return { Error: failure.innerText.trim() };
	const pending = alert('[data-testid="SingleTimeHOCPendingSavePageMessage"], [data-automation-id="SingleTimeHOCPendingSavePageMessage"]');
	if (pending) return { Pending: true };
	const toasts = document.querySelectorAll('[class*="SuccessToast__StyledToastMessage"], [role="status"], [role="alert"]');
	if ([...toasts].some(element => visible(element) && element.innerText.trim() === 'Time entry added.')) {
		return { Saved: true };
	}
	return false;
})()`

func (f *EntryForm) Save() error {
	button := chromedp.Search(saveEntryButton)
	ready, cancelReady := context.WithTimeout(f.tab, 8*time.Second)
	defer cancelReady()
	if err := chromedp.Do(ready, chromedp.WaitVisible(button)); err != nil {
		return fmt.Errorf("find an enabled Workforce Save button: %w", err)
	}
	if f.original != nil {
		match, err := matchTimeEntry(*f.original, "")
		if err != nil {
			return err
		}
		current, err := chromedp.Run(ready, chromedp.Evaluate[bool](timeEntriesScript(match+`return true;`)))
		if err != nil {
			return fmt.Errorf("verify the original Workforce entry before saving: %w", err)
		}
		if !current {
			return errors.New("the original Workforce entry changed while it was being edited. Choose the entry again")
		}
	}

	ctx, cancel := context.WithTimeout(f.tab, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(ctx, chromedp.Click(button)); err != nil {
		return fmt.Errorf("could not confirm the Workforce Save click: %w. Check Time entries before retrying", err)
	}

	// The form stays open after Save. The success toast follows the server response.
	feedback, err := chromedp.Run(ctx, chromedp.Poll[struct {
		Saved   bool
		Pending bool
		Error   string
	}](entrySaveFeedback))
	if err != nil {
		return fmt.Errorf("Workforce did not confirm the save: %w. Check Time entries before retrying", err)
	}
	if feedback.Error != "" {
		return fmt.Errorf("Workforce reported a save error: %s\nCheck Time entries before retrying", feedback.Error)
	}
	if feedback.Pending {
		return errors.New("Workforce is still saving the entry. Check Time entries before retrying")
	}
	if !feedback.Saved {
		return errors.New("Workforce did not confirm the save. Check Time entries before retrying")
	}
	return nil
}
