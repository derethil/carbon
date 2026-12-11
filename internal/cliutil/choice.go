package cliutil

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

const (
	choiceLimit   = 8
	listExtraRows = 3 // Bubbles reserves a filter row and two pagination rows.
	noteIndent    = "  "
)

type Choice struct {
	Label       string
	Description string
}

func PromptForChoice(ctx context.Context, question string, choices []string, defaultIndex int) (int, error) {
	items := make([]Choice, len(choices))
	for i, label := range choices {
		items[i] = Choice{Label: label}
	}
	return PromptForChoiceItems(ctx, question, items, defaultIndex)
}

func PromptForChoiceItems(ctx context.Context, question string, choices []Choice, defaultIndex int) (int, error) {
	if len(choices) == 0 {
		return 0, fmt.Errorf("no choices available for %s", question)
	}

	delegate := choiceDelegate{DefaultDelegate: list.NewDefaultDelegate()}
	delegate.SetSpacing(0)
	items := make([]list.Item, 0, len(choices)+1)
	if defaultIndex < 0 {
		items = append(items, choiceItem{choice: Choice{Label: "Choose an option"}, index: -1})
	}
	for i, choice := range choices {
		items = append(items, choiceItem{choice: choice, index: i})
	}
	width, height, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		width, height, _ = term.GetSize(os.Stdin.Fd())
	}
	if width <= 0 || height <= 0 {
		width, height = 80, 24
	}
	model := list.New(items, delegate, width, height)
	model.SetShowTitle(false)
	model.SetShowStatusBar(false)
	model.SetShowHelp(false)
	model.DisableQuitKeybindings()
	model.Select(max(defaultIndex, 0))

	prompt := &choicePrompt{question: question, list: model, delegate: delegate}
	prompt.resize(width, height)
	if err := runPrompt(ctx, prompt); err != nil {
		return 0, err
	}
	if !prompt.accepted {
		return 0, errPromptCanceled
	}
	return prompt.selected.index, nil
}

type choiceItem struct {
	choice Choice
	index  int
}

func (i choiceItem) Title() string       { return i.choice.Label }
func (i choiceItem) Description() string { return i.choice.Description }
func (i choiceItem) FilterValue() string {
	if i.index < 0 {
		return ""
	}
	if i.choice.Description == "" {
		return i.choice.Label
	}
	return i.choice.Label + " " + i.choice.Description
}

type choiceDelegate struct {
	list.DefaultDelegate
}

func (d choiceDelegate) wrapNote(note string, width int) string {
	padding := d.Styles.NormalTitle.GetPaddingLeft() + d.Styles.NormalTitle.GetPaddingRight()
	columns := width - padding - len(noteIndent)
	if columns < 1 || note == "" {
		return ""
	}
	return ansi.Wrap(note, columns, "")
}

func (d choiceDelegate) Render(w io.Writer, model list.Model, index int, item list.Item) {
	if d.ShowDescription {
		choice := item.(choiceItem)
		note := d.wrapNote(choice.Description(), model.Width())
		d.ShowDescription = note != ""
		choice.choice.Description = noteIndent + strings.ReplaceAll(note, "\n", "\n"+noteIndent)
		item = choice
	}
	d.DefaultDelegate.Render(w, model, index, item)
}

type choicePrompt struct {
	question string
	list     list.Model
	delegate choiceDelegate
	selected choiceItem
	accepted bool
}

func (m *choicePrompt) Init() tea.Cmd { return nil }

func (m *choicePrompt) resize(width, height int) {
	availableRows := max(1, height-3-listExtraRows)
	itemHeight := 1
	for _, item := range m.list.Items() {
		if note := m.delegate.wrapNote(item.(choiceItem).Description(), width); note != "" {
			itemHeight = max(itemHeight, 2+strings.Count(note, "\n"))
		}
	}
	itemHeight = min(itemHeight, availableRows)
	m.delegate.ShowDescription = itemHeight > 1
	m.delegate.SetHeight(itemHeight)
	m.list.SetDelegate(m.delegate)
	items := max(1, min(choiceLimit, len(m.list.Items()), availableRows/itemHeight))
	m.list.SetSize(max(1, width), items*itemHeight+listExtraRows)
}

func (m *choicePrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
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
		return tea.NewView(label + " " + m.selected.Title() + "\n")
	}
	return tea.NewView(label + "\n" + m.list.View() + "\n↑/↓ choose  / filter  Enter confirm  Esc cancel")
}
