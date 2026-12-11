package workforce

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

const (
	intuitSignInOrigin = "https://accounts.intuit.com"
	emailField         = `#iux-identifier-first-international-email-user-id-input`
	passwordField      = `input[type="password"]`
	codeField          = `input#ius-mfa-confirm-code, input[autocomplete="one-time-code"]`
)

const visibleElement = `element =>
    element.getClientRects().length > 0 && getComputedStyle(element).visibility === 'visible'`

const signInStage = `(() => {
  const isVisible = ` + visibleElement + `;
  const visible = selector => [...document.querySelectorAll(selector)].some(isVisible);
  if (location.origin === 'https://workforce.intuit.com' &&
      location.pathname === '/app/payroll-employee-portal-ui/portal/time') {
    const activeTimePage = [...document.querySelectorAll('nav[aria-label="left"] a[aria-current="page"]')]
      .some(link => isVisible(link) && link.textContent.trim() === 'Time entries');
    if (activeTimePage && visible('[aria-label="Choose employer"]')) return 'workforce';
  }
  if (location.origin !== '` + intuitSignInOrigin + `') return '';
  if (visible('` + codeField + `')) return 'code';
  const matchesVerification = ` + verificationButton + `;
  if ([...document.querySelectorAll('button')].some(button => isVisible(button) &&
      (matchesVerification(button, '` + textVerificationLabel + `') || matchesVerification(button, '` + callVerificationLabel + `')))) return 'verification';
  if (visible('` + passwordField + `')) return 'password';
  if (visible('` + emailField + `')) return 'email';
  return '';
})()`

func waitForSignInStep(ctx context.Context, skip ...signInStep) (signInStep, error) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		step, err := chromedp.Run(ctx, chromedp.Evaluate[signInStep](signInStage))
		if err == nil && step != "" && !slices.Contains(skip, step) {
			return step, nil
		}
		if err != nil && !isNavigationError(err) {
			return "", fmt.Errorf("read the Intuit sign-in screen: %w", err)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
		}
	}
}

func isNavigationError(err error) bool {
	var protocol *cdproto.Error
	return errors.As(err, &protocol) && (protocol.Message == "Execution context was destroyed." ||
		protocol.Message == "Cannot find context with specified id")
}

func submitSignInFieldValue(tab context.Context, selector, value string) error {
	step, cancel := context.WithTimeout(tab, 10*time.Second)
	defer cancel()
	location, err := chromedp.Run(step, chromedp.Location())
	if err != nil {
		return fmt.Errorf("read Chromium location: %w", err)
	}
	if !isIntuitSignIn(location) {
		return signInPromptError("sign-in moved to an unexpected page")
	}
	if err := fillSignInField(step, selector, value); err != nil {
		return fmt.Errorf("fill form field: %w", err)
	}
	if err := submitSignInField(step, selector); err != nil {
		return fmt.Errorf("submit form: %w", err)
	}
	return nil
}

func fillSignInField(ctx context.Context, selector, value string) error {
	focus := `(() => {
	  if (location.origin !== '` + intuitSignInOrigin + `') return false;
	  const isVisible = ` + visibleElement + `;
	  const field = [...document.querySelectorAll(` + strconv.Quote(selector) + `)]
	    .find(element => isVisible(element) && !element.disabled && !element.readOnly);
	  if (!field) return false;
	  field.focus();
	  field.select();
	  return document.activeElement === field;
	})()`
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](focus)); err != nil {
		return fmt.Errorf("could not focus the visible input: %w", err)
	}
	if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: value})
		return err
	})); err != nil {
		return fmt.Errorf("Chromium could not enter the value: %w", err)
	}
	return nil
}

func submitSignInField(ctx context.Context, selector string) error {
	click := `(() => {
	  if (location.origin !== '` + intuitSignInOrigin + `') return 'redirected';
	  const isVisible = ` + visibleElement + `;
	  const field = [...document.querySelectorAll(` + strconv.Quote(selector) + `)]
	    .find(element => isVisible(element) && !element.disabled && !element.readOnly);
	  if (!field) return 'missing';
	  const formButton = [...(field.form?.elements ?? [])]
	    .find(element => element.type === 'submit' && isVisible(element));
	  // The MFA widget can render its action outside the field's form.
	  const codeButton = field.id === 'ius-mfa-confirm-code' &&
	    [...document.querySelectorAll('button')].find(element => isVisible(element) &&
	      /^(verify( code)?|confirm( code)?|continue|submit)$/i.test(element.textContent.trim()));
	  const button = codeButton || formButton;
	  if (button) {
	    if (button.disabled) return 'disabled';
	    button.click();
	    return 'submitted';
	  }
	  field.focus();
	  return document.activeElement === field ? 'enter' : 'unfocused';
	})()`
	result, err := chromedp.Run(ctx, chromedp.Evaluate[string](click))
	if err != nil {
		return fmt.Errorf("could not activate the sign-in button: %w", err)
	}
	switch result {
	case "submitted", "redirected":
		return nil
	case "enter":
		return chromedp.Do(ctx, chromedp.KeyEvent(kb.Enter))
	case "disabled":
		return signInPromptError("Intuit disabled the sign-in button after the field was filled")
	case "missing":
		return signInPromptError("Intuit removed the visible sign-in field after it was filled")
	default:
		return signInPromptError("the sign-in field lost focus")
	}
}

func isIntuitSignIn(location string) bool {
	page, err := url.Parse(location)
	return err == nil && page.Scheme+"://"+page.Host == intuitSignInOrigin
}
