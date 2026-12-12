package workforce

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/chromedp/chromedp"
	"github.com/derethil/carbon/internal/config"
)

const TimeURL = "https://workforce.intuit.com/app/payroll-employee-portal-ui/portal/time"

type Browser struct {
	executable         string
	profile            string
	verificationMethod string
}

func FromConfig(cfg config.Config) Browser {
	return Browser{
		executable:         cfg.Workforce.Browser,
		profile:            cfg.Workforce.Profile,
		verificationMethod: cfg.Workforce.VerificationMethod,
	}
}

func (b Browser) open(ctx context.Context, visible bool) (context.Context, func(), error) {
	profile, err := b.prepareProfile()
	if err != nil {
		return nil, nil, err
	}
	options := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(b.executable),
		chromedp.UserDataDir(profile),
		chromedp.NoFirstRun,
		chromedp.Flag("disable-extensions", true),
	}
	if !visible {
		options = append(options, chromedp.Headless)
	}
	allocator, cancelAllocator := chromedp.NewExecAllocator(ctx, options...)
	tab, cancelTab := chromedp.NewContext(allocator)
	closeTab := func() {
		cancelTab()
		cancelAllocator()
	}
	// Chromium inherits the context of the first CDP call. Give it the
	// session context so navigation deadlines cannot kill it during a prompt.
	if err := chromedp.Do(tab); err != nil {
		closeTab()
		return nil, nil, fmt.Errorf("start Chromium: %w", err)
	}
	return tab, closeTab, nil
}

func (b Browser) prepareProfile() (string, error) {
	if b.executable == "" || b.profile == "" {
		return "", fmt.Errorf("browser and profile must both be set")
	}
	profile, err := filepath.Abs(b.profile)
	if err != nil {
		return "", fmt.Errorf("resolve Chromium profile: %w", err)
	}
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return "", fmt.Errorf("create Chromium profile: %w", err)
	}
	return profile, nil
}
