// Command planner manages tasks and calendar events.
package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"charm.land/log/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/planner/events"
	"joelw.dev/planner/cmd/planner/initialize"
	"joelw.dev/planner/cmd/planner/internal/cli"
	"joelw.dev/planner/cmd/planner/sync"
	"joelw.dev/planner/cmd/planner/tasks"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/tui"
)

func main() {
	// Commands get the logger with log.FromContext, to help with debugging. They tell
	// what they did with package cli instead. Both write to stderr, leaving stdout
	// for command output.
	logger := log.New(os.Stderr)
	ctx := log.WithContext(context.Background(), logger)
	if err := newCommand().ExecuteContext(ctx); err != nil {
		cli.Error(os.Stderr, err)
		os.Exit(1)
	}
}

// logLevels are the values of --log-level. Fatal isn't one, as it would hide why
// a command failed.
var logLevels = []string{"debug", "info", "warn", "error"}

func newCommand() *cobra.Command {
	var logLevel string
	cmd := &cobra.Command{
		Use:          "planner",
		Short:        "Manage tasks and calendar events",
		Long:         "Manage tasks and calendar events.\n\nWithout a command, this shows them and keeps them synced.",
		Version:      planner.Version(),
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		// main shows the error instead.
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(logLevels, logLevel) {
				return fmt.Errorf("--log-level: invalid level %q, use %s", logLevel, strings.Join(logLevels, ", "))
			}
			level, err := log.ParseLevel(logLevel)
			if err != nil {
				return err
			}
			log.FromContext(cmd.Context()).SetLevel(level)
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
				return tui.Run(cmd.Context())
			}
			return cmd.Help()
		},
	}

	cmd.PersistentFlags().StringVar(&logLevel, "log-level", "info", "lowest `level` to log: "+strings.Join(logLevels, ", "))
	if err := cmd.RegisterFlagCompletionFunc("log-level", cobra.FixedCompletions(logLevels, cobra.ShellCompDirectiveNoFileComp)); err != nil {
		panic(err) // only if the flag doesn't exist
	}

	// Grouping our commands lists them apart from Cobra's help and completion.
	group := &cobra.Group{ID: "planner", Title: "Commands:"}
	cmd.AddGroup(group)
	for _, sub := range []*cobra.Command{
		initialize.NewCommand(),
		tasks.NewCommand(),
		events.NewCommand(),
		sync.NewCommand(),
	} {
		sub.GroupID = group.ID
		cmd.AddCommand(sub)
	}
	return cmd
}
