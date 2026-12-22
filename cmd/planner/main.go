// Command planner manages tasks and calendar events.
package main

import (
	"context"
	"os"

	"charm.land/log/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/planner/events"
	"joelw.dev/planner/cmd/planner/initialize"
	"joelw.dev/planner/cmd/planner/sync"
	"joelw.dev/planner/cmd/planner/tasks"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/tui"
)

func main() {
	// Commands get the logger with log.FromContext. It writes to stderr, leaving
	// stdout for command output.
	logger := log.New(os.Stderr)
	ctx := log.WithContext(context.Background(), logger)
	if err := newCommand().ExecuteContext(ctx); err != nil {
		logger.Error(err)
		os.Exit(1)
	}
}

func newCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "planner",
		Short:        "Manage tasks and calendar events",
		Long:         "Manage tasks and calendar events.\n\nWithout a command, this shows them and keeps them synced.",
		Version:      planner.Version(),
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		// main logs the error instead.
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
				return tui.Run(cmd.Context())
			}
			return cmd.Help()
		},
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
