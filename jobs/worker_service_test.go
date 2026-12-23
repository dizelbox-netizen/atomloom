package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

type serviceClock struct{ now time.Time }

func (c *serviceClock) Now() time.Time                                   { return c.now }
func (c *serviceClock) Sleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }

func TestWorkerServiceLifecycle(t *testing.T) {
	db := new(al.Memory)
	clock := &serviceClock{time.Unix(100, 0)}
	_, c, f, spec, doc, wp, cfg := queuedFixture(t, db, func(ctx context.Context, in al.Inputs) (any, error) {
		if in["tick"] == int64(2) {
			return nil, al.Reject(al.Temporary)
		}
		return al.Inputs{"count": int64(math.MaxInt64), "slot": in["scheduled_at"]}, nil
	}, 2)
	p, e := c.Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	open := func(spec Spec, target int64) (*WorkerService, error) {
		return OpenWorkerService(t.Context(), db, p, spec, c.Atoms, cfg, doc, wp, 2, "local-a", target, clock)
	}
	w, e := open(spec, 3)
	if e != nil {
		t.Fatal(e)
	}
	executions := 0
	worker := func(ctx context.Context, x process.Work) (process.WorkResult, error) {
		executions++
		return process.WorkResult{Binding: x.Binding, PlanHash: x.PlanHash, Outputs: bytes.Clone(x.Inputs)}, nil
	}
	advance := func(w *WorkerService, fn process.WorkerExecutor) (*WorkerServiceReport, time.Duration) {
		t.Helper()
		r, d, e := w.Advance(t.Context(), fn)
		if e != nil {
			t.Fatal(e)
		}
		return r, d
	}
	advance(w, worker) // admission only
	v, e := w.store.snapshot()
	if e != nil || v.record.Ticks != 1 || len(v.marker.Admissions) != 1 || executions != 0 {
		t.Fatal(v, e)
	}
	first := v.marker.Admissions[0]
	assertPinnedQueued(t, db, v.record.Worker)
	// Cancellation in an owned computation leaves a committed lease, not a result.
	ctx, cancel := context.WithCancel(t.Context())
	_, _, e = w.Advance(ctx, func(ctx context.Context, x process.Work) (process.WorkResult, error) {
		cancel()
		return process.WorkResult{}, ctx.Err()
	})
	if !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	v, e = w.store.snapshot()
	if e != nil || v.status[0].Status != workerqueue.Running || v.status[0].Attempt != 1 {
		t.Fatal(v, e)
	}
	before := stateBytes(t, db)
	changed := spec
	changed.Config = al.Inputs{"bad": true}
	if _, e = open(changed, 3); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e = open(spec, 4); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal("binding refusal mutated store")
	}
	w, e = open(spec, 3)
	if e != nil {
		t.Fatal(e)
	}
	r, d := advance(w, worker)
	if r != nil || d <= 0 || executions != 0 || !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal("active lease reused", r, d)
	}
	clock.now = clock.now.Add(time.Second)
	advance(w, worker) // exact reclaim and finish, no new slot yet
	v, e = w.store.snapshot()
	if e != nil || v.status[0].Status != workerqueue.Succeeded || v.status[0].Attempt != 2 || v.record.Ticks != 1 {
		t.Fatal(v, e)
	}
	if e = db.View(func(st al.State) error {
		res, e := workerqueue.InspectPinnedResult(st, first.Pin.Job, first.Pin.PlanSHA256, first.Pin.TaskSHA256)
		if e != nil || res.Result["count"] != int64(math.MaxInt64) {
			t.Fatal(res, e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	advance(w, worker) // failed schedule slot, no job
	v, e = w.store.snapshot()
	if e != nil || v.record.Ticks != 2 || v.record.Failed != 1 || len(v.status) != 1 {
		t.Fatal(v, e)
	}
	clock.now = clock.now.Add(time.Second)
	advance(w, worker) // third admission
	advance(w, func(context.Context, process.Work) (process.WorkResult, error) {
		return process.WorkResult{}, al.Reject(al.Invalid)
	})
	r, d = advance(w, worker)
	if r == nil || d != 0 || r.Ticks != 3 || r.Admitted != 2 || r.Failed != 1 || r.WorkerSucceeded != 1 || r.WorkerRejected != 1 || executions != 1 {
		t.Fatal(r, d, executions)
	}
	before = stateBytes(t, db)
	w, e = open(spec, 3)
	if e != nil {
		t.Fatal(e)
	}
	r2, d := advance(w, worker)
	if r2 == nil || *r2 != *r || d != 0 || !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal("terminal replay mutated", r2, d)
	}
}

func TestWorkerServiceRefusesForeignStoreAndJournal(t *testing.T) {
	db := new(al.Memory)
	clock := &serviceClock{time.Unix(100, 0)}
	_, c, f, spec, doc, wp, cfg := queuedFixture(t, db, increment, 2)
	p, e := c.Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	open := func() (*WorkerService, error) {
		return OpenWorkerService(t.Context(), db, p, spec, c.Atoms, cfg, doc, wp, 2, "local-a", 2, clock)
	}
	w, e := open()
	if e != nil {
		t.Fatal(e)
	}
	no := func(context.Context, process.Work) (process.WorkResult, error) {
		t.Fatal("unexpected execution")
		return process.WorkResult{}, nil
	}
	if _, _, e = w.Advance(t.Context(), no); e != nil {
		t.Fatal(e)
	}
	// Deliberately contaminate the dedicated Store from an independent queue.
	q, e := workerqueue.OpenExisting(db, c.Atoms, clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = q.SubmitDocument(t.Context(), "foreign", doc, al.Inputs{"count": int64(1), "slot": int64(1)}, 2); e != nil {
		t.Fatal(e)
	}
	before := stateBytes(t, db)
	if _, _, e = w.Advance(t.Context(), no); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e = open(); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal("foreign queue mutated")
	}
	other := new(al.Memory)
	if e = other.Update(func(st *al.State) error { st.Data["unknown"] = json.RawMessage("true"); return nil }); e != nil {
		t.Fatal(e)
	}
	before = stateBytes(t, other)
	if _, e = OpenWorkerService(t.Context(), other, p, spec, c.Atoms, cfg, doc, wp, 2, "local-a", 2, clock); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if !bytes.Equal(before, stateBytes(t, other)) {
		t.Fatal("foreign store mutated")
	}
}
