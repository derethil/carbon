package workforce

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/chromedp/chromedp"
)

const (
	textVerificationLabel = "text a code"
	callVerificationLabel = "call with a code"
	verificationButton    = `(element, label) =>
    element.textContent.trim().toLowerCase().startsWith(label)`
)

func requestVerification(ctx context.Context, method string) error {
	label := textVerificationLabel
	if method == "call" {
		label = callVerificationLabel
	}
	click := `(() => {
	  if (location.origin !== '` + intuitSignInOrigin + `') return false;
	  const isVisible = ` + visibleElement + `;
	  const matchesVerification = ` + verificationButton + `;
	  const button = [...document.querySelectorAll('button')]
	    .find(element => isVisible(element) && !element.disabled && matchesVerification(element, ` + strconv.Quote(label) + `));
	  if (!button) return false;
	  button.click();
	  return true;
	})()`
	selected, err := chromedp.Run(ctx, chromedp.Evaluate[bool](click))
	if err != nil {
		return fmt.Errorf("request Intuit verification by %s: %w", method, err)
	}
	if !selected {
		return signInPromptError(fmt.Sprintf("Intuit did not offer verification by %s", method))
	}
	return nil
}

func verificationResult(tab context.Context) error {
	ctx, cancel := context.WithTimeout(tab, 5*time.Second)
	defer cancel()
	state, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(() => {
	  if (location.origin !== '`+intuitSignInOrigin+`') return 'other-page';
	  const text = document.body.innerText.toLowerCase();
	  if (/code (is |you entered (is |was ))?(incorrect|invalid|wrong)|incorrect code|invalid code|code.{0,30}expired/.test(text)) return 'rejected';
	  if (/too many attempts|try again later/.test(text)) return 'limited';
	  if (document.querySelector('input#ius-mfa-confirm-code')) return 'still-waiting';
	  if (/trust this (device|browser)|remember this (device|browser)/.test(text)) return 'trust-device';
	  if (/create a passkey|set up a passkey|add a passkey/.test(text)) return 'passkey-setup';
	  if (/confirm your identity|verify your identity/.test(text)) return 'identity-check';
	  return 'other-challenge';
	})()`))
	if err != nil {
		return fmt.Errorf("read the verification result: %w", err)
	}
	switch state {
	case "rejected":
		return errors.New("Intuit rejected the verification code as incorrect or expired")
	case "limited":
		return errors.New("Intuit is limiting verification attempts. Wait before requesting another code")
	case "still-waiting":
		return errors.New("Intuit stayed on the verification form after Carbon entered the code")
	case "other-page":
		return errors.New("Intuit left the verification page, but Carbon could not confirm the Workforce session")
	case "trust-device":
		return errors.New("Intuit asked whether to trust this device after verification")
	case "passkey-setup":
		return errors.New("Intuit opened a passkey setup prompt after verification")
	case "identity-check":
		return errors.New("Intuit requested another identity check after verification")
	default:
		return errors.New("Intuit opened another verification challenge after the code step")
	}
}
