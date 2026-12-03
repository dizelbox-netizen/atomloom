package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A child test process bounds the old completion deadlock without retaining a
// stuck goroutine in the parent suite. No Python, model, account or broker is used.
func TestAI2PythonCompletionReturnsAndReportsExit(t *testing.T) {
	for _, tc := range []struct {
		name, command, want string
	}{
		{"success", "printf 'completion fixture\\n'", "прогон готов за"},
		{"nonzero", "printf 'completion fixture\\n'; exit 7", "прогон с ошибкой за"},
		{"start_failure", "", "прогон не запустился"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAI2PythonCompletionHelper$", "-test.count=1")
			cmd.Env = append(os.Environ(), "TRADERTIP_AI2_COMPLETION_HELPER=1", "TRADERTIP_AI2_COMPLETION_COMMAND="+tc.command)
			output, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatalf("completed child left its runner waiting: %v\n%s", ctx.Err(), output)
			}
			if err != nil {
				t.Fatalf("completion helper: %v\n%s", err, output)
			}
			if !strings.Contains(string(output), tc.want) {
				t.Fatalf("terminal status %q missing: %s", tc.want, output)
			}
		})
	}
}

func TestAI2PythonCompletionHelper(t *testing.T) {
	if os.Getenv("TRADERTIP_AI2_COMPLETION_HELPER") != "1" {
		t.Skip("isolated completion process helper")
	}
	dir := t.TempDir()
	lock := filepath.Join(dir, "py-run.lock")
	lease, _, err := ai2TryRunLock(lock)
	if err != nil || lease == nil {
		t.Fatalf("fixture lock not acquired: %v", err)
	}
	command := os.Getenv("TRADERTIP_AI2_COMPLETION_COMMAND")
	if command == "" {
		runAI2PythonOnce(filepath.Join(dir, "absent-interpreter"), dir, nil, lease)
	} else {
		runAI2PythonOnce("/bin/sh", dir, []string{"-c", command}, lease)
	}
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("completed runner retained the lock: %v", err)
	}
	retry, _, err := ai2TryRunLock(lock)
	if err != nil || retry == nil {
		t.Fatalf("completed runner retained the kernel lease: %v", err)
	}
	retry.release()
}

func TestAI2PythonLogFollowerPreservesExitWithoutReadableLog(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "run.log")
	if err := os.WriteFile(regular, []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		offset     int64
	}{
		{"missing", filepath.Join(dir, "missing.log"), 0},
		{"invalid_offset", regular, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := errors.New("fixture child failed")
			done := make(chan error, 1)
			done <- want
			if got := tailAI2RunLog(tc.path, tc.offset, done); !errors.Is(got, want) {
				t.Fatalf("child exit error lost when log unavailable: %v", got)
			}
		})
	}
}
