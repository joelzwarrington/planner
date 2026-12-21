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
	var empty bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize a directory to track tasks and events",
		Long: `Initialize a directory to track tasks and events.

The files are created with example tasks and events, to show what they can
have, unless --empty is given or the directory is linked to a space.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			logger := log.FromContext(cmd.Context())
			for _, name := range files {
				added, err := planner.InitFile(name, !empty)
				switch {
				case errors.Is(err, fs.ErrExist):
					logger.Info("already exists, skipping", "file", name)
				case err != nil:
					return err
				case added:
					logger.Info("created with examples", "file", name)
				default:
					logger.Info("created", "file", name)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&empty, "empty", false, "create the files without example tasks and events")
	return cmd
}
