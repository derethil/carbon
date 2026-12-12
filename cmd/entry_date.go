package cmd

import (
	"io"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/CameronJHall/bubble-datepicker/v2"
	"github.com/charmbracelet/x/term"
	"github.com/urfave/cli/v3"
)

const entryDateTitle = "Work date (YYYY-MM-DD)"

func entryDateInput(cmd *cli.Command, value *string, goingBack *bool) (huh.Field, error) {
	if cmd.IsSet("date") {
		return entryInput(cmd, "date", entryDateTitle, value, goingBack, parseEntryDate)
	}
	if os.Getenv("TERM") == "dumb" {
		return accessibleEntryDateInput(value), nil
	}
	// Allow room for the full calendar, the Huh border, and navigation help.
	width, height, err := term.GetSize(os.Stdout.Fd())
	if err != nil || !entryCalendarFits(width, height) {
		return entryInput(cmd, "date", entryDateTitle, value, goingBack, parseEntryDate)
	}
	date, err := parseEntryDate(*value)
	if err != nil {
		return nil, err
	}

	calendar := datepicker.New(date)
	calendar.SelectDate()
	calendar.Styles.Header = calendar.Styles.Header.Padding(0)
	calendar.Styles.Date = calendar.Styles.Date.Padding(0, 1)
	calendar.Styles.FocusedText = calendar.Styles.FocusedText.Reverse(true)
	calendar.KeyMap.Quit.SetEnabled(false)
	return &entryDatePicker{
		Note:     huh.NewNote().Title("Work date").Description(calendar.View()),
		calendar: calendar,
		value:    value,
	}, nil
}

type entryDatePicker struct {
	*huh.Note
	calendar datepicker.Model
	value    *string
	compact  bool
}

func accessibleEntryDateInput(value *string) *huh.Input {
	return huh.NewInput().Key("date").Title(entryDateTitle + " [" + *value + "] ").Value(value).
		Validate(func(input string) error {
			input = strings.TrimSpace(input)
			if input == "" {
				return nil
			}
			_, err := parseEntryDate(input)
			return err
		})
}

func entryCalendarFits(width, height int) bool {
	return width >= 30 && height >= 15
}

func (p *entryDatePicker) WithWidth(width int) huh.Field {
	_, height, err := term.GetSize(os.Stdout.Fd())
	p.compact = err != nil || !entryCalendarFits(width, height)
	p.Note.WithWidth(width)
	p.refreshDescription()
	return p
}

func (p *entryDatePicker) refreshDescription() {
	if p.compact {
		p.Description(p.calendar.Time.Format(time.DateOnly))
		return
	}
	p.Description(p.calendar.View())
}

func (p *entryDatePicker) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	press, ok := msg.(tea.KeyPressMsg)
	if !ok {
		_, cmd := p.Note.Update(msg)
		return p, cmd
	}

	var cmd tea.Cmd
	switch press.String() {
	case "enter", "tab":
		*p.value = p.calendar.Time.Format(time.DateOnly)
		return p, huh.NextField
	case "shift+tab":
		return p, huh.PrevField
	case "pgup":
		p.moveMonth(-1)
	case "pgdown":
		p.moveMonth(1)
	default:
		p.calendar, cmd = p.calendar.Update(msg)
	}
	p.refreshDescription()
	return p, cmd
}

func (p *entryDatePicker) moveMonth(delta int) {
	date := p.calendar.Time
	first := time.Date(date.Year(), date.Month()+time.Month(delta), 1, 0, 0, 0, 0, date.Location())
	lastDay := first.AddDate(0, 1, -1).Day()
	p.calendar.SetTime(first.AddDate(0, 0, min(date.Day(), lastDay)-1))
}

func (p *entryDatePicker) KeyBinds() []key.Binding {
	return append(p.Note.KeyBinds(),
		key.NewBinding(key.WithKeys("up", "down", "left", "right"), key.WithHelp("↑↓←→", "move")),
		key.NewBinding(key.WithKeys("pgup", "pgdown"), key.WithHelp("pgup/pgdn", "month")),
	)
}

func (p *entryDatePicker) GetKey() string { return "date" }
func (p *entryDatePicker) GetValue() any  { return *p.value }

func (p *entryDatePicker) Run() error {
	return huh.Run(p)
}

func (p *entryDatePicker) RunAccessible(w io.Writer, r io.Reader) error {
	return accessibleEntryDateInput(p.value).RunAccessible(w, r)
}
