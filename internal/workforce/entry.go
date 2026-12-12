package workforce

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

const (
	addTimeButton     = `button[id^="ids-ts-dropdown-button-anchor"]:not(:disabled)`
	singleEntryOption = `//*[@role="option" and normalize-space(.)="Single time entry"]`
	entryForm         = `[role="dialog"]:has(input[aria-label="Duration (hh:mm)"])`
	customerField     = entryForm + ` input:is([aria-label="Customer *"], [aria-label="Customer"])`
	serviceField      = entryForm + ` input[aria-label="Service *"]`
	dateField         = entryForm + ` input[id^="IDSDatePickerInput"]`
	durationField     = entryForm + ` input[aria-label="Duration (hh:mm)"]`
	notesField        = entryForm + ` textarea`
)

type EntryForm struct {
	tab      context.Context
	closeTab func()
	original *TimeEntry
}

func (b Browser) OpenTimeEntry(ctx context.Context) (*EntryForm, error) {
	page, err := b.OpenTimeEntries(ctx)
	if err != nil {
		return nil, err
	}
	return page.OpenEntryForm()
}

func (page *TimeEntries) OpenEntryForm() (*EntryForm, error) {
	load, cancel := context.WithTimeout(page.tab, 30*time.Second)
	defer cancel()
	if err := chromedp.Do(load,
		chromedp.Click(chromedp.CSS(addTimeButton)),
		chromedp.Click(chromedp.Search(singleEntryOption)),
		chromedp.WaitVisible(chromedp.CSS(notesField)),
	); err != nil {
		page.Close()
		return nil, fmt.Errorf("open Workforce's Single time entry form: %w", err)
	}
	return &EntryForm{tab: page.tab, closeTab: page.closeTab}, nil
}

func (f *EntryForm) Close() {
	if f.closeTab != nil {
		f.closeTab()
	}
}

func (f *EntryForm) Employer() (string, error) {
	ctx, cancel := context.WithTimeout(f.tab, 8*time.Second)
	defer cancel()
	employer, err := chromedp.Run(ctx, chromedp.Evaluate[string](`
	  document.querySelector('[aria-label="Choose employer"]')?.innerText.trim() || ''
	`))
	if err != nil {
		return "", fmt.Errorf("read Workforce employer: %w", err)
	}
	if employer == "" {
		return "", errors.New("could not identify the current Workforce employer")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(employer))), nil
}

func (f *EntryForm) setTime(date time.Time, minutes int) error {
	ctx, cancel := context.WithTimeout(f.tab, 12*time.Second)
	defer cancel()
	if err := setEntryInput(ctx, dateField, date.Format("01/02/2006")); err != nil {
		return fmt.Errorf("set entry date: %w", err)
	}
	if err := setEntryInput(ctx, durationField, fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)); err != nil {
		return fmt.Errorf("set entry duration: %w", err)
	}
	return nil
}

func (f *EntryForm) setNotes(notes string) error {
	ctx, cancel := context.WithTimeout(f.tab, 8*time.Second)
	defer cancel()
	if err := setEntryInput(ctx, notesField, notes); err != nil {
		return fmt.Errorf("set entry notes: %w", err)
	}
	return nil
}

func setEntryInput(ctx context.Context, selector, text string) error {
	if err := focusEntryInput(ctx, selector, true); err != nil {
		return err
	}
	change := chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: text})
		return err
	})
	if text == "" {
		return chromedp.Do(ctx, chromedp.KeyEvent(kb.Backspace), chromedp.KeyEvent(kb.Tab))
	}
	return chromedp.Do(ctx, change, chromedp.KeyEvent(kb.Tab))
}

func focusEntryInput(ctx context.Context, selector string, selectText bool) error {
	focus := `(() => {
	  const field = document.querySelector(` + strconv.Quote(selector) + `);
	  if (!field || field.disabled || field.readOnly || !field.getClientRects().length) return false;
	  field.focus();
	  if (` + strconv.FormatBool(selectText) + `) field.select();
	  return document.activeElement === field;
	})()`
	_, err := chromedp.Run(ctx, chromedp.Poll[bool](focus))
	return err
}
