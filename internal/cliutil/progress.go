package cliutil

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"charm.land/bubbles/v2/spinner"
	"github.com/charmbracelet/x/term"
)

func StartProgress(out io.Writer, message string) func() {
	file, ok := out.(*os.File)
	if !ok || !term.IsTerminal(file.Fd()) {
		return func() {}
	}

	model := spinner.New(spinner.WithSpinner(spinner.Dot))
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		ticker := time.NewTicker(model.Spinner.FPS)
		defer ticker.Stop()
		defer close(stopped)

		for {
			fmt.Fprintf(out, "\r%s %s", model.View(), message)
			select {
			case <-ticker.C:
				model, _ = model.Update(model.Tick())
			case <-stop:
				fmt.Fprint(out, "\r\x1b[2K")
				return
			}
		}
	}()

	return sync.OnceFunc(func() {
		close(stop)
		<-stopped
	})
}
