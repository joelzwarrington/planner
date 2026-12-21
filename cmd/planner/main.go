// Command planner manages tasks and calendar events.
package main

import (
	"context"
	"os"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/planner/events"
	"joelw.dev/planner/cmd/planner/initialize"
	"joelw.dev/planner/cmd/planner/remote"
	"joelw.dev/planner/cmd/planner/tasks"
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
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		// main logs the error instead.
		SilenceErrors: true,
		// TODO: open the TUI when run in a terminal.
		RunE: func(cmd *cobra.Command, args []string) error {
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
	} {
		sub.GroupID = group.ID
		cmd.AddCommand(sub)
	}
	syncGroup := &cobra.Group{ID: "sync", Title: "Sync commands:"}
	cmd.AddGroup(syncGroup)
	for _, sub := range remote.NewCommands() {
		sub.GroupID = syncGroup.ID
		cmd.AddCommand(sub)
	}
	return cmd
}
