//go:build darwin || linux || freebsd

package jobs

import (
	"bytes"
	"context"
	"errors"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type serviceExitStore struct {
	al.Store
	mode string
}

func (s serviceExitStore) Update(fn func(*al.State) error) error {
	if s.mode == "before" {
		return s.Store.Update(func(st *al.State) error {
			if e := fn(st); e != nil {
				return e
			}
			os.Exit(76)
			return nil
		})
	}
	e := s.Store.Update(fn)
	if e == nil {
		os.Exit(77)
	}
	return e
}

const serviceProcDir = "ATOMLOOM_TEST_SERVICE_DIR"
const serviceProcMode = "ATOMLOOM_TEST_SERVICE_MODE"

func TestWorkerServiceAtomicJournalProcessExit(t *testing.T) {
	open := func(t *testing.T, db al.Store) (*WorkerService, error) {
		_, c, f, spec, doc, wp, cfg := queuedFixture(t, db, increment, 2)
		p, e := c.Compile(f)
		if e != nil {
			return nil, e
		}
		return OpenWorkerService(t.Context(), db, p, spec, c.Atoms, cfg, doc, wp, 2, "local-a", 2, &serviceClock{time.Unix(100, 0)})
	}
	if dir := os.Getenv(serviceProcDir); dir != "" {
		db, e := al.OpenExistingFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		w, e := open(t, serviceExitStore{db, os.Getenv(serviceProcMode)})
		if e != nil {
			t.Fatal(e)
		}
		_, _, e = w.Advance(t.Context(), func(context.Context, process.Work) (process.WorkResult, error) {
			t.Fatal("child should stop inside admission")
			return process.WorkResult{}, nil
		})
		t.Fatal("did not exit", e)
	}
	dir := filepath.Join(t.TempDir(), "private")
	db, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = open(t, db); e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	before, e := os.ReadFile(filepath.Join(dir, "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	run := func(mode string, want int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestWorkerServiceAtomicJournalProcessExit$")
		cmd.Env = append(os.Environ(), serviceProcDir+"="+dir, serviceProcMode+"="+mode)
		out, e := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(e, &exit) || exit.ExitCode() != want {
			t.Fatalf("%s exit %v %s", mode, e, out)
		}
	}
	run("before", 76)
	after, e := os.ReadFile(filepath.Join(dir, "state.json"))
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("partial precommit write", e)
	}
	run("after", 77)
	db, e = al.OpenExistingFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	w, e := open(t, db)
	if e != nil {
		t.Fatal(e)
	}
	v, e := w.store.snapshot()
	if e != nil || v.record.Ticks != 1 || len(v.marker.Admissions) != 1 || len(v.status) != 1 {
		t.Fatal(v, e)
	}
	assertPinnedQueued(t, db, v.record.Worker)
	// Resume same pinned job in a new owner process (this test parent).
	_, _, e = w.Advance(t.Context(), func(ctx context.Context, x process.Work) (process.WorkResult, error) {
		return process.WorkResult{Binding: x.Binding, PlanHash: x.PlanHash, Outputs: x.Inputs}, nil
	})
	if e != nil {
		t.Fatal(e)
	}
	v, e = w.store.snapshot()
	if e != nil || v.record.Ticks != 1 || v.status[0].Status != "succeeded" || v.status[0].Attempt != 1 {
		t.Fatal(v, e)
	}
}
