package workforce

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/chromedp"
)

func TestWaitForSignInStepPreservesBrowserError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	_, err := waitForSignInStep(ctx)
	if !errors.Is(err, chromedp.ErrInvalidContext) {
		t.Fatalf("expected invalid Chromium context error, got %v", err)
	}
}

func TestSignInPollingRetriesOnlyNavigationErrors(t *testing.T) {
	for _, message := range []string{"Execution context was destroyed.", "Cannot find context with specified id"} {
		if !isNavigationError(&cdproto.Error{Code: -32000, Message: message}) {
			t.Errorf("expected to retry %q", message)
		}
	}
	if isNavigationError(&cdproto.Error{Code: -32000, Message: "Target closed"}) {
		t.Error("a closed target must stop sign-in polling")
	}
}
