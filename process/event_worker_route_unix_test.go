//go:build darwin || linux || freebsd

package process_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const ewKillDir = "ATOMLOOM_TEST_EVENT_WORKER_ATOMIC_DIR"
const ewKillPhase = "ATOMLOOM_TEST_EVENT_WORKER_ATOMIC_PHASE"

type ewKillCommit struct {
	al.Store
	before bool
}

func ewKillSelf() {
	if e := syscall.Kill(os.Getpid(), syscall.SIGKILL); e != nil {
		panic(e)
	}
	select {}
}
func (s ewKillCommit) Update(fn func(*al.State) error) error {
	if s.before {
		return s.Store.Update(func(x *al.State) error {
			if e := fn(x); e != nil {
				return e
			}
			ewKillSelf()
			return nil
		})
	}
	e := s.Store.Update(fn)
	if e == nil {
		ewKillSelf()
	}
	return e
}
func TestAtomicEventWorkerRouteKillAndReopen(t *testing.T) {
	if dir := os.Getenv(ewKillDir); dir != "" {
		clock := &ewClock{ewTime}
		db, e := al.OpenExistingFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		phase := os.Getenv(ewKillPhase)
		switch phase {
		case "before", "after":
			r, _, _, _ := ewRoute(t, ewKillCommit{db, phase == "before"}, clock, ewConfig(), 2)
			x, e := r.Get(ewID)
			if e != nil || x.Status != process.EventWorkerAccepted {
				t.Fatal(x, e)
			}
			if _, _, e = r.Advance(t.Context(), x.ID, x.Revision, x.EventSHA256); e != nil {
				t.Fatal(e)
			}
			t.Fatal("commit-boundary process did not die")
		case "worker":
			r, atoms, _, _ := ewRoute(t, db, clock, ewConfig(), 2)
			x, e := r.Get(ewID)
			if e != nil || x.Status != process.EventWorkerAdmitted {
				t.Fatal(x, e)
			}
			ewRunWorker(t, db, clock, atoms, x)
		default:
			t.Fatal("invalid child mode")
		}
		return
	}
	dir := filepath.Join(t.TempDir(), "owned")
	db, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	clock := &ewClock{ewTime}
	r, _, _, _ := ewRoute(t, db, clock, ewConfig(), 2)
	x := ewSignal(t, r, ewArm(t, r, ewID))
	before := ewBytes(t, db)
	ewQueueAbsent(t, db)
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	run := func(phase string, kill bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestAtomicEventWorkerRouteKillAndReopen$")
		cmd.Env = append(os.Environ(), ewKillDir+"="+dir, ewKillPhase+"="+phase)
		raw, e := cmd.CombinedOutput()
		if kill {
			var exit *exec.ExitError
			if ctx.Err() != nil || !errors.As(e, &exit) {
				t.Fatalf("child %s not killed: %v %s", phase, e, raw)
			}
			st, ok := exit.Sys().(syscall.WaitStatus)
			if !ok || !st.Signaled() || st.Signal() != syscall.SIGKILL {
				t.Fatalf("child %s wrong exit: %v %s", phase, e, raw)
			}
		} else if e != nil {
			t.Fatalf("child %s: %v %s", phase, e, raw)
		}
	}
	run("before", true)
	db, e = al.OpenExistingFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(before, ewBytes(t, db)) {
		t.Fatal("pre-save kill published partial state")
	}
	ewQueueAbsent(t, db)
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	run("after", true)
	db, e = al.OpenExistingFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	r, _, _, _ = ewRoute(t, db, clock, ewConfig(), 2)
	y, e := r.Get(x.ID)
	if e != nil {
		t.Fatal(e)
	}
	ewAssertAdmitted(t, db, y)
	both := ewBytes(t, db)
	z, ok, e := r.Advance(t.Context(), x.ID, x.Revision, x.EventSHA256)
	if e != nil || ok || !bytes.Equal(ewJSON(t, z), ewJSON(t, y)) || !bytes.Equal(both, ewBytes(t, db)) {
		t.Fatal("post-save replay wrote", z, ok, e)
	}
	if _, ok, e = r.Signal(x.ID, 1, ewFile(t, "event.json")); e != nil || ok || !bytes.Equal(both, ewBytes(t, db)) {
		t.Fatal("post-save event replay wrote", ok, e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	// The independent process runs only the exact claimed Worker job after the
	// admission proof. Neither ingress nor Advance invoked the Worker.
	run("worker", false)
	db, e = al.OpenExistingFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = db.View(func(s al.State) error {
		v, e := workerqueue.MatchJobIdentity(s, y.Admission.Job, y.Admission.PlanSHA256, y.Admission.TaskSHA256)
		if e != nil || v.Status != workerqueue.Succeeded || v.Attempt != 1 {
			t.Fatal(v, e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	r, _, _, _ = ewRoute(t, db, clock, ewConfig(), 2)
	settled := ewBytes(t, db)
	if _, ok, e = r.Advance(t.Context(), x.ID, 0, x.EventSHA256); e != nil || ok || !bytes.Equal(settled, ewBytes(t, db)) {
		t.Fatal(ok, e)
	}
}
