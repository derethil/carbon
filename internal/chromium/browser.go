package chromium

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/chromedp/chromedp"
)

func Open(ctx context.Context, executable, profile string, visible bool) (context.Context, func(), error) {
	profile, err := prepareProfile(executable, profile)
	if err != nil {
		return nil, nil, err
	}
	options := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(executable),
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

func prepareProfile(executable, profile string) (string, error) {
	if executable == "" || profile == "" {
		return "", fmt.Errorf("browser and profile must both be set")
	}
	profile, err := filepath.Abs(profile)
	if err != nil {
		return "", fmt.Errorf("resolve Chromium profile: %w", err)
	}
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return "", fmt.Errorf("create Chromium profile: %w", err)
	}
	return profile, nil
}
