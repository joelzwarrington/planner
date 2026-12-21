// Command planner manages tasks and calendar events.
package main

import (
	"os"

	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/planner/events"
	"joelw.dev/planner/cmd/planner/serve"
	"joelw.dev/planner/cmd/planner/tasks"
)

func main() {
	if err := newCommand().Execute(); err != nil {
		os.Exit(1)
	}
}

func newCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "planner",
		Short:        "Manage tasks and calendar events",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		// TODO: open the TUI when run in a terminal.
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	// Grouping our commands lists them apart from Cobra's help and completion.
	group := &cobra.Group{ID: "planner", Title: "Commands:"}
	cmd.AddGroup(group)
	for _, sub := range []*cobra.Command{
		tasks.NewCommand(),
		events.NewCommand(),
		serve.NewCommand(),
	} {
		sub.GroupID = group.ID
		cmd.AddCommand(sub)
	}
	return cmd
}
