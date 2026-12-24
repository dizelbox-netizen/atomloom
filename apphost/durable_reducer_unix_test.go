//go:build darwin || linux || freebsd

package apphost

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// This test-only wrapper exits after the actual private FileStore has returned
// from its durable update, before Apply can return the receipt to its caller.
type reducerExitAfterCommit struct{ al.Store }

func (w reducerExitAfterCommit) Update(fn func(*al.State) error) error {
	if e := w.Store.Update(fn); e != nil {
		return e
	}
	os.Exit(77)
	return nil
}

func TestDurableReducerCrashAfterCommitBeforeReply(t *testing.T) {
	const childPath = "ATOMLOOM_TEST_DURABLE_REDUCER_CRASH_DIR"
	initial := []byte(`{"count":0}`)
	body := []byte(`{"delta":2}`)
	var count atomic.Int64
	p := reducerFixture(t, &count, nil, false, al.Pure)
	if state := os.Getenv(childPath); state != "" {
		db, e := al.OpenFileStore(state)
		if e != nil {
			t.Fatal(e)
		}
		r := reducerTestOpen(t, reducerExitAfterCommit{db}, p, initial, 3)
		if _, e := r.Apply(t.Context(), "r1", body); e != nil {
			t.Fatal(e)
		}
		t.Fatal("commit returned to caller instead of process exit")
	}
	dir := filepath.Join(t.TempDir(), "owner-private")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestDurableReducerCrashAfterCommitBeforeReply$")
	cmd.Env = append(os.Environ(), childPath+"="+dir)
	log, e := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(e, &exit) || exit.ExitCode() != 77 {
		t.Fatalf("missing abrupt exit after durable commit: %v %s", e, log)
	}
	file := filepath.Join(dir, "state.json")
	before, e := os.ReadFile(file)
	if e != nil {
		t.Fatal("missing committed file", e)
	}
	db, e := al.OpenExistingFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	r := reducerTestOpen(t, db, p, initial, 3)
	if rev, _ := reducerSnapshot(t, db); rev != 1 {
		t.Fatal("expected one persisted request", rev)
	}
	want := reducerExpected(t, p, "r1", body, 1, 2)
	got, e := r.Apply(t.Context(), "r1", body)
	if e != nil || !bytes.Equal(got, want) || count.Load() != 0 {
		t.Fatal("lost reply caused reexecution or changed receipt:", string(got), e, count.Load())
	}
	if out, e := r.Apply(t.Context(), "r1", []byte(`{"delta":3}`)); out != nil || !al.Is(e, al.Conflict) || count.Load() != 0 {
		t.Fatal(out, e, count.Load())
	}
	after, e := os.ReadFile(file)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("replay or conflict changed committed bytes:", e)
	}
	next := []byte(`{"delta":3}`)
	if got, e := r.Apply(t.Context(), "r2", next); e != nil || !bytes.Equal(got, reducerExpected(t, p, "r2", next, 2, 5)) || count.Load() != 1 {
		t.Fatal("wrong successor state after restart:", string(got), e, count.Load())
	}
	if rev, _ := reducerSnapshot(t, db); rev != 2 {
		t.Fatal("wrong successor revision", rev)
	}
}
