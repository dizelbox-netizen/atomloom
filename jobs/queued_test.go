package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
	"testing"
	"time"
)

func queuedFixture(t *testing.T, db al.Store, fn func(context.Context, al.Inputs) (any, error), attempts int) (*Runner, al.Compiler, al.Formula, Spec, []byte, string, workerqueue.Config) {
	t.Helper()
	_, c, f, spec := setup(t, db, fn)
	p, e := c.Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	wf := al.New("review", al.Ports{"count": al.Int, "slot": al.Int})
	wf.Outputs["count"] = al.Ref("inputs.count")
	wf.Outputs["slot"] = al.Ref("inputs.slot")
	w, e := c.Compile(wf)
	if e != nil {
		t.Fatal(e)
	}
	doc := w.Canonical()
	config := workerqueue.Config{Nodes: []string{"local-a", "local-b"}, Lease: time.Second, RetryDelay: time.Second}
	r, e := NewQueuedCompiled(db, p, spec, c.Atoms, config, doc, w.Hash(), attempts)
	if e != nil {
		t.Fatal(e)
	}
	return r, c, f, spec, doc, w.Hash(), config
}

func stateBytes(t *testing.T, db al.Store) []byte {
	t.Helper()
	var raw []byte
	if e := db.View(func(s al.State) error { var err error; raw, err = json.Marshal(s); return err }); e != nil {
		t.Fatal(e)
	}
	return raw
}
func assertPinnedQueued(t *testing.T, db al.Store, p *WorkerReceipt) {
	t.Helper()
	if p == nil {
		t.Fatal("missing worker admission")
	}
	if e := db.View(func(s al.State) error {
		got, e := workerqueue.MatchJobIdentity(s, p.Job, p.PlanSHA256, p.TaskSHA256)
		if e != nil || got.Status != workerqueue.Queued || got.Attempt != 0 {
			t.Fatalf("wrong committed admission %+v: %v", got, e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestQueuedTickAtomicAdmissionAndFailure(t *testing.T) {
	db := new(al.Memory)
	bad := false
	fn := func(ctx context.Context, in al.Inputs) (any, error) {
		if in["tick"] == int64(2) {
			return nil, al.Reject(al.Temporary)
		}
		if bad {
			return al.Inputs{"wrong": "shape"}, nil
		}
		return increment(ctx, in)
	}
	before := stateBytes(t, db)
	a, c, f, spec, doc, wp, cfg := queuedFixture(t, db, fn, 2)
	if !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal("constructor mutated state")
	}
	ctx := t.Context()
	first, ran, e := a.Tick(ctx, time.Unix(100, 0))
	if e != nil || !ran || first.Ticks != 1 {
		t.Fatal(first, ran, e)
	}
	assertPinnedQueued(t, db, first.Worker)
	checkpoint := stateBytes(t, db)
	p, e := c.Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	plain, e := NewCompiled(db, p, spec)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = plain.Tick(ctx, time.Unix(100, 0)); !al.Is(e, al.Conflict) {
		t.Fatal("ordinary binding accepted queued state", e)
	}
	other, e := NewQueuedCompiled(db, p, spec, c.Atoms, cfg, doc, wp, 3)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = other.Tick(ctx, time.Unix(100, 0)); !al.Is(e, al.Conflict) {
		t.Fatal("changed attempts accepted", e)
	}
	again, ran, e := a.Tick(ctx, time.Unix(100, 900000000))
	if e != nil || ran || again.Worker == nil || *again.Worker != *first.Worker || !bytes.Equal(checkpoint, stateBytes(t, db)) {
		t.Fatal("replay mutated or lost receipt", again, ran, e)
	}
	failed, ran, e := a.Tick(ctx, time.Unix(101, 0))
	if e != nil || !ran || failed.Failed != 1 || failed.Worker != nil || failed.Error != al.Temporary {
		t.Fatal(failed, ran, e)
	}
	assertPinnedQueued(t, db, first.Worker)
	settled := stateBytes(t, db)
	bad = true
	if _, ran, e = a.Tick(ctx, time.Unix(102, 0)); e == nil || ran || !bytes.Equal(settled, stateBytes(t, db)) {
		t.Fatal("invalid worker inputs partially committed", ran, e)
	}
	bad = false
	second, ran, e := a.Tick(ctx, time.Unix(102, 0))
	if e != nil || !ran || second.Worker == nil || second.Worker.Job == first.Worker.Job || second.Worker.TaskSHA256 == first.Worker.TaskSHA256 {
		t.Fatal(second, ran, e)
	}
	assertPinnedQueued(t, db, second.Worker)
}

func TestQueuedTickCollisionAndNoPartialAdmission(t *testing.T) {
	db := new(al.Memory)
	a, c, f, spec, doc, _, cfg := queuedFixture(t, db, increment, 2)
	p, e := c.Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	before := stateBytes(t, db)
	if _, e = NewQueuedCompiled(db, p, spec, c.Atoms, cfg, doc, "0000000000000000000000000000000000000000000000000000000000000000", 2); !al.Is(e, al.Version) || !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal("bad pin touched state", e)
	}
	q, e := workerqueue.New(db, c.Atoms, nil, cfg)
	if e != nil {
		t.Fatal(e)
	}
	id := a.workerID(Record{LastSlot: 100, Ticks: 1})
	if _, e = q.SubmitDocument(t.Context(), id, doc, al.Inputs{"count": int64(999), "slot": int64(100)}, 2); e != nil {
		t.Fatal(e)
	}
	full := stateBytes(t, db)
	if _, ran, e := a.Tick(t.Context(), time.Unix(100, 0)); !al.Is(e, al.Conflict) || ran || !bytes.Equal(full, stateBytes(t, db)) {
		t.Fatal("collision partially committed", ran, e)
	}
	if _, exists, e := a.Snapshot(); e != nil || exists {
		t.Fatal("schedule exists after conflict", exists, e)
	}
}

func TestQueuedTickStoreAbortRollsBackBoth(t *testing.T) {
	db := new(al.Memory)
	r, _, _, _, _, _, _ := queuedFixture(t, abortQueuedStore{db}, increment, 2)
	before := stateBytes(t, db)
	if _, ran, e := r.Tick(t.Context(), time.Unix(100, 0)); !al.Is(e, al.Temporary) || ran || !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal("transaction abort leaked state", ran, e)
	}
}

type abortQueuedStore struct{ al.Store }

func (w abortQueuedStore) Update(fn func(*al.State) error) error {
	return w.Store.Update(func(s *al.State) error {
		if e := fn(s); e != nil {
			return e
		}
		return al.Reject(al.Temporary)
	})
}

func TestQueuedTickFullAndForeignQueueAtomic(t *testing.T) {
	for _, full := range []bool{true, false} {
		db := new(al.Memory)
		a, c, _, _, doc, _, cfg := queuedFixture(t, db, increment, 2)
		if !full {
			cfg.RetryDelay = 2 * time.Second
		}
		q, e := workerqueue.New(db, c.Atoms, nil, cfg)
		if e != nil {
			t.Fatal(e)
		}
		if full {
			// Known queue capacity is 32 full jobs; a new slot cannot partially publish.
			for i := 0; i < 32; i++ {
				id := string([]byte{'j', byte('a' + i/26), byte('a' + i%26)})
				if _, e = q.SubmitDocument(t.Context(), id, doc, al.Inputs{"count": int64(i), "slot": int64(i)}, 2); e != nil {
					t.Fatal(e)
				}
			}
		}
		before := stateBytes(t, db)
		want := al.Conflict
		if full {
			want = al.Limit
		}
		if _, ran, e := a.Tick(t.Context(), time.Unix(100, 0)); !al.Is(e, want) || ran || !bytes.Equal(before, stateBytes(t, db)) {
			t.Fatal("queue rejection changed committed schedule or queue", full, ran, e)
		}
		if _, ok, e := a.Snapshot(); e != nil || ok {
			t.Fatal("schedule exists after rejection", ok, e)
		}
	}
}

func TestQueuedTickRejectsCorruptQueue(t *testing.T) {
	const manifest = "workerqueue/v1"
	const jobsPrefix = manifest + "/job/"
	const retiredPrefix = manifest + "/retired/"
	mutate := func(s *al.State, key string, fn func(map[string]any)) {
		var obj map[string]any
		if e := json.Unmarshal(s.Data[key], &obj); e != nil {
			panic(e)
		}
		fn(obj)
		raw, e := json.Marshal(obj)
		if e != nil {
			panic(e)
		}
		s.Data[key] = raw
	}
	cases := map[string]func(*al.State, string){
		"missing active": func(s *al.State, id string) { delete(s.Data, jobsPrefix+id) },
		"duplicate active": func(s *al.State, id string) {
			mutate(s, manifest, func(m map[string]any) { m["IDs"] = []string{id, id} })
		},
		"orphan active":  func(s *al.State, id string) { s.Data[jobsPrefix+"orphan"] = s.Data[jobsPrefix+id] },
		"orphan retired": func(s *al.State, id string) { s.Data[retiredPrefix+"orphan"] = json.RawMessage("true") },
		"active also retired": func(s *al.State, id string) {
			s.Data[retiredPrefix+id] = json.RawMessage("true")
			mutate(s, manifest, func(m map[string]any) { m["retired"] = 1 })
		},
		"retired count": func(s *al.State, id string) { mutate(s, manifest, func(m map[string]any) { m["retired"] = 1 }) },
		"invalid retired marker": func(s *al.State, id string) {
			s.Data[retiredPrefix+"orphan"] = json.RawMessage("false")
			mutate(s, manifest, func(m map[string]any) { m["retired"] = 1 })
		},
		"unknown namespace": func(s *al.State, id string) { s.Data[manifest+"/unknown"] = json.RawMessage("true") },
		"malformed attempt": func(s *al.State, id string) { mutate(s, jobsPrefix+id, func(m map[string]any) { m["Attempt"] = 999 }) },
		"broken seal": func(s *al.State, id string) {
			mutate(s, jobsPrefix+id, func(m map[string]any) {
				m["TaskHash"] = "0000000000000000000000000000000000000000000000000000000000000000"
			})
		},
	}
	for name, damage := range cases {
		t.Run(name, func(t *testing.T) {
			db := new(al.Memory)
			a, _, _, _, _, _, _ := queuedFixture(t, db, increment, 2)
			first, ran, e := a.Tick(t.Context(), time.Unix(100, 0))
			if e != nil || !ran || first.Worker == nil {
				t.Fatal(first, ran, e)
			}
			if e = db.Update(func(s *al.State) error { damage(s, first.Worker.Job); return nil }); e != nil {
				t.Fatal(e)
			}
			before := stateBytes(t, db)
			if _, ran, e = a.Tick(t.Context(), time.Unix(101, 0)); !al.Is(e, al.Conflict) || ran || !bytes.Equal(before, stateBytes(t, db)) {
				t.Fatal("corrupt queue advanced or changed", ran, e)
			}
			old, ok, e := a.Snapshot()
			if e != nil || !ok || old.Ticks != 1 {
				t.Fatal(old, ok, e)
			}
		})
	}
}

func TestQueuedTickCompetingRunnersAndCancellation(t *testing.T) {
	db := new(al.Memory)
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	fn := func(ctx context.Context, in al.Inputs) (any, error) {
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return increment(ctx, in)
	}
	a, _, _, _, _, _, _ := queuedFixture(t, db, fn, 2)
	b, _, _, _, _, _, _ := queuedFixture(t, db, fn, 2)
	type result struct {
		record Record
		ran    bool
		err    error
	}
	out := make(chan result, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for _, runner := range []*Runner{a, b} {
		go func(r *Runner) { v, ran, e := r.Tick(ctx, time.Unix(100, 0)); out <- result{v, ran, e} }(runner)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("both computations did not enter")
		}
	}
	close(release)
	winners, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		select {
		case x := <-out:
			if x.err == nil && x.ran {
				winners++
				assertPinnedQueued(t, db, x.record.Worker)
			} else if al.Is(x.err, al.Conflict) && !x.ran {
				conflicts++
			} else {
				t.Fatal(x)
			}
		case <-ctx.Done():
			t.Fatal("contention timeout")
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatal(winners, conflicts)
	}
	diag, e := workerqueue.Inspect(db)
	if e != nil || diag.Retained != 1 {
		t.Fatal(diag, e)
	}
	canceled, stop := context.WithCancel(t.Context())
	stop()
	before := stateBytes(t, db)
	if _, ran, e := a.Tick(canceled, time.Unix(101, 0)); e == nil || ran || !bytes.Equal(before, stateBytes(t, db)) {
		t.Fatal("canceled tick changed state", ran, e)
	}
}
