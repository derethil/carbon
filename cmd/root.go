package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/derethil/carbon/internal/config"
	"github.com/urfave/cli/v3"
)

var globalFlags = []cli.Flag{
	&cli.StringFlag{
		Name:        "config",
		Aliases:     []string{"c"},
		Usage:       "Path to the TOML configuration file",
		Category:    "GENERAL OPTIONS",
		DefaultText: config.DefaultConfigPath(),
	},
}

var rootCmd = &cli.Command{
	Name:  "carbon",
	Usage: "Record your daily time in QuickBooks Workforce",
	Flags: append(config.Flags(), globalFlags...),
	Before: func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
		path := config.DefaultConfigPath()
		if cmd.IsSet("config") {
			path = cmd.String("config")
		}
		cfg, err := config.Load(cmd, path)
		if err != nil {
			return ctx, err
		}
		return config.NewContext(ctx, cfg), nil
	},
	Commands: []*cli.Command{
		loginCmd,
		addCmd,
		editCmd,
		deleteCmd,
		listCmd,
		reviewCmd,
		syncCmd,
	},
}

func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := rootCmd.Run(ctx, os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
