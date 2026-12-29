//go:build unix

package command

import (
	"os"

	"golang.org/x/sys/unix"
)

// InForeground reports whether this can use its terminal. A background job, such as
// "planner sync &", would be stopped for trying to.
func InForeground(terminal *os.File) bool {
	group, err := unix.IoctlGetInt(int(terminal.Fd()), unix.TIOCGPGRP)
	return err == nil && group == unix.Getpgrp()
}
