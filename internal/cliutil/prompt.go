package cliutil

import (
	"context"
	"errors"
	"os"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

var errPromptCanceled = errors.New("prompt canceled")

type Validator func(string) error

func PromptForInput(ctx context.Context, question string) (string, error) {
	return PromptForValue(ctx, question, "", nil)
}

func PromptForValue(ctx context.Context, question, preset string, validate Validator) (string, error) {
	value, err := promptForInput(ctx, question, preset, false, func(value string) error {
		value = strings.TrimSpace(value)
		if value == "" {
			return errors.New("enter a value")
		}
		if validate != nil {
			return validate(value)
		}
		return nil
	})
	return strings.TrimSpace(value), err
}

func PromptForHiddenInput(ctx context.Context, question string, validate Validator) (string, error) {
	return promptForInput(ctx, question, "", true, validate)
}

func PromptForConfirmation(ctx context.Context, question string) (bool, error) {
	answer, err := promptForInput(ctx, question+" [y/N]", "", false, func(value string) error {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "", "y", "yes", "n", "no":
			return nil
		default:
			return errors.New("enter yes or no")
		}
	})
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes", err
}

func promptForInput(ctx context.Context, question, preset string, hidden bool, validate Validator) (string, error) {
	input := textinput.New()
	input.Prompt = ""
	input.SetValue(preset)
	input.CursorEnd()
	if hidden {
		input.EchoMode = textinput.EchoPassword
	}

	prompt := &textPrompt{question: question, input: input, validate: validate}
	if err := runPrompt(ctx, prompt); err != nil {
		return "", err
	}
	if !prompt.accepted {
		return "", errPromptCanceled
	}
	return prompt.input.Value(), nil
}

type textPrompt struct {
	question string
	input    textinput.Model
	validate Validator
	problem  error
	accepted bool
}

func (m *textPrompt) Init() tea.Cmd {
	return m.input.Focus()
}

func (m *textPrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.input.SetWidth(max(12, min(70, msg.Width-len(m.question)-2)))
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "ctrl+d", "esc":
			return m, tea.Quit
		case "enter":
			if m.validate != nil {
				m.problem = m.validate(m.input.Value())
				if m.problem != nil {
					return m, nil
				}
			}
			m.accepted = true
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *textPrompt) View() tea.View {
	label := m.question + ": "
	if m.accepted {
		return tea.NewView(label + "\n")
	}
	view := label + m.input.View()
	if m.problem != nil {
		view += "\n" + m.problem.Error()
	}
	return tea.NewView(view)
}

func runPrompt(ctx context.Context, model tea.Model) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !term.IsTerminal(os.Stdin.Fd()) {
		return errors.New("cannot request user input without an interactive terminal")
	}
	_, err := tea.NewProgram(model, tea.WithContext(ctx), tea.WithInput(os.Stdin), tea.WithOutput(os.Stdout)).Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func IsUserAbort(err error) bool {
	return errors.Is(err, errPromptCanceled)
}
