package workforce

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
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

const rememberedWorkforceAccounts = `(() => {
  if (location.origin !== '` + intuitSignInOrigin + `' || location.pathname !== '/app/sign-in') return [];
  const isVisible = ` + visibleElement + `;
  const heading = [...document.querySelectorAll('h1, h2, h3, [role="heading"]')].some(node =>
    isVisible(node) && /^let['’]s get you in to QuickBooks Workforce$/i.test(node.innerText.trim()));
  if (!heading) return [];
  return [...document.querySelectorAll('button')].flatMap(button => {
    if (!isVisible(button) || button.disabled || button.getAttribute('aria-disabled') === 'true') return [];
    const description = (button.getAttribute('aria-label') || button.innerText).trim().replace(/\s+/g, ' ');
    const identity = /^(.+?)[\s,]+last accessed\b.+\bon this device\b/i.exec(description)?.[1];
    return identity ? [{button, identity}] : [];
  });
})()`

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
  const methodFor = ` + verificationMethodForButton + `;
  if ([...document.querySelectorAll('button')].some(button => isVisible(button) && !button.disabled && methodFor(button))) return 'verification';
  if (visible('` + passwordField + `')) return 'password';
  if (visible('` + emailField + `')) return 'email';
  if ((` + rememberedWorkforceAccounts + `).length) return 'remembered-account';
  return '';
})()`

const signInStageAfterCode = `(() => {
  if (location.origin === '` + intuitSignInOrigin + `') {
    const problem = (` + verificationCodeProblem + `)(document.body?.innerText.toLowerCase() ?? '');
    if (problem) return problem;
  }
  return ` + signInStage + `;
})()`

func waitForSignInStep(ctx context.Context, skip ...signInStep) (signInStep, error) {
	return waitForSignInScreen(ctx, signInStage, skip...)
}

func waitForSignInScreen(ctx context.Context, script string, skip ...signInStep) (signInStep, error) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		step, err := chromedp.Run(ctx, chromedp.Evaluate[signInStep](script))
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

// selectRememberedWorkforceAccount reports whether Intuit needs to open the email form for a different account.
func selectRememberedWorkforceAccount(tab context.Context, readEmail func() (string, error)) (bool, error) {
	if readEmail == nil {
		return false, signInPromptError("Carbon needs the Workforce email before choosing a remembered account")
	}
	email, err := readEmail()
	if err != nil {
		return false, err
	}
	email = strings.TrimSpace(email)
	if email == "" {
		return false, signInPromptError("Carbon needs the Workforce email before choosing a remembered account")
	}
	ctx, cancel := context.WithTimeout(tab, 5*time.Second)
	defer cancel()
	choose := `(() => {
	  const accounts = ` + rememberedWorkforceAccounts + `;
	  if (!accounts.length) return 'changed';
	  const email = ` + strconv.Quote(email) + `.toLowerCase();
	  const matching = accounts.filter(({identity}) => identity.toLowerCase() === email);
	  if (matching.length === 1) {
	    matching[0].button.click();
	    return 'matched';
	  }
	  if (matching.length > 1) return 'ambiguous';
	  const isVisible = ` + visibleElement + `;
	  const alternatives = [...document.querySelectorAll('button')].filter(button =>
	    isVisible(button) && !button.disabled && button.getAttribute('aria-disabled') !== 'true' &&
	    [button.getAttribute('aria-label'), button.innerText].some(label => /^Use a different account[\s,]*$/i.test(label?.trim() ?? '')));
	  if (alternatives.length !== 1) return 'no-match';
	  alternatives[0].click();
	  return 'different-account';
	})()`
	result, err := chromedp.Run(ctx, chromedp.Evaluate[string](choose))
	if err != nil {
		return false, fmt.Errorf("select the remembered Workforce account: %w", err)
	}
	switch result {
	case "matched":
		return false, nil
	case "different-account":
		return true, nil
	case "changed":
		return false, signInPromptError("Intuit changed the remembered account picker")
	case "ambiguous":
		return false, signInPromptError("Intuit offers multiple remembered accounts for the Workforce email. Choose the account in Chromium")
	default:
		return false, signInPromptError("None of Intuit's remembered accounts match the Workforce email. Choose a different account in Chromium")
	}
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
	  const isCode = field.matches(` + strconv.Quote(codeField) + `);
	  if (isCode && !/^\d{6}$/.test(field.value.replace(/\s+/g, ''))) return 'code-not-filled';
	  const isCodeSubmit = button => /^(verify( code)?|confirm( code)?|continue|submit)$/i
	    .test((button.getAttribute('aria-label') || button.textContent || button.value || '').trim());
	  const formButtons = [...(field.form?.elements ?? [])].filter(element => element.type === 'submit' && isVisible(element));
	  const associated = isCode ? formButtons.filter(isCodeSubmit) : formButtons;
	  if (isCode && associated.length > 1) return 'ambiguous';
	  // The MFA widget can render its Verify button outside the field's form.
	  const area = field.closest('[role="dialog"], main') ?? document;
	  const codeButtons = isCode && !associated.length ? [...area.querySelectorAll('button')]
	    .filter(element => isVisible(element) && (!element.form || element.form === field.form) && isCodeSubmit(element)) : [];
	  if (codeButtons.length > 1) return 'ambiguous';
	  const button = associated[0] || codeButtons[0];
	  if (button) {
	    if (button.disabled || button.getAttribute('aria-disabled') === 'true') return 'disabled';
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
	case "ambiguous":
		return signInPromptError("Intuit displayed more than one verification submit button")
	case "code-not-filled":
		return signInPromptError("Intuit did not retain the full verification code in the input")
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
