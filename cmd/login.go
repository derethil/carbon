package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/costpoint"
	"github.com/derethil/carbon/internal/credentials"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var loginCmd = &cli.Command{
	Name:  "login",
	Usage: "Sign in to Workforce and Costpoint",
	Flags: []cli.Flag{
		&cli.BoolFlag{Name: "skip-workforce", Usage: "Skip Workforce sign-in"},
		&cli.BoolFlag{Name: "skip-costpoint", Usage: "Skip Costpoint sign-in"},
		&cli.BoolFlag{Name: "visible", Usage: "Show Chromium to complete an interactive verification challenge"},
		&cli.BoolFlag{Name: "replace-credentials", Usage: "Verify replacements for the selected services before saving them"},
	},
	Action: login,
}

func login(ctx context.Context, cmd *cli.Command) error {
	cfg := config.FromContext(ctx)
	skipWorkforce := cmd.Bool("skip-workforce")
	skipCostpoint := cmd.Bool("skip-costpoint")
	if skipWorkforce && skipCostpoint {
		return errors.New("choose at least one service to sign in to")
	}
	if skipWorkforce && strings.TrimSpace(cfg.Costpoint.URL) == "" {
		return errors.New("Costpoint isn't set up. Set costpoint.url in Carbon's config")
	}

	var workforceErr, costpointErr error
	if !skipWorkforce {
		workforceErr = loginWorkforce(ctx, cmd, cfg)
		if cliutil.IsUserAbort(workforceErr) {
			fmt.Fprintln(cmd.Writer, "Sign-in canceled.")
			return nil
		}
		if ctx.Err() != nil {
			return workforceErr
		}
	}
	if !skipCostpoint && strings.TrimSpace(cfg.Costpoint.URL) != "" {
		costpointErr = loginCostpoint(ctx, cmd, cfg)
		if cliutil.IsUserAbort(costpointErr) {
			fmt.Fprintln(cmd.Writer, "Sign-in canceled.")
			return workforceErr
		}
	}
	return errors.Join(workforceErr, costpointErr)
}

func loginWorkforce(ctx context.Context, cmd *cli.Command, cfg config.Config) error {
	browser := workforce.FromConfig(cfg)
	stop := cliutil.StartProgress(cmd.Writer, "Signing in to QuickBooks Workforce")
	defer stop()

	visible := cmd.Bool("visible")
	if visible {
		stop()
		fmt.Fprintln(cmd.Writer, "Finish Workforce sign-in in Chromium.")
	}

	askCredential := func(key string) (string, error) {
		stop()
		return promptForCredential(ctx, key)
	}
	replace := cmd.Bool("replace-credentials")
	options := workforceSignInPrompts(ctx, stop)
	options.Visible = visible
	err := runWorkforceLogin(ctx, browser, options, askCredential, replace)
	stop()
	if err != nil {
		return err
	}

	if replace {
		fmt.Fprintln(cmd.Writer, "Verified and updated the stored Workforce credentials.")
		return nil
	}
	fmt.Fprintln(cmd.Writer, "Reached the Workforce time page.")
	return nil
}

func loginCostpoint(ctx context.Context, cmd *cli.Command, cfg config.Config) error {
	browser, err := costpoint.FromConfig(cfg)
	if err != nil {
		return err
	}
	visible := cmd.Bool("visible")
	replace := cmd.Bool("replace-credentials")
	stop := cliutil.StartProgress(cmd.Writer, "Signing in to Deltek Costpoint")
	defer func() { stop() }()
	if visible && !replace {
		stop()
		fmt.Fprintln(cmd.Writer, "Finish Costpoint sign-in in Chromium.")
	}

	var login credentials.Costpoint
	readCredentials := func() (costpoint.Credentials, error) {
		var err error
		login, err = credentials.LoadCostpoint(replace, func(key string) (string, error) {
			stop()
			return promptForCostpointCredential(ctx, key)
		})
		if err == nil {
			stop()
			stop = cliutil.StartProgress(cmd.Writer, "Verifying Costpoint sign-in")
		}
		return costpoint.Credentials{Username: login.Username, Password: login.Password}, err
	}
	verified, err := browser.Authenticate(ctx, costpoint.SignInOptions{
		Visible:         visible,
		FreshProfile:    replace,
		ReadCredentials: readCredentials,
	})
	stop()
	if err != nil {
		return err
	}
	if verified {
		if err := login.Save(); err != nil {
			return err
		}
		if replace {
			fmt.Fprintln(cmd.Writer, "Verified and updated the stored Costpoint password.")
			return nil
		}
	}
	if replace {
		return errors.New("Costpoint did not request the new password")
	}
	fmt.Fprintln(cmd.Writer, "Signed in to Costpoint.")
	return nil
}

