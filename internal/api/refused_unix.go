//go:build !windows

package api

import "syscall"

const connectionRefused = syscall.ECONNREFUSED
