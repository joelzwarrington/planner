//go:build !unix

package command

import "os"

// InForeground reports whether this can use its terminal.
func InForeground(*os.File) bool { return true }
