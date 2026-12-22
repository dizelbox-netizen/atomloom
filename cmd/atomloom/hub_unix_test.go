//go:build darwin || linux || freebsd

package main

import (
	"path/filepath"
	"syscall"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHubRejectsFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readHubFile(path, 10); !al.Is(err, al.Unavailable) {
		t.Fatalf("FIFO treated as readable file: %v", err)
	}
}