func promptForCostpointCredential(ctx context.Context, key string) (string, error) {
	if key == credentials.CostpointUsername {
		return cliutil.PromptForInput(ctx, "Costpoint username")
	}
	return cliutil.PromptForHiddenInput(ctx, "Costpoint password", func(value string) error {
		if value == "" {
			return errors.New("enter your Costpoint password")
		}
		return nil
	})
}

func runWorkforceLogin(ctx context.Context, browser workforce.Browser, options workforce.SignInOptions, askCredential func(string) (string, error), replace bool) error {
	options, saveCredentials := workforceCredentials(options, askCredential, replace)
	outcome, err := browser.Authenticate(ctx, options)
	if err != nil {
		return workforceSignInError(err, options.Visible)
	}
	return saveCredentials(outcome)
}

func workforceCredentials(options workforce.SignInOptions, askCredential func(string) (string, error), replace bool) (workforce.SignInOptions, func(workforce.SignInOutcome) error) {
	readCredentials := credentials.LoadWorkforce
	if replace {
		readCredentials = credentials.PromptWorkforce
	}

	var login credentials.Workforce
	var enteredEmail string
	options.FreshProfile = replace
	options.ReadAccountEmail = func() (string, error) {
		email, err := credentials.LoadWorkforceEmail()
		if err != nil || strings.TrimSpace(email) != "" {
			return email, err
		}
		enteredEmail, err = askCredential(credentials.WorkforceEmail)
		return enteredEmail, err
	}
	options.ReadCredentials = func() (workforce.Credentials, error) {
		pair, err := readCredentials(func(key string) (string, error) {
			if key == credentials.WorkforceEmail && enteredEmail != "" {
				return enteredEmail, nil
			}
			return askCredential(key)
		})
		if err != nil {
			return workforce.Credentials{}, err
		}
		login = pair
		return workforce.Credentials{Email: pair.Email, Password: pair.Password}, nil
	}

	return options, func(outcome workforce.SignInOutcome) error {
		if replace {
			if outcome != workforce.VerifiedCredentials {
				return errors.New("Intuit did not verify the replacement credentials")
			}
			return login.Replace()
		}
		if outcome == workforce.VerifiedCredentials {
			return login.Save()
		}
		return nil
	}
}

func workforceSignInError(err error, visible bool) error {
	if !visible && workforce.RequiresVisibleSignIn(err) {
		return fmt.Errorf("%w. Use carbon login --visible --skip-costpoint to finish the Intuit sign-in in Chromium", err)
	}
	return err
}

func signInForTimeEntries(ctx context.Context, cmd *cli.Command, browser workforce.Browser) (*workforce.TimeEntries, error) {
	stop := cliutil.StartProgress(cmd.Writer, "Opening Workforce time entries")
	defer stop()
	options := workforceSignInPrompts(ctx, stop)
	options.OnSignIn = func() {
		stop()
		fmt.Fprintln(cmd.ErrWriter, "Sign in to Workforce to continue.")
	}
	ask := func(key string) (string, error) { return promptForCredential(ctx, key) }
	options, saveCredentials := workforceCredentials(options, ask, false)
	page, outcome, err := browser.OpenAuthenticatedTimeEntries(ctx, options)
	if err != nil {
		return nil, workforceSignInError(err, false)
	}
	if err := saveCredentials(outcome); err != nil {
		page.Close()
		return nil, err
	}
	return page, nil
}

func workforceSignInPrompts(ctx context.Context, beforePrompt func()) workforce.SignInOptions {
	var promptedForCode bool
	return workforce.SignInOptions{
		ReadCode: func(delivery string) (string, error) {
			beforePrompt()
			title := "Intuit verification code"
			if promptedForCode {
				title = "Next " + title
			}
			switch delivery {
			case "text", "email":
				title += " from " + delivery
			case "call":
				title += " from the call"
			}
			promptedForCode = true
			return cliutil.PromptForHiddenInput(ctx, title, validateVerificationCode)
		},
		ChooseVerification: func(methods []string) (string, error) {
			beforePrompt()
			labels := map[string]string{"text": "Text a code", "call": "Call with a code", "email": "Email a code"}
			choices := make([]string, len(methods))
			for i, method := range methods {
				choices[i] = labels[method]
			}
			selected, err := cliutil.PromptForChoice(ctx, "How should Intuit send the verification code?", choices, 0)
			if err != nil {
				return "", err
			}
			return methods[selected], nil
		},
	}
}

func promptForCredential(ctx context.Context, key string) (string, error) {
	switch key {
	case credentials.WorkforceEmail:
		return cliutil.PromptForInput(ctx, "Intuit email")
	case credentials.WorkforcePassword:
		return cliutil.PromptForHiddenInput(ctx, "Intuit password", func(value string) error {
			if value == "" {
				return errors.New("enter your Intuit password")
			}
			return nil
		})
	default:
		return "", fmt.Errorf("unsupported Workforce credential %q", key)
	}
}

func validateVerificationCode(code string) error {
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return errors.New("enter the six-digit verification code")
	}
	return nil
}
