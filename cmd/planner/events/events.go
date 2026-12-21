// Package events implements the "planner events" command.
package events

import "github.com/spf13/cobra"

// NewCommand returns the "events" command.
func NewCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "events",
		Aliases: []string{"event"},
		Short:   "Manage calendar events",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
}
