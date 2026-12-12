package cmd

import (
	"context"
	"errors"
	"io"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/workforce"
)

var errLoadingEntryOptions = errors.New("loading Workforce options…")

type entryNavigation struct {
	ctx         context.Context
	program     *tea.Program
	confirmed   *bool
	goingBack   bool
	submit      tea.KeyPressMsg
	lookup      *entryOptionLookup
	lookupErr   error
	preparation *entryPreparation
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

type entryPreparation struct {
	field       *huh.Note
	read        func(context.Context) (func(), error)
	signIn      func() error
	done        chan struct{}
	ready       bool
	needsSignIn bool
	err         error
}

type entryPrepared struct {
	apply func()
	err   error
}

type entrySignedIn struct{ err error }

// The sign-in prompts need exclusive access to the terminal.
type entrySignIn func() error

func (signIn entrySignIn) Run() error   { return signIn() }
func (entrySignIn) SetStdin(io.Reader)  {}
func (entrySignIn) SetStdout(io.Writer) {}
func (entrySignIn) SetStderr(io.Writer) {}

func (p *entryPreparation) start(ctx context.Context, program *tea.Program) {
	done := make(chan struct{})
	p.done = done
	go func() {
		apply, err := p.read(ctx)
		close(done)
		program.Send(entryPrepared{apply: apply, err: err})
	}()
}

func (p *entryPreparation) update(ctx context.Context, program *tea.Program, form *huh.Form, msg tea.Msg) tea.Msg {
	loading := form.GetFocusedField() == p.field
	switch result := msg.(type) {
	case entryPrepared:
		if errors.Is(result.err, workforce.ErrSignInRequired) {
			p.needsSignIn = true
			break
		}
		if result.err != nil {
			p.err = result.err
			return tea.Quit()
		}
		result.apply()
		p.ready = true
		form.UpdateFieldPositions()
		if loading {
			return huh.NextField()
		}
	case entrySignedIn:
		if result.err != nil {
			p.err = result.err
			return tea.Quit()
		}
		p.start(ctx, program)
	}
	if loading && !p.ready {
		if key, ok := msg.(tea.KeyPressMsg); ok {
			switch key.String() {
			case "shift+tab", "esc", "ctrl+c":
				return msg
			}
		}
		if p.needsSignIn {
			p.needsSignIn = false
			return tea.Exec(entrySignIn(p.signIn), func(err error) tea.Msg { return entrySignedIn{err: err} })()
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return nil
		}
	}
	return msg
}

func (n *entryNavigation) run(form *huh.Form) error {
	defer func() {
		if n.lookup != nil {
			n.lookup.cancel()
			<-n.lookup.done
		}
	}()
	ctx, cancel := context.WithCancel(n.ctx)
	err := cliutil.RunForm(ctx, form, func(program *tea.Program) {
		n.program = program
		if n.preparation != nil {
			n.preparation.start(ctx, program)
		}
	}, tea.WithFilter(func(model tea.Model, msg tea.Msg) tea.Msg {
		if n.preparation != nil {
			msg = n.preparation.update(ctx, n.program, form, msg)
		}
		return n.filter(model, msg)
	}))
	cancel()
	if n.preparation != nil {
		if n.preparation.done != nil {
			<-n.preparation.done
		}
		if err == nil {
			err = n.preparation.err
		}
	}
	return err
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
