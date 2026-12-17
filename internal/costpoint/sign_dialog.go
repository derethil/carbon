package costpoint

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

const signatureCertification = "By signing this timesheet you are certifying that hours were incurred on the charge and day specified in accordance with company policies and procedures"

func (r *TimesheetReview) requestSignature(sheet Timesheet, confirmDialog func(string) (bool, error)) (signatureResponse, error) {
	ctx, cancel := context.WithCancel(r.tab)
	defer cancel()

	dialogs := make(chan *page.EventJavascriptDialogOpening, 1)
	if err := chromedp.Listen(ctx, func(event any) {
		if dialog, ok := event.(*page.EventJavascriptDialogOpening); ok {
			select {
			case dialogs <- dialog:
			default:
			}
		}
	}); err != nil {
		return signatureResponse{}, fmt.Errorf("watch for a Costpoint signing dialog: %w", err)
	}

	// A browser confirmation pauses the Sign click until it is answered.
	type signResult struct {
		response signatureResponse
		err      error
	}
	results := make(chan signResult, 1)
	go func() {
		response, err := r.clickSign(ctx, sheet)
		results <- signResult{response: response, err: err}
	}()

	const wait = 20 * time.Second
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		select {
		case dialog := <-dialogs:
			deadline.Stop()
			confirmed, err := r.answerSigningDialog(ctx, dialog, confirmDialog)
			if err != nil || !confirmed {
				return signatureResponse{}, err
			}
			deadline.Reset(wait)
		case result := <-results:
			return result.response, result.err
		case <-deadline.C:
			return signatureResponse{}, errors.New("Costpoint did not respond to Sign. Check the sheet before retrying")
		case <-ctx.Done():
			return signatureResponse{}, ctx.Err()
		}
	}
}

func (r *TimesheetReview) answerSigningDialog(ctx context.Context, dialog *page.EventJavascriptDialogOpening, confirmDialog func(string) (bool, error)) (bool, error) {
	message := strings.Join(strings.Fields(dialog.Message), " ")
	var confirmed bool
	var confirmErr error
	switch {
	case !strings.HasPrefix(dialog.URL, r.browser.origin+"/"):
		confirmErr = errors.New("the browser opened a signing dialog from another site")
	case dialog.Type != page.DialogTypeConfirm || strings.TrimSuffix(message, ".") != signatureCertification:
		confirmErr = fmt.Errorf("unexpected Costpoint browser dialog: %s", message)
	default:
		confirmed, confirmErr = confirmDialog(dialog.Message)
	}

	answer, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := chromedp.Call(answer, page.HandleJavaScriptDialog, page.HandleJavaScriptDialogParams{
		Accept: confirmed && confirmErr == nil,
	})
	if err != nil {
		return false, errors.Join(confirmErr, fmt.Errorf("answer the Costpoint browser dialog: %w", err))
	}
	return confirmed, confirmErr
}
