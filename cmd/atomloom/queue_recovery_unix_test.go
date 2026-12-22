//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func TestQueueRecoveryIdentityReadOnly(t *testing.T) {
	ctx, atoms := t.Context(), std.Registry().Snapshot()
	root := t.TempDir()
	dir := filepath.Join(root, "queue")
	file, alt := filepath.Join(root, "job.json"), filepath.Join(root, "alt.json")
	if e := os.WriteFile(file, []byte(queueTestJob), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(alt, []byte(strings.Replace(queueTestJob, "9223372036854775807", "0", 1)), 0600); e != nil {
		t.Fatal(e)
	}
	check := func(path string) queueCheckReceipt {
		t.Helper()
		out, e := queueCheckJobCommand(ctx, atoms, []string{"queue-check-job", "--job", path})
		if e != nil {
			t.Fatal(e)
		}
		return out.(queueCheckReceipt)
	}
	expected, other := check(file), check(alt)
	if entries, e := os.ReadDir(root); e != nil || len(entries) != 2 {
		t.Fatal("preflight created files", entries, e)
	}
	if !formulaPin(expected.PlanSHA256) || !formulaPin(expected.TaskSHA256) || expected.PlanSHA256 != other.PlanSHA256 || expected.TaskSHA256 == other.TaskSHA256 {
		t.Fatal("fixture identities")
	}
	match := func(pin queueCheckReceipt, want workerqueue.JobIdentityMatch, code al.Code) {
		t.Helper()
		got, e := queueMatchJobCommand(ctx, []string{"queue-match-job", "--dir", dir, "--job", "exact", "--expect-plan", pin.PlanSHA256, "--expect-task", pin.TaskSHA256})
		if code != "" {
			if got != nil || !al.Is(e, code) {
				t.Fatal(got, e, code)
			}
			return
		}
		if e != nil || got != want {
			t.Fatal(got, e, want)
		}
	}
	match(expected, workerqueue.JobIdentityMatch{}, al.Unavailable)
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	// Discard submit receipt; only preflight pins survive.
	if _, e := queueLifecycleCommand(ctx, atoms, []string{"queue-submit", "--dir", dir, "--job", file, "--include-identity"}); e != nil {
		t.Fatal(e)
	}
	snapshot := func() []byte {
		t.Helper()
		b, e := os.ReadFile(filepath.Join(dir, "state.json"))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	before := snapshot()
	match(expected, workerqueue.JobIdentityMatch{Status: workerqueue.Queued, Attempt: 0}, "")
	match(other, workerqueue.JobIdentityMatch{}, al.Conflict)
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("match changed durable bytes")
	}
	if _, e := queueCancelCommand(ctx, atoms, []string{"queue-cancel", "--dir", dir, "--job", "exact", "--expect-plan", expected.PlanSHA256, "--expect-task", expected.TaskSHA256, "--attempt", "0"}); e != nil {
		t.Fatal(e)
	}
	match(expected, workerqueue.JobIdentityMatch{Status: workerqueue.Canceled, Attempt: 0}, "")
	func() {
		store, closeStore, e := openQueueCLIRunStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer closeStore()
		q, e := workerqueue.OpenExisting(store, atoms, nil, queueCLIConfig())
		if e != nil {
			t.Fatal(e)
		}
		pruned, e := q.PruneTerminal(ctx, time.Now(), 1)
		if e != nil || len(pruned) != 1 || pruned[0] != "exact" {
			t.Fatal(pruned, e)
		}
	}()
	before = snapshot()
	match(expected, workerqueue.JobIdentityMatch{}, al.Unavailable)
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("pruned probe changed durable bytes")
	}
}
