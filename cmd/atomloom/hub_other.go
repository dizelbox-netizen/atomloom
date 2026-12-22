//go:build !darwin && !linux && !freebsd

package main

import "os"

func openHubFile(path string) (*os.File, error) {
	return os.Open(path)
}
