// Package serve implements the "planner serve" command.
package serve

import (
	"errors"

	"github.com/spf13/cobra"
)

// NewCommand returns the "serve" command.
func NewCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Serve a web page listing tasks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return errors.New("serve is not implemented yet")
		},
	}
}
