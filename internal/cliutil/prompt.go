package cliutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/manifoldco/promptui"
	"github.com/muesli/cancelreader"
)

func PromptForInput(ctx context.Context, question string) (string, error) {
	value, err := promptForInput(ctx, question, 0, func(value string) error {
		if strings.TrimSpace(value) == "" {
			return errors.New("enter a value")
		}
		return nil
	})
	return strings.TrimSpace(value), err
}

func PromptForHiddenInput(ctx context.Context, question string, validate promptui.ValidateFunc) (string, error) {
	return promptForInput(ctx, question, '*', validate)
}

func promptForInput(ctx context.Context, question string, mask rune, validate promptui.ValidateFunc) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !term.IsTerminal(os.Stdin.Fd()) {
		return "", errors.New("cannot request user input without an interactive terminal")
	}
	input, err := cancelreader.NewReader(os.Stdin)
	if err != nil {
		return "", fmt.Errorf("open terminal input: %w", err)
	}
	defer input.Close()

	canceled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		input.Cancel()
		close(canceled)
	})
	defer func() {
		if !stop() {
			<-canceled
		}
	}()

	prompt := promptui.Prompt{
		Label:       question,
		Mask:        mask,
		HideEntered: true,
		Validate:    validate,
		Stdin:       input,
	}
	value, err := prompt.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return value, err
}

func IsUserAbort(err error) bool {
	return errors.Is(err, promptui.ErrInterrupt) || errors.Is(err, promptui.ErrAbort)
}
