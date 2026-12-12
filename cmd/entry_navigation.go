package cmd

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/workforce"
)

var errLoadingEntryOptions = errors.New("loading Workforce options…")

type entryNavigation struct {
	ctx       context.Context
	program   *tea.Program
	confirmed *bool
	goingBack bool
	submit    tea.KeyPressMsg
	lookup    *entryOptionLookup
	lookupErr error
}

type entryOptionLookup struct {
	cancel    context.CancelFunc
	done      chan struct{}
	discarded bool
}

type entryOptionsLoaded struct {
	lookup *entryOptionLookup
	apply  func() error
}

func (n *entryNavigation) run(form *huh.Form) error {
	defer func() {
		if n.lookup != nil {
			n.lookup.cancel()
			<-n.lookup.done
		}
	}()
	return cliutil.RunForm(n.ctx, form, func(program *tea.Program) {
		n.program = program
	}, tea.WithFilter(n.filter))
}

func (n *entryNavigation) filter(_ tea.Model, msg tea.Msg) tea.Msg {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		n.lookupErr = nil
		key := msg.String()
		n.goingBack = key == "shift+tab"
		if n.lookup != nil {
			switch key {
			case "shift+tab", "ctrl+c", "esc":
				n.lookup.discarded = true
				n.lookup.cancel()
			default:
				return nil
			}
		}
		if n.goingBack {
			if n.confirmed != nil {
				*n.confirmed = false
			}
			// Huh validates on blur and refuses Back when a filter has no matches.
			return huh.PrevField()
		}
		n.submit = msg
	case entryOptionsLoaded:
		n.lookup = nil
		if msg.lookup.discarded {
			return nil
		}
		n.lookupErr = msg.apply()
		// Retry the submit now that validation can use the result.
		return n.submit
	}
	return msg
}

func (n *entryNavigation) load(read func(context.Context) ([]workforce.EntryChoice, error), apply func([]workforce.CachedChoice) error) error {
	if n.program == nil {
		choices, err := read(n.ctx)
		if err != nil {
			return err
		}
		return apply(liveOptions(choices))
	}
	ctx, cancel := context.WithCancel(n.ctx)
	lookup := &entryOptionLookup{cancel: cancel, done: make(chan struct{})}
	n.lookup = lookup
	program := n.program
	go func() {
		choices, err := read(ctx)
		cancel()
		close(lookup.done)
		program.Send(entryOptionsLoaded{lookup: lookup, apply: func() error {
			if err != nil {
				return err
			}
			return apply(liveOptions(choices))
		}})
	}()
	return errLoadingEntryOptions
}

func (n *entryNavigation) validateChoice(validate func(workforce.CachedChoice) error) func(workforce.CachedChoice) error {
	return validateEntryField(&n.goingBack, func(choice workforce.CachedChoice) error {
		if n.lookupErr != nil {
			return n.lookupErr
		}
		return validate(choice)
	})
}
