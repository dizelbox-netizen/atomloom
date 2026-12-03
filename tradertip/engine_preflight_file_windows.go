//go:build windows

package main

import "os"

// The common writer rejects reparse/symlink paths and verifies the opened file
// identity before reading/writing any bytes. New paths use exclusive creation.
func openEntryPreflightFile(path string, flags int) (*os.File, error) {
	return os.OpenFile(path, flags, 0600)
}
