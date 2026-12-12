package workforce

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/chromedp/chromedp"
)

type EntryChoice struct {
	Label    string
	Value    string
	ID       string
	Selected bool
}

const describeEntryChoice = `option => {
  const main = option.querySelector('[class*="CustomerDropdown__MainLabel"]');
  const details = option.querySelector('[class*="CustomerDropdown__SubLabel"]')?.innerText.trim();
  const value = (main ?? option).innerText.trim();
  return { ID: option.id, Value: value, Label: details ? value + ' (' + details + ')' : value,
    Selected: option.getAttribute('aria-selected') === 'true' };
}`

func (f *EntryForm) Customers(ctx context.Context) ([]EntryChoice, error) {
	return f.readChoices(ctx, customerField, "customer")
}

func (f *EntryForm) SelectCustomer(ctx context.Context, choice EntryChoice) error {
	return f.selectChoice(ctx, customerField, "customer", choice)
}

func (f *EntryForm) Services(ctx context.Context) ([]EntryChoice, error) {
	return f.readChoices(ctx, serviceField, "service")
}

func (f *EntryForm) SelectService(ctx context.Context, choice EntryChoice) error {
	return f.selectChoice(ctx, serviceField, "service", choice)
}

func (f *EntryForm) choiceContext(request context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(f.tab, timeout)
	stop := context.AfterFunc(request, cancel)
	if request.Err() != nil {
		cancel()
	}
	return ctx, func() {
		stop()
		cancel()
	}
}

func (f *EntryForm) readChoices(request context.Context, selector, field string) ([]EntryChoice, error) {
	ctx, cancel := f.choiceContext(request, 15*time.Second)
	defer cancel()

	open := entryChoiceScript(selector, `
	  input.focus();
	  if (input.getAttribute('aria-expanded') !== 'true') input.click();
	  return true;
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](open)); err != nil {
		return nil, fmt.Errorf("open the Workforce %s list: %w", field, err)
	}

	read := entryChoiceScript(selector, `
	  const menu = document.getElementById(input.getAttribute('aria-controls'));
	  if (!menu || !menu.getClientRects().length || menu.getAttribute('aria-busy') === 'true') return false;
	  const options = [...menu.querySelectorAll('[role="option"]')];
	  if (options.length === 0) return false;
	  const describe = `+describeEntryChoice+`;
	  return options
	    .filter(option => option.getAttribute('aria-disabled') !== 'true' && option.getClientRects().length)
	    .map(describe)
	    .filter(option => option.ID && option.Value && !/^(\+\s*)?(add|create) new\b/i.test(option.Value));
	`)
	choices, err := chromedp.Run(ctx, chromedp.Poll[[]EntryChoice](read))
	if err != nil {
		return nil, fmt.Errorf("read the Workforce %s list: %w", field, err)
	}
	if len(choices) == 0 {
		return nil, fmt.Errorf("Workforce has no selectable %s options", field)
	}
	return choices, nil
}

func (f *EntryForm) selectChoice(request context.Context, selector, field string, choice EntryChoice) error {
	ctx, cancel := f.choiceContext(request, 10*time.Second)
	defer cancel()

	click := entryChoiceScript(selector, `
	  const menu = document.getElementById(input.getAttribute('aria-controls'));
	  const item = document.getElementById(`+strconv.Quote(choice.ID)+`);
	  const describe = `+describeEntryChoice+`;
	  if (!menu || !item || !menu.contains(item) || item.getAttribute('aria-disabled') === 'true' ||
	      describe(item).Label !== `+strconv.Quote(choice.Label)+`) return false;
	  item.click();
	  return true;
	`)
	selected, err := chromedp.Run(ctx, chromedp.Evaluate[bool](click))
	if err != nil {
		return fmt.Errorf("select Workforce %s: %w", field, err)
	}
	if !selected {
		return fmt.Errorf("the Workforce %s list changed before the choice could be selected", field)
	}

	committed := entryChoiceScript(selector, `
	  return input.getAttribute('aria-expanded') !== 'true' && input.value.trim() === `+strconv.Quote(choice.Value)+`;
	`)
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](committed)); err != nil {
		return fmt.Errorf("confirm selected Workforce %s: %w", field, err)
	}
	return nil
}

func entryChoiceScript(selector, action string) string {
	return `(() => {
	  const input = document.querySelector(` + strconv.Quote(selector) + `);
	  if (!input || input.disabled || !input.getClientRects().length) return false;
	` + action + `})()`
}
