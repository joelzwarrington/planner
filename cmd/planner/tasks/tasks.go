// Package tasks implements the "planner tasks" command.
package tasks

import "github.com/spf13/cobra"

// NewCommand returns the "tasks" command.
func NewCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "tasks",
		Aliases: []string{"task"},
		Short:   "Manage tasks",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
}
