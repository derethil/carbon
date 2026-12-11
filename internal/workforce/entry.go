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

var ErrSignInRequired = errors.New("Workforce sign-in is required")

const (
	addTimeButton     = `button[id^="ids-ts-dropdown-button-anchor"]:not(:disabled)`
	singleEntryOption = `//*[@role="option" and normalize-space(.)="Single time entry"]`
	entryForm         = `[role="dialog"]:has(input[aria-label="Duration (hh:mm)"])`
	customerField     = entryForm + ` input[aria-label="Customer *"]`
	serviceField      = entryForm + ` input[aria-label="Service *"]`
	dateField         = entryForm + ` input[id^="IDSDatePickerInput"]`
	durationField     = entryForm + ` input[aria-label="Duration (hh:mm)"]`
	notesField        = entryForm + ` textarea`
)

type EntryForm struct {
	tab      context.Context
	closeTab func()
}

func (b Browser) OpenTimeEntry(ctx context.Context) (*EntryForm, error) {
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

	load, cancel := context.WithTimeout(tab, 30*time.Second)
	defer cancel()
	if err := chromedp.Do(load,
		chromedp.Click(chromedp.CSS(addTimeButton)),
		chromedp.Click(chromedp.Search(singleEntryOption)),
		chromedp.WaitVisible(chromedp.CSS(notesField)),
	); err != nil {
		closeTab()
		return nil, fmt.Errorf("open Workforce's Single time entry form: %w", err)
	}
	return &EntryForm{tab: tab, closeTab: closeTab}, nil
}

func (f *EntryForm) Close() {
	f.closeTab()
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
	if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: text})
		return err
	}), chromedp.KeyEvent(kb.Tab)); err != nil {
		return err
	}
	return nil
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
