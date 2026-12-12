package workforce

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/chromedp/chromedp"
)

const verificationMethodForButton = `button => {
	const label = button.textContent.trim().replace(/\s+/g, ' ');
	if (/^(text (?:me )?a code|send (?:me )?a code by text)\b/i.test(label)) return 'text';
	if (/^(call with a code|call me with a code)\b/i.test(label)) return 'call';
	if (/^(e-?mail (?:me )?a code|send (?:me )?a code by e-?mail)\b/i.test(label)) return 'email';
	return '';
}`

const verificationCodeProblem = `text => {
	const lines = text.split('\n').map(line => line.trim());
	const invalidCode = /^(?:incorrect|invalid|expired) (?:verification )?code\b/;
	const rejectedCode = /^(?:the |your )?(?:verification )?code (?:you entered )?(?:is |was |has )?(?:incorrect|invalid|wrong|expired)\b/;
	if (lines.some(line => invalidCode.test(line) || rejectedCode.test(line))) return 'code-rejected';
	if (/too many attempts|try again later/.test(text)) return 'code-limited';
	return '';
}`

func requestVerification(tab context.Context, preferred string, choose func([]string) (string, error)) (string, error) {
	const available = `(() => {
	  if (location.origin !== '` + intuitSignInOrigin + `') return [];
	  const isVisible = ` + visibleElement + `;
	  const methodFor = ` + verificationMethodForButton + `;
	  const methods = [...document.querySelectorAll('button')]
	    .filter(button => isVisible(button) && !button.disabled && button.getAttribute('aria-disabled') !== 'true')
	    .map(methodFor).filter(Boolean);
	  return methods.filter(method => methods.filter(other => other === method).length === 1);
	})()`
	ctx, cancel := context.WithTimeout(tab, 5*time.Second)
	methods, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](available))
	cancel()
	if err != nil {
		return "", fmt.Errorf("read Intuit verification methods: %w", err)
	}
	method := preferred
	if !slices.Contains(methods, method) {
		if len(methods) == 0 || choose == nil {
			return "", signInPromptError("Intuit did not offer an unambiguous verification code method")
		}
		method, err = choose(methods)
		if err != nil {
			return "", err
		}
		if !slices.Contains(methods, method) {
			return "", signInPromptError("the selected Intuit verification method is unavailable")
		}
	}
	click := `(() => {
	  if (location.origin !== '` + intuitSignInOrigin + `') return false;
	  const isVisible = ` + visibleElement + `;
	  const methodFor = ` + verificationMethodForButton + `;
	  const buttons = [...document.querySelectorAll('button')]
	    .filter(button => isVisible(button) && !button.disabled && button.getAttribute('aria-disabled') !== 'true' &&
	      methodFor(button) === ` + strconv.Quote(method) + `);
	  if (buttons.length !== 1) return false;
	  buttons[0].click();
	  return true;
	})()`
	ctx, cancel = context.WithTimeout(tab, 5*time.Second)
	defer cancel()
	selected, err := chromedp.Run(ctx, chromedp.Evaluate[bool](click))
	if err != nil {
		return "", fmt.Errorf("request Intuit verification by %s: %w", method, err)
	}
	if !selected {
		return "", signInPromptError(fmt.Sprintf("Intuit did not offer verification by %s", method))
	}
	return method, nil
}

func verificationResult(tab context.Context) error {
	ctx, cancel := context.WithTimeout(tab, 5*time.Second)
	defer cancel()
	state, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(() => {
	  if (location.origin !== '`+intuitSignInOrigin+`') return 'other-page';
	  const text = document.body.innerText.toLowerCase();
	  const problem = (`+verificationCodeProblem+`)(text);
	  if (problem) return problem;
	  if ([...document.querySelectorAll(`+strconv.Quote(codeField)+`)].some(`+visibleElement+`)) return 'still-waiting';
	  if (/trust this (device|browser)|remember this (device|browser)/.test(text)) return 'trust-device';
	  if (/create a passkey|set up a passkey|add a passkey/.test(text)) return 'passkey-setup';
	  if (/confirm your identity|verify your identity/.test(text)) return 'identity-check';
	  return 'other-challenge';
	})()`))
	if err != nil {
		return fmt.Errorf("read the verification result: %w", err)
	}
	return verificationFailure(state)
}

func verificationFailure(state string) error {
	switch state {
	case string(signInCodeRejected):
		return errors.New("Intuit rejected the verification code as incorrect or expired")
	case string(signInCodeLimited):
		return errors.New("Intuit is limiting verification attempts. Wait before requesting another code")
	case "still-waiting":
		return signInPromptError("Intuit did not advance after the code was submitted")
	case "other-page":
		return errors.New("Intuit left the verification page, but Carbon could not confirm the Workforce session")
	case "trust-device":
		return signInPromptError("Intuit asked whether to trust this device after verification")
	case "passkey-setup":
		return signInPromptError("Intuit opened a passkey setup prompt after verification")
	case "identity-check":
		return signInPromptError("Intuit requested another identity check without a recognized verification code option")
	default:
		return signInPromptError("Intuit opened another verification challenge after the code step")
	}
}
