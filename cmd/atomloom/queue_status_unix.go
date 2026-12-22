//go:build darwin || linux || freebsd

package main

import al "github.com/dizelbox-netizen/atomloom"

func readQueueStatusStore(dir string) (al.State, error) {
	return al.ReadExistingFileStore(dir)
}
