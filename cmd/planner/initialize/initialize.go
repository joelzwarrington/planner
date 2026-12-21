// Package initialize implements the "planner init" command.
//
// It isn't named init because Go doesn't allow importing a package as init.
package initialize

import (
	"errors"
	"io/fs"
	"os"

	"charm.land/log/v2"
	"github.com/spf13/cobra"
)

// files are the files created by "planner init".
var files = []string{"todo.txt", "calendar.txt"}

// NewCommand returns the "init" command.
func NewCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Initialize a directory to track tasks and events",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			logger := log.FromContext(cmd.Context())
			for _, name := range files {
				err := create(name)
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

// create creates an empty file. If name already exists, it's left unchanged
// and the error matches [fs.ErrExist].
func create(name string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}
