package aistrat

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Training storage forbids symlink ancestors. Resolve the platform's temporary
// root for fixtures; the explicit malicious-symlink tests remain unchanged.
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
