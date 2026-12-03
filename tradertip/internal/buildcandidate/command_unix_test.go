//go:build darwin || linux

package buildcandidate

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildCandidateTimeoutStopsCompilerDescendants(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(root, "orphan-descendant")
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err = execute(ctx, invocation{Executable: "/bin/sh", Directory: root,
		Args: []string{"-c", `(sleep 0.6; echo orphan > "$1") & wait`, "fixture", sentinel}, Env: []string{"PATH=/usr/bin:/bin"}})
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatal("compiler process group did not stop on deadline", err)
	}
	time.Sleep(700 * time.Millisecond)
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatal("compiler descendant survived cancellation")
	}
}

func TestBuildCandidateCommandOutputIsBounded(t *testing.T) {
	var output boundedBuffer
	raw := make([]byte, commandMaxBytes+10)
	n, err := output.Write(raw)
	if err != nil || n != len(raw) || output.Len() != commandMaxBytes || !output.overflow {
		t.Fatal("compiler output was unbounded or could block its writer")
	}
}
