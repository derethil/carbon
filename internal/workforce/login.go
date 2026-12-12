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
	Visible            bool
	FreshProfile       bool
	ReadCredentials    func() (Credentials, error)
	ReadAccountEmail   func() (string, error)
	ReadCode           func(string) (string, error)
	ChooseVerification func([]string) (string, error)
	OnSignIn           func()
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

func RequiresVisibleSignIn(err error) bool {
	var promptError signInPromptError
	return errors.As(err, &promptError) || errors.Is(err, ErrSignInStalled)
}

type signInStep string

const (
	signInRememberedAccount signInStep = "remembered-account"
	signInEmail             signInStep = "email"
	signInPassword          signInStep = "password"
	signInVerification      signInStep = "verification"
	signInCode              signInStep = "code"
	signInCodeRejected      signInStep = "code-rejected"
	signInCodeLimited       signInStep = "code-limited"
	signInComplete          signInStep = "workforce"
)

func (b Browser) Authenticate(ctx context.Context, options SignInOptions) (SignInOutcome, error) {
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
	if options.Visible && !options.FreshProfile {
		if err := waitForVisibleLogin(tab); err != nil {
			return 0, err
		}
		return CompletedWithoutVerifyingCredentials, closeLoginBrowser(tab)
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
	if b.verificationMethod != "text" && b.verificationMethod != "call" && b.verificationMethod != "email" {
		return 0, errors.New("Workforce verification method must be text, call, or email")
	}
	if options.OnSignIn != nil {
		options.OnSignIn()
	}
	submitted := make(map[signInStep]bool)
	var login *Credentials
	var delivery string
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
			value, err := options.ReadCode(delivery)
			if err != nil {
				return 0, err
			}
			code = value
		}
		var err error
		var switchingAccount bool
		switch step {
		case signInRememberedAccount:
			switchingAccount, err = selectRememberedWorkforceAccount(tab, options.ReadAccountEmail)
		case signInVerification:
			method := b.verificationMethod
			if submitted[signInCode] {
				// Confirm any new delivery choice before requesting another code.
				method = ""
			}
			delivery, err = requestVerification(tab, method, options.ChooseVerification)
		default:
			err = completeSignInStep(tab, step, login, code)
		}
		if err != nil {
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
		if err == nil && switchingAccount && next != signInEmail {
			return 0, &SignInError{step: step, err: signInPromptError("Intuit did not open the email form for the configured Workforce account")}
		}
		if next == signInCodeRejected || next == signInCodeLimited {
			return 0, &SignInError{step: step, err: verificationFailure(string(next))}
		}
		repeatedCredentials := submitted[next] && (next == signInRememberedAccount || next == signInEmail || next == signInPassword)
		if err != nil || repeatedCredentials {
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

func completeSignInStep(tab context.Context, step signInStep, login *Credentials, code string) error {
	switch step {
	case signInEmail:
		return submitSignInFieldValue(tab, emailField, login.Email)
	case signInPassword:
		return submitSignInFieldValue(tab, passwordField, login.Password)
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
		ctx, cancel := context.WithTimeout(tab, 5*time.Second)
		location, err := chromedp.Run(ctx, chromedp.Location())
		cancel()
		if err != nil || isIntuitSignIn(location) {
			return failure
		}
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
	if current == signInCode {
		return waitForSignInScreen(ctx, signInStageAfterCode, signInCode)
	}
	return waitForSignInStep(ctx, current)
}

func waitForVisibleLogin(tab context.Context) error {
	ctx, cancel := context.WithTimeout(tab, 5*time.Minute)
	defer cancel()
	_, err := waitForSignInStep(ctx, signInRememberedAccount, signInEmail, signInPassword, signInVerification, signInCode)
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
