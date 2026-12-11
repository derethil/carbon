package cmd

import (
	"context"
	"fmt"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/derethil/carbon/internal/config"
	"github.com/derethil/carbon/internal/workforce"
	"github.com/urfave/cli/v3"
)

var probeCmd = &cli.Command{
	Name:  "probe",
	Usage: "Open the Workforce time page headlessly and report where Chromium lands",
	Action: func(ctx context.Context, cmd *cli.Command) error {
		browser := workforce.FromConfig(config.FromContext(ctx))
		stop := cliutil.StartProgress(cmd.Writer, "Opening QuickBooks Workforce")
		defer stop()

		location, err := browser.Probe(ctx)
		if err != nil {
			return err
		}

		stop()
		fmt.Fprintf(cmd.Writer, "Headless Chromium landed at %s\n", location)
		return nil
	},
}
