package cliutil

import (
	"context"
	"fmt"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

const (
	choiceRows    = 8
	listExtraRows = 3 // Bubbles reserves a filter row and two pagination rows.
)

func PromptForChoice(ctx context.Context, question string, choices []string, defaultIndex int) (int, error) {
	if len(choices) == 0 {
		return 0, fmt.Errorf("no choices available for %s", question)
	}

	items := make([]list.Item, 0, len(choices)+1)
	if defaultIndex < 0 {
		items = append(items, choiceItem{label: "Choose an option", index: -1})
	}
	for i, label := range choices {
		items = append(items, choiceItem{label: label, index: i})
	}
	delegate := list.NewDefaultDelegate()
	delegate.ShowDescription = false
	delegate.SetSpacing(0)
	model := list.New(items, delegate, 76, min(choiceRows, len(items))+listExtraRows)
	model.SetShowTitle(false)
	model.SetShowStatusBar(false)
	model.SetShowHelp(false)
	model.DisableQuitKeybindings()
	model.Select(max(defaultIndex, 0))

	prompt := &choicePrompt{question: question, list: model}
	if err := runPrompt(ctx, prompt); err != nil {
		return 0, err
	}
	if !prompt.accepted {
		return 0, errPromptCanceled
	}
	return prompt.selected.index, nil
}

type choiceItem struct {
	label string
	index int
}

func (i choiceItem) Title() string       { return i.label }
func (i choiceItem) Description() string { return "" }
func (i choiceItem) FilterValue() string {
	if i.index < 0 {
		return ""
	}
	return i.label
}

type choicePrompt struct {
	question string
	list     list.Model
	selected choiceItem
	accepted bool
}

func (m *choicePrompt) Init() tea.Cmd { return nil }

func (m *choicePrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		rows := max(1, min(choiceRows, len(m.list.Items()), msg.Height-3-listExtraRows))
		m.list.SetSize(max(12, min(76, msg.Width)), rows+listExtraRows)
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" || (msg.String() == "esc" && m.list.FilterState() != list.Filtering) {
			return m, tea.Quit
		}
		if msg.String() == "enter" && m.list.FilterState() != list.Filtering {
			if item, ok := m.list.SelectedItem().(choiceItem); ok && item.index >= 0 {
				m.selected, m.accepted = item, true
				return m, tea.Quit
			}
		}
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m *choicePrompt) View() tea.View {
	label := m.question + ":"
	if m.accepted {
		return tea.NewView(label + " " + m.selected.label + "\n")
	}
	return tea.NewView(label + "\n" + m.list.View() + "\n↑/↓ choose  / filter  Enter confirm  Esc cancel")
}
