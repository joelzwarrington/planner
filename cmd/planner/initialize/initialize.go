// Package initialize implements the "planner init" command.
//
// It isn't named init because Go doesn't allow importing a package as init.
package initialize

import (
	"errors"
	"io/fs"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"joelw.dev/planner/internal/planner"
)

// files are the files created by "planner init".
var files = []string{planner.TasksFile, planner.EventsFile}

// NewCommand returns the "init" command.
func NewCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Initialize a directory to track tasks and events",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			logger := log.FromContext(cmd.Context())
			for _, name := range files {
				err := planner.InitFile(name)
				switch {
				case errors.Is(err, fs.ErrExist):
					logger.Info("already exists, skipping", "file", name)
				case err != nil:
					return err
				default:
					logger.Info("created", "file", name)
				}
			}
			return nil
		},
	}
}
