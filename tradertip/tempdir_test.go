package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// On macOS /tmp and /var can be symlinks. The production readers deliberately
// reject symlink ancestors. Give all fixtures an actual directory, including
// child test processes, without changing the readers or their negative tests.
func TestMain(m *testing.M) {
	path, err := filepath.EvalSymlinks(os.TempDir())
	if err == nil {
		err = os.Setenv("TMPDIR", path)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "canonical test temporary directory:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
