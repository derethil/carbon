package workforce

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/chromedp/chromedp"
)

type SignInOptions struct {
	Visible         bool
	FreshProfile    bool
	ReadCredentials func() (Credentials, error)
	ReadCode        func() (string, error)
}

type Credentials struct {
	Email    string
	Password string
}

type SignInOutcome int

const (
	ReusedSession SignInOutcome = iota + 1
	VerifiedCredentials
	CompletedWithoutVerifyingCredentials
)

var ErrSignInStalled = errors.New("did not advance")

type SignInError struct {
	step signInStep
	err  error
}

func (e *SignInError) Error() string {
	return fmt.Sprintf("Intuit %s step: %v", e.step, e.err)
}

func (e *SignInError) Unwrap() error {
	return e.err
}

type signInPromptError string

func (e signInPromptError) Error() string {
	return string(e)
}

type signInStep string

const (
	signInEmail        signInStep = "email"
	signInPassword     signInStep = "password"
	signInVerification signInStep = "verification"
	signInCode         signInStep = "code"
	signInComplete     signInStep = "workforce"
)

func (b Browser) Authenticate(ctx context.Context, options SignInOptions) (SignInOutcome, error) {
	if b.verificationMethod != "text" && b.verificationMethod != "call" {
		return 0, errors.New("Workforce verification method must be text or call")
	}

	if options.FreshProfile {
		profile, err := os.MkdirTemp("", "carbon-verify-credentials-")
		if err != nil {
			return 0, fmt.Errorf("create a fresh Chromium profile: %w", err)
		}
		defer os.RemoveAll(profile)
		b.profile = profile
	}

	tab, closeTab, err := b.open(ctx, options.Visible)
	if err != nil {
		return 0, err
	}
	defer closeTab()

	step, err := openTimePage(tab, 30*time.Second)
	if err != nil {
		return 0, fmt.Errorf("open Workforce sign-in: %w", err)
	}
	if step == signInComplete {
		return ReusedSession, closeLoginBrowser(tab)
	}
	if options.FreshProfile && step != signInEmail {
		return 0, fmt.Errorf("expected Intuit to request the email, but got the %s step", step)
	}

	outcome, err := b.signIn(tab, step, options)
	if err != nil {
		return 0, err
	}
	return outcome, closeLoginBrowser(tab)
}

func (b Browser) signIn(tab context.Context, step signInStep, options SignInOptions) (SignInOutcome, error) {
	submitted := make(map[signInStep]bool)
	var login *Credentials
	for step != signInComplete {
		if login == nil && (step == signInEmail || step == signInPassword) {
			pair, err := options.ReadCredentials()
			if err != nil {
				return 0, err
			}
			login = &pair
		}

		var code string
		if step == signInCode {
			value, err := options.ReadCode()
			if err != nil {
				return 0, err
			}
			code = value
		}
		if err := b.completeSignInStep(tab, step, login, code); err != nil {
			var promptError signInPromptError
			if options.Visible && tab.Err() == nil &&
				(errors.As(err, &promptError) || errors.Is(err, context.DeadlineExceeded)) {
				return CompletedWithoutVerifyingCredentials, waitForVisibleLogin(tab)
			}
			return 0, &SignInError{step: step, err: err}
		}
		submitted[step] = true

		next, err := nextSignInStep(tab, step)
		if err != nil && (!errors.Is(err, context.DeadlineExceeded) || tab.Err() != nil) {
			return 0, &SignInError{step: step, err: err}
		}
		if err != nil || submitted[next] {
			if options.Visible {
				return CompletedWithoutVerifyingCredentials, waitForVisibleLogin(tab)
			}
			if err := stalledSignIn(tab, step); err != nil {
				return 0, &SignInError{step: step, err: err}
			}
			break
		}
		step = next
	}

	if submitted[signInEmail] && submitted[signInPassword] {
		return VerifiedCredentials, nil
	}
	return CompletedWithoutVerifyingCredentials, nil
}

func (b Browser) completeSignInStep(tab context.Context, step signInStep, login *Credentials, code string) error {
	switch step {
	case signInEmail:
		return submitSignInFieldValue(tab, emailField, login.Email)
	case signInPassword:
		return submitSignInFieldValue(tab, passwordField, login.Password)
	case signInVerification:
		return requestVerification(tab, b.verificationMethod)
	case signInCode:
		return submitSignInFieldValue(tab, codeField, code)
	default:
		return fmt.Errorf("unrecognized Intuit sign-in step %q", step)
	}
}

func stalledSignIn(tab context.Context, step signInStep) error {
	failure := ErrSignInStalled
	if step == signInCode {
		failure = verificationResult(tab)
	}

	// A redirect can complete authentication without landing on the time page.
	if step == signInPassword || step == signInCode {
		current, err := openTimePage(tab, 8*time.Second)
		if err == nil && current == signInComplete {
			return nil
		}
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w (reopen Workforce: %w)", failure, err)
		}
	}
	return failure
}

func openTimePage(tab context.Context, timeout time.Duration) (signInStep, error) {
	ctx, cancel := context.WithTimeout(tab, timeout)
	defer cancel()
	if err := chromedp.Do(ctx, chromedp.Navigate(TimeURL)); err != nil {
		return "", err
	}
	return waitForSignInStep(ctx)
}

func nextSignInStep(tab context.Context, current signInStep) (signInStep, error) {
	ctx, cancel := context.WithTimeout(tab, 20*time.Second)
	defer cancel()
	return waitForSignInStep(ctx, current)
}

func waitForVisibleLogin(tab context.Context) error {
	ctx, cancel := context.WithTimeout(tab, 5*time.Minute)
	defer cancel()
	_, err := waitForSignInStep(ctx, signInEmail, signInPassword, signInVerification, signInCode)
	if err != nil {
		return fmt.Errorf("complete verification in Chromium to reach the Workforce time page: %w", err)
	}
	return nil
}

func closeLoginBrowser(tab context.Context) error {
	ctx, cancel := context.WithTimeout(tab, 5*time.Second)
	defer cancel()
	if err := chromedp.Cancel(ctx); err != nil {
		return fmt.Errorf("close Chromium after Workforce sign-in: %w", err)
	}
	return nil
}
