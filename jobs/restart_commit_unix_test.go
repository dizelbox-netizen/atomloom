//go:build darwin || linux || freebsd

package jobs

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// A test-only store wrapper kills the process immediately after the durable
// storage update, before Tick can deliver its result to the caller.
type exitAfterScheduleCommit struct{ al.Store }

func (w exitAfterScheduleCommit) Update(update func(*al.State) error) error {
	if err := w.Store.Update(update); err != nil {
		return err
	}
	os.Exit(77)
	return nil
}

func TestPureScheduleCrashAfterCommitBeforeReply(t *testing.T) {
	const childPath = "ATOMLOOM_TEST_SCHEDULE_CRASH_DIR"
	const firstSlot = 100
	if state := os.Getenv(childPath); state != "" {
		db, err := al.OpenFileStore(state)
		if err != nil {
			t.Fatal(err)
		}
		runner, _, _, _ := setup(t, exitAfterScheduleCommit{db}, increment)
		if _, _, err := runner.Tick(t.Context(), time.Unix(firstSlot, 0)); err != nil {
			t.Fatal(err)
		}
		t.Fatal("commit returned to caller instead of process exit")
	}

	directory := filepath.Join(t.TempDir(), "private")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestPureScheduleCrashAfterCommitBeforeReply$")
	cmd.Env = append(os.Environ(), childPath+"="+directory)
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 77 {
		t.Fatalf("missing abrupt exit after durable commit: %v %s", err, output)
	}
	file := filepath.Join(directory, "state.json")
	snapshot, err := os.ReadFile(file)
	if err != nil {
		t.Fatal("no durable state after child exit:", err)
	}

	db, err := al.OpenFileStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	calls := 0
	runner, _, _, _ := setup(t, db, func(ctx context.Context, in al.Inputs) (any, error) {
		calls++
		return increment(ctx, in)
	})
	old, exists, err := runner.Snapshot()
	if err != nil || !exists || old.Ticks != 1 || old.State["count"] != int64(1) || old.LastSlot != firstSlot {
		t.Fatalf("wrong result after restart: %+v exists=%t error=%v", old, exists, err)
	}
	replay, ran, err := runner.Tick(t.Context(), time.Unix(firstSlot, 999000000))
	if err != nil || ran || calls != 0 || replay.Ticks != old.Ticks {
		t.Fatalf("acknowledgment loss repeated the original slot: %+v ran=%t calls=%d error=%v", replay, ran, calls, err)
	}
	afterReplay, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(snapshot, afterReplay) {
		t.Fatal("replay changed stored bytes:", err)
	}
	next, ran, err := runner.Tick(t.Context(), time.Unix(firstSlot+1, 0))
	if err != nil || !ran || calls != 1 || next.Ticks != 2 || next.State["count"] != int64(2) || next.LastSlot != firstSlot+1 {
		t.Fatalf("wrong next slot: %+v ran=%t calls=%d error=%v", next, ran, calls, err)
	}
}
