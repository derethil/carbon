package costpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/chromedp"
	"github.com/derethil/carbon/internal/chromium"
	"github.com/derethil/carbon/internal/config"
)

type Browser struct {
	url        string
	origin     string
	executable string
	profile    string
}

func FromConfig(cfg config.Config) (Browser, error) {
	destination, err := loginURL(cfg.Costpoint.URL)
	if err != nil {
		return Browser{}, err
	}
	return Browser{
		url:        destination.String(),
		origin:     destination.Scheme + "://" + strings.TrimSuffix(strings.ToLower(destination.Host), ":443"),
		executable: cfg.Workforce.Browser,
		profile:    cfg.Costpoint.BrowserProfile,
	}, nil
}

type Credentials struct {
	Username string
	Password string
}

type SignInOptions struct {
	Visible         bool
	FreshProfile    bool
	ReadCredentials func() (Credentials, error)
}

type loginStep string

const (
	loginSetup    loginStep = "setup"
	loginForm     loginStep = "login"
	authenticated loginStep = "authenticated"
	loginRejected loginStep = "rejected"
	loginPrompt   loginStep = "prompt"
)

const loginFormScript = `
	const visible = element => element && element.getClientRects().length && getComputedStyle(element).visibility === 'visible';
	const form = document.forms.namedItem('mainform');
	const username = form?.querySelector('input#USER');
	const password = form?.querySelector('input#CLIENT_PASSWORD[type="password"]');
	const submit = form?.querySelector('#loginBtn');
	const initialized = typeof onloadDone !== 'boolean' || onloadDone;
	const hasForm = initialized && [username, password, submit].every(element => visible(element) && !element.disabled);
	const system = form?.querySelector('input#DATABASE');
	const passwordOption = form?.querySelector('input#btnPromptPwd[loginmethod="PSWD"]');
	const canChoosePassword = initialized && system?.value.trim() && visible(passwordOption) && !passwordOption.disabled;
`

func (b Browser) Authenticate(ctx context.Context, options SignInOptions) (bool, error) {
	if options.FreshProfile {
		profile, err := os.MkdirTemp("", "carbon-verify-costpoint-")
		if err != nil {
			return false, fmt.Errorf("create a fresh Costpoint Chromium profile: %w", err)
		}
		defer os.RemoveAll(profile)
		b.profile = profile
	}
	tab, closeTab, err := chromium.Open(ctx, b.executable, b.profile, options.Visible)
	if err != nil {
		return false, err
	}
	defer closeTab()

	verified, err := b.signIn(tab, options)
	if err != nil {
		return false, err
	}
	return verified, finishLogin(tab)
}

func (b Browser) signIn(tab context.Context, options SignInOptions) (bool, error) {
	navigate, cancel := context.WithTimeout(tab, 30*time.Second)
	err := chromedp.Do(navigate, chromedp.Navigate(b.url))
	cancel()
	if err != nil {
		return false, fmt.Errorf("open Costpoint sign-in: %w", err)
	}

	if options.Visible && !options.FreshProfile {
		if _, err := waitForLoginStep(tab, b.origin, 5*time.Minute, loginSetup, loginForm, loginRejected, loginPrompt); err != nil {
			return false, fmt.Errorf("complete sign-in in Chromium: %w", err)
		}
		return false, nil
	}

	step, err := waitForLoginStep(tab, b.origin, 30*time.Second)
	if err == nil && step == loginSetup {
		if err := choosePasswordLogin(tab, b.origin); err != nil {
			return false, err
		}
		step, err = waitForLoginStep(tab, b.origin, 30*time.Second, loginSetup)
	}
	if err != nil {
		return false, fmt.Errorf("open the Costpoint sign-in form: %w. Try --visible to inspect the page", err)
	}
	switch step {
	case authenticated:
		return false, nil
	case loginRejected:
		return false, errors.New("Costpoint reported a sign-in error. Use --visible to inspect it")
	case loginPrompt:
		return false, errors.New("Costpoint needs an interactive sign-in step. Use --visible")
	}

	login, err := options.ReadCredentials()
	if err != nil {
		return false, err
	}
	if err := submitLogin(tab, b.origin, login); err != nil {
		return false, err
	}

	step, err = waitForLoginStep(tab, b.origin, 30*time.Second, loginForm, loginSetup)
	if err != nil {
		return false, fmt.Errorf("Costpoint did not confirm the authenticated session: %w. Use --visible to inspect the page", err)
	}
	switch step {
	case loginRejected:
		return false, errors.New("Costpoint rejected sign-in. Use --replace-credentials to update a saved password or --visible to inspect the message")
	case loginPrompt:
		return false, errors.New("Costpoint needs an interactive sign-in step. Use --visible")
	}
	return true, nil
}

