package cliutil

import (
	"context"
	"errors"
	"os"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/term"
)

func RunForm(ctx context.Context, form *huh.Form, options ...tea.ProgramOption) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !term.IsTerminal(os.Stdin.Fd()) {
		return errors.New("cannot request user input without an interactive terminal")
	}

	keys := huh.NewDefaultKeyMap()
	keys.Quit.SetKeys("ctrl+c", "esc")
	keys.Select.SetFilter.SetKeys("enter")
	keys.Select.SetFilter.SetHelp("enter", "apply filter")
	keys.Select.ClearFilter.SetKeys("ctrl+x")
	keys.Select.ClearFilter.SetHelp("ctrl+x", "clear filter")
	form.WithProgramOptions(options...).WithKeyMap(keys).WithInput(os.Stdin).WithOutput(os.Stdout)

	err := form.RunWithContext(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, huh.ErrUserAborted) {
		return errPromptCanceled
	}
	return err
}
