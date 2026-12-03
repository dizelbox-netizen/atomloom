//go:build !windows

package main

import (
	"os"
	"syscall"
)

func openEntryPreflightFile(path string, flags int) (*os.File, error) {
	return os.OpenFile(path, flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
}
