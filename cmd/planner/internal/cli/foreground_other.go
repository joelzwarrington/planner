//go:build !unix

package cli

import "os"

func inForeground(*os.File) bool { return true }