func loginURL(configured string) (*url.URL, error) {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		return nil, errors.New("Costpoint isn't set up. Set costpoint.url in Carbon's config")
	}
	destination, err := url.Parse(configured)
	if err != nil || destination.Scheme != "https" || destination.Hostname() == "" || destination.User != nil {
		return nil, errors.New("costpoint.url must be an HTTPS URL without embedded credentials")
	}
	return destination, nil
}

func choosePasswordLogin(tab context.Context, origin string) error {
	ctx, cancel := context.WithTimeout(tab, 10*time.Second)
	defer cancel()
	choose := costpointPageScript(origin, "false", loginFormScript+`
		if (!canChoosePassword) return false;
		passwordOption.click();
		return true;
	`)
	chosen, err := chromedp.Run(ctx, chromedp.Evaluate[bool](choose))
	if err != nil {
		return fmt.Errorf("choose password sign-in in Costpoint: %w", err)
	}
	if !chosen {
		return errors.New("Costpoint's password sign-in option is no longer available. Use --visible to inspect the page")
	}
	return nil
}

func submitLogin(tab context.Context, origin string, login Credentials) error {
	ctx, cancel := context.WithTimeout(tab, 10*time.Second)
	defer cancel()

	username, _ := json.Marshal(login.Username)
	password, _ := json.Marshal(login.Password)
	submit := costpointPageScript(origin, "false", loginFormScript+`
		if (!hasForm || username.readOnly || password.readOnly) return false;
		username.value = `+string(username)+`;
		password.value = `+string(password)+`;
		submit.click();
		return true;
	`)
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](submit))
	if err != nil {
		return fmt.Errorf("submit the Costpoint sign-in form: %w", err)
	}
	if !ok {
		return errors.New("the Costpoint sign-in form changed before submission")
	}
	return nil
}

func waitForLoginStep(tab context.Context, origin string, timeout time.Duration, skip ...loginStep) (loginStep, error) {
	ctx, cancel := context.WithTimeout(tab, timeout)
	defer cancel()

	script := costpointPageScript(origin, `""`, loginFormScript+`
		const shell = window.MP;
		const client = window.MasterClient;
		const signedIn = location.pathname.toLowerCase().endsWith('/masterpage.htm') &&
			shell && !shell.offLine && !shell.timedOut && !shell.duplicateSession && !shell.logoutSent &&
			client?.JSessionId && typeof window.userid === 'string' && window.userid.trim() &&
			window.FormatMgr?.userCompanies;
		if (signedIn) return 'authenticated';

		const error = document.getElementById('errorMessageDiv');
		if (visible(error) && error.innerText.trim()) return 'rejected';
		if (['mfaDiv', 'expiredPwDiv', 'warningMessageDiv'].some(id => visible(document.getElementById(id)))) return 'prompt';
		if (hasForm) return 'login';
		if (canChoosePassword) return 'setup';
		return '';
	`)

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		step, err := chromedp.Run(ctx, chromedp.Evaluate[loginStep](script))
		if err == nil && step != "" && !slices.Contains(skip, step) {
			return step, nil
		}
		if err != nil && !navigationInProgress(err) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
		}
	}
}

func costpointPageScript(origin, outsideOrigin, script string) string {
	return `(() => {
		if (location.origin !== ` + strconv.Quote(origin) + `) return ` + outsideOrigin + `;
	` + script + `})()`
}

func navigationInProgress(err error) bool {
	var protocol *cdproto.Error
	return errors.As(err, &protocol) && (protocol.Message == "Execution context was destroyed." ||
		protocol.Message == "Cannot find context with specified id")
}

func finishLogin(tab context.Context) error {
	ctx, cancel := context.WithTimeout(tab, 5*time.Second)
	defer cancel()
	if err := chromedp.Cancel(ctx); err != nil {
		return fmt.Errorf("close Chromium after Costpoint sign-in: %w", err)
	}
	return nil
}
