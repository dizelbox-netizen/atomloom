//go:build darwin || linux || freebsd

package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const queuedTestDir = "ATOMLOOM_TEST_ATOMIC_SCHEDULE_WORKER_DIR"
const queuedTestMode = "ATOMLOOM_TEST_ATOMIC_SCHEDULE_WORKER_MODE"

type exitBeforeQueuedCommit struct{ al.Store }

func (w exitBeforeQueuedCommit) Update(fn func(*al.State) error) error {
	return w.Store.Update(func(s *al.State) error {
		if e := fn(s); e != nil {
			return e
		}
		os.Exit(76)
		return nil
	})
}

func TestQueuedTickCrashReopenAndIndependentWorker(t *testing.T) {
	if dir := os.Getenv(queuedTestDir); dir != "" {
		db, e := al.OpenFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		switch os.Getenv(queuedTestMode) {
		case "before":
			r, _, _, _, _, _, _ := queuedFixture(t, exitBeforeQueuedCommit{db}, increment, 2)
			if _, _, e = r.Tick(t.Context(), time.Unix(100, 0)); e != nil {
				t.Fatal(e)
			}
			t.Fatal("before-commit child returned")
		case "after":
			r, _, _, _, _, _, _ := queuedFixture(t, exitAfterScheduleCommit{db}, increment, 2)
			if _, _, e = r.Tick(t.Context(), time.Unix(100, 0)); e != nil {
				t.Fatal(e)
			}
			t.Fatal("after-commit child returned")
		case "worker":
			_, c, _, _, _, _, cfg := queuedFixture(t, db, increment, 2)
			q, e := workerqueue.OpenExisting(db, c.Atoms, nil, cfg)
			if e != nil {
				t.Fatal(e)
			}
			a, ok, e := q.Claim(t.Context(), "local-a")
			if e != nil || !ok {
				t.Fatal(ok, e)
			}
			p, e := c.CompileJSON(a.Formula)
			if e != nil {
				t.Fatal(e)
			}
			v, e := al.Decode(a.Inputs)
			if e != nil {
				t.Fatal(e)
			}
			out, e := p.Execute(t.Context(), v.(al.Inputs), al.Limits{})
			if e != nil {
				t.Fatal(e)
			}
			raw, e := json.Marshal(out)
			if e != nil {
				t.Fatal(e)
			}
			done, e := q.Finish(t.Context(), "local-a", a.Job, workerqueue.Completion{Token: a.Token, PlanHash: a.PlanHash, TaskHash: a.TaskHash, Attempt: a.Attempt, Outputs: raw})
			if e != nil || done.Status != workerqueue.Succeeded {
				t.Fatal(done, e)
			}
		default:
			t.Fatal("invalid test child")
		}
		return
	}
	dir := filepath.Join(t.TempDir(), "private")
	run := func(mode string, want int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestQueuedTickCrashReopenAndIndependentWorker$")
		cmd.Env = append(os.Environ(), queuedTestDir+"="+dir, queuedTestMode+"="+mode)
		raw, e := cmd.CombinedOutput()
		if want == 0 {
			if e != nil {
				t.Fatalf("child %s: %v %s", mode, e, raw)
			}
			return
		}
		var x *exec.ExitError
		if !errors.As(e, &x) || x.ExitCode() != want {
			t.Fatalf("child %s did not exit at boundary: %v %s", mode, e, raw)
		}
	}
	run("before", 76)
	// A genuine process exit inside the Store.Update callback must publish neither record.
	db, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	a, c, _, _, _, _, cfg := queuedFixture(t, db, increment, 2)
	if _, ok, e := a.Snapshot(); e != nil || ok {
		t.Fatal("pre-commit exit published schedule", ok, e)
	}
	if _, e = workerqueue.OpenExisting(db, c.Atoms, nil, cfg); !al.Is(e, al.Unavailable) {
		t.Fatal("pre-commit exit initialized queue", e)
	}
	db.Close()
	run("after", 77)
	committed, e := os.ReadFile(filepath.Join(dir, "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	db, e = al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	a, _, _, _, _, _, _ = queuedFixture(t, db, increment, 2)
	first, ok, e := a.Snapshot()
	if e != nil || !ok || first.Ticks != 1 {
		t.Fatal(first, ok, e)
	}
	assertPinnedQueued(t, db, first.Worker)
	old, ran, e := a.Tick(t.Context(), time.Unix(100, 500000000))
	if e != nil || ran || old.Worker == nil || *old.Worker != *first.Worker {
		t.Fatal("replay duplicated slot", old, ran, e)
	}
	after, e := os.ReadFile(filepath.Join(dir, "state.json"))
	if e != nil || !bytes.Equal(committed, after) {
		t.Fatal("replay wrote state", e)
	}
	db.Close()
	run("worker", 0)
	db, e = al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	a, c, _, _, _, _, cfg = queuedFixture(t, db, increment, 2)
	if e = db.View(func(s al.State) error {
		out, e := workerqueue.InspectPinnedResult(s, first.Worker.Job, first.Worker.PlanSHA256, first.Worker.TaskSHA256)
		if e != nil || out.Attempt != 1 || out.Result["count"] != int64(1) || out.Result["slot"] != int64(100) {
			t.Fatalf("wrong independent result %+v %v", out, e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	q, e := workerqueue.OpenExisting(db, c.Atoms, nil, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok, e = q.Claim(t.Context(), "local-b"); e != nil || ok {
		t.Fatal("settled job repeated", ok, e)
	}
	next, ran, e := a.Tick(t.Context(), time.Unix(101, 0))
	if e != nil || !ran || next.Worker == nil || next.Worker.Job == first.Worker.Job {
		t.Fatal("new slot absent or reused", next, ran, e)
	}
	assertPinnedQueued(t, db, next.Worker)
}
