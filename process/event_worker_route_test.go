package process_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const ewSource = "urn:example:synthetic-review"
const ewKind = "example.review.v1"
const ewID = "route-one"

var ewTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type ewClock struct{ now time.Time }

func (c *ewClock) Now() time.Time                                   { return c.now }
func (c *ewClock) Sleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }
func ewConfig() workerqueue.Config {
	return workerqueue.Config{Nodes: []string{"local-a", "local-b"}, Lease: time.Second, RetryDelay: time.Second}
}
func ewFile(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile(filepath.Join("..", "examples", "event-worker-atomic", name))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func ewJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func ewObject(t *testing.T, b []byte) al.Inputs {
	t.Helper()
	v, e := al.Decode(b)
	if e != nil {
		t.Fatal(e)
	}
	o, ok := v.(al.Inputs)
	if !ok {
		t.Fatal("object required")
	}
	return o
}
func ewBytes(t *testing.T, s al.Store) []byte {
	t.Helper()
	var b []byte
	if e := s.View(func(x al.State) error { b = ewJSON(t, x); return nil }); e != nil {
		t.Fatal(e)
	}
	return b
}
func ewPlan(t *testing.T, atoms al.Snapshot, name string) *al.Plan {
	t.Helper()
	p, e := textdsl.CompileWorkflowDocument(ewFile(t, name), al.Compiler{Atoms: atoms})
	if e != nil || p.RequirePure() != nil {
		t.Fatal(e)
	}
	return p
}
func ewRoute(t *testing.T, s al.Store, c *ewClock, cfg workerqueue.Config, attempts int) (*process.EventWorkerRoute, al.Snapshot, *al.Plan, *al.Plan) {
	t.Helper()
	atoms := std.Registry().Snapshot()
	p, w := ewPlan(t, atoms, "event.loom"), ewPlan(t, atoms, "worker.loom")
	ed, e := p.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	wd, e := w.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	r, e := process.NewEventWorkerRoute(s, c, atoms, ed, p.Hash(), cfg, wd, w.Hash(), attempts)
	if e != nil {
		t.Fatal(e)
	}
	return r, atoms, p, w
}
func ewArm(t *testing.T, r *process.EventWorkerRoute, id string) process.EventWorkerRecord {
	t.Helper()
	x, e := r.Arm(id, ewSource, ewKind, ewTime.Add(-time.Minute), ewTime.Add(time.Minute))
	if e != nil || x.Status != process.EventWorkerArmed || x.Revision != 1 {
		t.Fatal(x, e)
	}
	return x
}
func ewSignal(t *testing.T, r *process.EventWorkerRoute, a process.EventWorkerRecord) process.EventWorkerRecord {
	t.Helper()
	x, b, e := r.Signal(a.ID, a.Revision, ewFile(t, "event.json"))
	if e != nil || !b || x.Status != process.EventWorkerAccepted || x.Revision != 2 || x.Admission != nil {
		t.Fatal(x, b, e)
	}
	return x
}
func ewExpectedJob(t *testing.T, x process.EventWorkerRecord) string {
	t.Helper()
	b := ewJSON(t, []any{"atomloom/event-worker-queue/job/v1", x.Binding, x.ID, x.Source, x.Type, x.NotBefore.UTC().Format(time.RFC3339Nano), x.Deadline.UTC().Format(time.RFC3339Nano), x.EventID, x.EventSHA256})
	return "e" + fmt.Sprintf("%x", sha256.Sum256(b))[:63]
}
func ewQueueAbsent(t *testing.T, s al.Store) {
	t.Helper()
	if e := s.View(func(x al.State) error {
		if _, ok := x.Data["workerqueue/v1"]; ok {
			t.Fatal("unexpected queue initialization")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func ewAssertAdmitted(t *testing.T, s al.Store, x process.EventWorkerRecord) {
	t.Helper()
	if x.Status != process.EventWorkerAdmitted || x.Revision != 3 || x.Admission == nil || len(x.Envelope) != 0 || x.Admission.Job != ewExpectedJob(t, x) || !bytes.Equal(x.Result, ewJSON(t, ewObject(t, ewFile(t, "expected-worker-input.json")))) {
		t.Fatal("wrong admission", x)
	}
	if e := s.View(func(s al.State) error {
		v, e := workerqueue.MatchJobIdentity(s, x.Admission.Job, x.Admission.PlanSHA256, x.Admission.TaskSHA256)
		if e != nil || v.Status != workerqueue.Queued || v.Attempt != 0 {
			t.Fatal(v, e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func ewRunWorker(t *testing.T, s al.Store, c *ewClock, atoms al.Snapshot, x process.EventWorkerRecord) {
	t.Helper()
	q, e := workerqueue.OpenExisting(s, atoms, c, ewConfig())
	if e != nil {
		t.Fatal(e)
	}
	a, ok, e := q.ClaimPinned(t.Context(), "local-a", workerqueue.JobPin{Job: x.Admission.Job, PlanSHA256: x.Admission.PlanSHA256, TaskSHA256: x.Admission.TaskSHA256})
	if e != nil || !ok || a.Job != x.Admission.Job || a.PlanHash != x.Admission.PlanSHA256 || a.TaskHash != x.Admission.TaskSHA256 {
		t.Fatal(a, ok, e)
	}
	p, e := (al.Compiler{Atoms: atoms}).CompileJSON(a.Formula)
	if e != nil {
		t.Fatal(e)
	}
	out, e := p.Execute(t.Context(), ewObject(t, a.Inputs), al.Limits{})
	if e != nil || !bytes.Equal(ewJSON(t, out), ewJSON(t, ewObject(t, ewFile(t, "expected-worker-output.json")))) {
		t.Fatal(out, e)
	}
	done, e := q.Finish(t.Context(), "local-a", a.Job, workerqueue.Completion{Token: a.Token, PlanHash: a.PlanHash, TaskHash: a.TaskHash, Attempt: a.Attempt, Outputs: ewJSON(t, out)})
	if e != nil || done.Status != workerqueue.Succeeded {
		t.Fatal(done, e)
	}
}

func TestAtomicEventWorkerRouteLifecycle(t *testing.T) {
	db := new(al.Memory)
	clock := &ewClock{ewTime}
	before := ewBytes(t, db)
	r, atoms, _, worker := ewRoute(t, db, clock, ewConfig(), 2)
	if !bytes.Equal(before, ewBytes(t, db)) {
		t.Fatal("constructor wrote state")
	}
	a := ewArm(t, r, ewID)
	ewQueueAbsent(t, db)
	initial := ewBytes(t, db)
	if _, _, e := r.Advance(t.Context(), a.ID, a.Revision, fmt.Sprintf("%064x", 0)); e == nil || !bytes.Equal(initial, ewBytes(t, db)) {
		t.Fatal("armed advance changed state", e)
	}
	x := ewSignal(t, r, a)
	ewQueueAbsent(t, db)
	accepted := ewBytes(t, db)
	if x.EventSHA256 == "" || len(x.Envelope) == 0 {
		t.Fatal("missing event pin")
	}
	// Canonically equivalent time offset, input object order and whitespace replay.
	obj := ewObject(t, ewFile(t, "event.json"))
	obj["time"] = "2026-01-01T03:00:00+03:00"
	y, b, e := r.Signal(a.ID, 0, ewJSON(t, obj))
	if e != nil || b || y.EventSHA256 != x.EventSHA256 || !bytes.Equal(accepted, ewBytes(t, db)) {
		t.Fatal("not read-only exact signal replay", y, b, e)
	}
	obj["id"] = "different"
	if _, _, e = r.Signal(a.ID, x.Revision, ewJSON(t, obj)); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	obj["id"] = x.EventID
	obj["data"].(al.Inputs)["observations"].([]any)[0].(al.Inputs)["label"] = "other"
	if _, _, e = r.Signal(a.ID, x.Revision, ewJSON(t, obj)); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	different, _, _, _ := ewRoute(t, db, clock, ewConfig(), 3)
	if _, _, e = different.Advance(t.Context(), a.ID, x.Revision, x.EventSHA256); !al.Is(e, al.Version) {
		t.Fatal(e)
	}
	if _, _, e = r.Advance(t.Context(), a.ID, 1, x.EventSHA256); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, e = r.Advance(ctx, a.ID, x.Revision, x.EventSHA256); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	if !bytes.Equal(accepted, ewBytes(t, db)) {
		t.Fatal("refusal mutated accepted state")
	}
	// Accepted before deadline may execute explicitly later; never auto-start.
	clock.now = ewTime.Add(time.Hour)
	y, ok, e := r.Advance(t.Context(), a.ID, x.Revision, x.EventSHA256)
	if e != nil || !ok || y.Admission.PlanSHA256 != worker.Hash() {
		t.Fatal(y, ok, e)
	}
	ewAssertAdmitted(t, db, y)
	committed := ewBytes(t, db)
	z, b, e := r.Advance(t.Context(), a.ID, 0, x.EventSHA256)
	if e != nil || b || !bytes.Equal(ewJSON(t, y), ewJSON(t, z)) {
		t.Fatal(z, b, e)
	}
	if z, b, e = r.Signal(a.ID, 1, ewFile(t, "event.json")); e != nil || b || z.Status != process.EventWorkerAdmitted {
		t.Fatal(z, b, e)
	}
	if _, e = r.Cancel(a.ID, y.Revision); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if !bytes.Equal(committed, ewBytes(t, db)) {
		t.Fatal("admission replay/cancel wrote state")
	}
	// Separate explicitly requested Worker claim and completion.
	ewRunWorker(t, db, clock, atoms, y)
	q, e := workerqueue.OpenExisting(db, atoms, clock, ewConfig())
	if e != nil {
		t.Fatal(e)
	}
	if ids, e := q.PruneTerminal(t.Context(), clock.now, 1); e != nil || len(ids) != 1 || ids[0] != y.Admission.Job {
		t.Fatal(ids, e)
	}
	retired := ewBytes(t, db)
	if z, b, e = r.Advance(t.Context(), a.ID, 0, x.EventSHA256); e != nil || b || z.Admission == nil || *z.Admission != *y.Admission || !bytes.Equal(retired, ewBytes(t, db)) {
		t.Fatal("historical admission replay changed retired queue", z, b, e)
	}
}

func TestAtomicEventWorkerRouteGuardAndCancel(t *testing.T) {
	db := new(al.Memory)
	clock := &ewClock{ewTime}
	r, atoms, p, w := ewRoute(t, db, clock, ewConfig(), 2)
	a := ewArm(t, r, ewID)
	start := ewBytes(t, db)
	for _, change := range []func(al.Inputs){func(v al.Inputs) { v["source"] = "urn:example:wrong" }, func(v al.Inputs) { v["type"] = "wrong" }, func(v al.Inputs) { v["time"] = "2026-01-01T00:01:01Z" }, func(v al.Inputs) { v["time"] = "2025-12-31T23:58:59Z" }, func(v al.Inputs) { v["data"] = al.Inputs{} }, func(v al.Inputs) { v["extension"] = "ignored?" }} {
		v := ewObject(t, ewFile(t, "event.json"))
		change(v)
		if _, _, e := r.Signal(a.ID, a.Revision, ewJSON(t, v)); e == nil {
			t.Fatal("accepted invalid envelope")
		}
	}
	if _, _, e := r.Signal(a.ID, 2, ewFile(t, "event.json")); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	clock.now = ewTime.Add(time.Minute)
	if _, _, e := r.Signal(a.ID, a.Revision, ewFile(t, "event.json")); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if !bytes.Equal(start, ewBytes(t, db)) {
		t.Fatal("invalid signal wrote")
	}
	clock.now = ewTime
	x := ewSignal(t, r, a)
	y, e := r.Cancel(a.ID, x.Revision)
	if e != nil || y.Status != process.EventWorkerCanceled || len(y.Envelope) != 0 {
		t.Fatal(y, e)
	}
	canceled := ewBytes(t, db)
	if _, _, e = r.Advance(t.Context(), a.ID, x.Revision, x.EventSHA256); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, ok, e := r.Signal(a.ID, 1, ewFile(t, "event.json")); e != nil || ok {
		t.Fatal(ok, e)
	}
	if !bytes.Equal(canceled, ewBytes(t, db)) {
		t.Fatal("canceled replay wrote")
	}
	ewQueueAbsent(t, db)
	ed, _ := p.PortableJSON()
	wd, _ := w.PortableJSON()
	for _, pin := range []string{"", fmt.Sprintf("%064x", 0)} {
		if _, e := process.NewEventWorkerRoute(db, clock, atoms, ed, pin, ewConfig(), wd, w.Hash(), 2); e == nil {
			t.Fatal(pin)
		}
	}
	// A Worker plan with outputs other than exactly one object is not an event plan.
	if _, e := process.NewEventWorkerRoute(db, clock, atoms, wd, w.Hash(), ewConfig(), wd, w.Hash(), 2); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	// Separate namespace: ordinary process event methods do not see this route.
	h := process.Host{DB: db, Clock: clock}
	if _, e := h.Get(a.ID); e == nil {
		t.Fatal("legacy bypass")
	}
	if !bytes.Equal(canceled, ewBytes(t, db)) {
		t.Fatal("validation wrote")
	}
}

func TestAtomicEventWorkerRouteQueueFailuresAndConcurrency(t *testing.T) {
	for _, mode := range []string{"collision", "retired", "config", "full"} {
		t.Run(mode, func(t *testing.T) {
			db := new(al.Memory)
			clock := &ewClock{ewTime}
			r, atoms, _, worker := ewRoute(t, db, clock, ewConfig(), 2)
			x := ewSignal(t, r, ewArm(t, r, ewID))
			cfg := ewConfig()
			if mode == "config" {
				cfg.Nodes = []string{"other"}
			}
			q, e := workerqueue.New(db, atoms, clock, cfg)
			if e != nil {
				t.Fatal(e)
			}
			wd, _ := worker.PortableJSON()
			obj := ewObject(t, ewFile(t, "expected-worker-input.json"))
			if mode == "collision" || mode == "retired" {
				job := ewExpectedJob(t, x)
				if _, e = q.SubmitDocument(t.Context(), job, wd, obj, 2); e != nil {
					t.Fatal(e)
				}
				if mode == "retired" {
					if e = q.Cancel(t.Context(), job); e != nil {
						t.Fatal(e)
					}
					ids, e := q.PruneTerminal(t.Context(), clock.now, 1)
					if e != nil || len(ids) != 1 {
						t.Fatal(ids, e)
					}
				}
			} else if mode == "full" {
				for i := 0; i < 32; i++ {
					if _, e = q.SubmitDocument(t.Context(), fmt.Sprintf("other%d", i), wd, obj, 2); e != nil {
						t.Fatal(e)
					}
				}
			}
			before := ewBytes(t, db)
			if _, ok, e := r.Advance(t.Context(), x.ID, x.Revision, x.EventSHA256); e == nil || ok || !bytes.Equal(before, ewBytes(t, db)) {
				t.Fatal(mode, ok, e)
			}
		})
	}
	db := new(al.Memory)
	clock := &ewClock{ewTime}
	r, _, _, _ := ewRoute(t, db, clock, ewConfig(), 2)
	x := ewSignal(t, r, ewArm(t, r, ewID))
	var wg sync.WaitGroup
	commits := make(chan bool, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, ok, e := r.Advance(t.Context(), x.ID, x.Revision, x.EventSHA256)
			commits <- ok
			errs <- e
		}()
	}
	wg.Wait()
	close(commits)
	close(errs)
	n := 0
	for b := range commits {
		if b {
			n++
		}
	}
	if n != 1 {
		t.Fatal("commit count", n)
	}
	for e := range errs {
		if e != nil && !al.Is(e, al.Conflict) {
			t.Fatal(e)
		}
	}
	y, e := r.Get(x.ID)
	if e != nil {
		t.Fatal(e)
	}
	ewAssertAdmitted(t, db, y)
}

func TestAtomicEventWorkerRouteWrongResultAndBound(t *testing.T) {
	db := new(al.Memory)
	clock := &ewClock{ewTime}
	_, atoms, _, w := ewRoute(t, db, clock, ewConfig(), 2)
	// Pure event plan with valid object output but an incompatible Worker input.
	f := al.New("wrong-result", al.Ports{"observations": al.Records})
	f.Outputs["result"] = f.Add("wrong", "object.set_records@1.0.0", al.Args{"object": al.Value(al.Inputs{}), "field": al.Value("different"), "value": al.Ref("inputs.observations")})
	p, e := al.Compile(atoms, f)
	if e != nil {
		t.Fatal(e)
	}
	ed, _ := p.PortableJSON()
	wd, _ := w.PortableJSON()
	before := ewBytes(t, db)
	if _, e = process.NewEventWorkerRoute(db, clock, atoms, ed, p.Hash(), ewConfig(), wd, fmt.Sprintf("%064x", 0), 2); !al.Is(e, al.Version) {
		t.Fatal(e)
	}
	if !bytes.Equal(before, ewBytes(t, db)) {
		t.Fatal("bad worker pin wrote")
	}
	r, e := process.NewEventWorkerRoute(db, clock, atoms, ed, p.Hash(), ewConfig(), wd, w.Hash(), 2)
	if e != nil {
		t.Fatal(e)
	}
	x := ewSignal(t, r, ewArm(t, r, ewID))
	accepted := ewBytes(t, db)
	if _, ok, e := r.Advance(t.Context(), x.ID, x.Revision, x.EventSHA256); e == nil || ok || !bytes.Equal(accepted, ewBytes(t, db)) {
		t.Fatal(ok, e)
	}
	ewQueueAbsent(t, db)
	for i := 0; i < 63; i++ {
		ewArm(t, r, fmt.Sprintf("route-%d", i))
	}
	full := ewBytes(t, db)
	if _, e = r.Arm("overflow", ewSource, ewKind, ewTime.Add(-time.Minute), ewTime.Add(time.Minute)); !al.Is(e, al.Limit) || !bytes.Equal(full, ewBytes(t, db)) {
		t.Fatal(e)
	}
}

// Deliberately emulate a Store error after publication, e.g. a failure to
// sync the directory after the durable file has been atomically renamed.
type ewCommitUnknown struct {
	al.Store
	fail bool
}

func (s *ewCommitUnknown) Update(fn func(*al.State) error) error {
	e := s.Store.Update(fn)
	if e == nil && s.fail {
		return al.Reject(al.Unavailable)
	}
	return e
}
func TestAtomicEventWorkerRouteStoreErrorAfterPublication(t *testing.T) {
	db := new(al.Memory)
	w := &ewCommitUnknown{Store: db, fail: true}
	clock := &ewClock{ewTime}
	r, _, _, _ := ewRoute(t, w, clock, ewConfig(), 2)
	if _, e := r.Arm(ewID, ewSource, ewKind, ewTime.Add(-time.Minute), ewTime.Add(time.Minute)); !al.Is(e, al.Unavailable) {
		t.Fatal(e)
	}
	a, e := r.Get(ewID)
	if e != nil || a.Status != process.EventWorkerArmed {
		t.Fatal(a, e)
	}
	armed := ewBytes(t, db)
	if _, e = r.Arm(ewID, ewSource, ewKind, a.NotBefore, a.Deadline); !al.Is(e, al.Conflict) || !bytes.Equal(armed, ewBytes(t, db)) {
		t.Fatal("duplicate arm", e)
	}
	if _, ok, e := r.Signal(a.ID, a.Revision, ewFile(t, "event.json")); !al.Is(e, al.Unavailable) || ok {
		t.Fatal(ok, e)
	}
	x, e := r.Get(a.ID)
	if e != nil || x.Status != process.EventWorkerAccepted {
		t.Fatal(x, e)
	}
	accepted := ewBytes(t, db)
	if _, ok, e := r.Signal(a.ID, a.Revision, ewFile(t, "event.json")); e != nil || ok || !bytes.Equal(accepted, ewBytes(t, db)) {
		t.Fatal("signal replay", ok, e)
	}
	if _, ok, e := r.Advance(t.Context(), x.ID, x.Revision, x.EventSHA256); !al.Is(e, al.Unavailable) || ok {
		t.Fatal(ok, e)
	}
	y, e := r.Get(x.ID)
	if e != nil {
		t.Fatal(e)
	}
	ewAssertAdmitted(t, db, y)
	both := ewBytes(t, db)
	z, ok, e := r.Advance(t.Context(), x.ID, x.Revision, x.EventSHA256)
	if e != nil || ok || !bytes.Equal(ewJSON(t, z), ewJSON(t, y)) || !bytes.Equal(both, ewBytes(t, db)) {
		t.Fatal("admission replay", z, ok, e)
	}
	var jobs int
	if e = db.View(func(s al.State) error {
		for k := range s.Data {
			if len(k) > len("workerqueue/v1/job/") && k[:len("workerqueue/v1/job/")] == "workerqueue/v1/job/" {
				jobs++
			}
		}
		return nil
	}); e != nil || jobs != 1 {
		t.Fatal(jobs, e)
	}
	w.fail = false
	a = ewArm(t, r, "cancel-route")
	w.fail = true
	if _, e = r.Cancel(a.ID, a.Revision); !al.Is(e, al.Unavailable) {
		t.Fatal(e)
	}
	canceled, e := r.Get(a.ID)
	if e != nil || canceled.Status != process.EventWorkerCanceled {
		t.Fatal(canceled, e)
	}
	saved := ewBytes(t, db)
	if _, e = r.Cancel(a.ID, a.Revision); !al.Is(e, al.Conflict) || !bytes.Equal(saved, ewBytes(t, db)) {
		t.Fatal("cancel retry changed state", e)
	}
}

func TestAtomicEventWorkerRouteConfigUTF8Boundary(t *testing.T) {
	db := new(al.Memory)
	clock := &ewClock{ewTime}
	r, _, _, _ := ewRoute(t, db, clock, ewConfig(), 2)
	before := ewBytes(t, db)
	due, deadline := ewTime.Add(-time.Minute), ewTime.Add(time.Minute)
	source := "urn:example:" + strings.Repeat("a", 256-len("urn:example:"))
	kind := strings.Repeat("x", 128)
	bad := string([]byte{0xff})
	for _, q := range [][2]string{{source + bad, kind}, {source[:len(source)-1] + bad, kind}, {source, kind[:len(kind)-1] + bad}, {source + "a", kind}, {source, kind + "x"}} {
		if _, e := r.Arm("bad", q[0], q[1], due, deadline); !al.Is(e, al.Invalid) || !bytes.Equal(before, ewBytes(t, db)) {
			t.Fatal("invalid config changed state", e)
		}
	}
	x, e := r.Arm("exact", source, kind, due, deadline)
	if e != nil || len(x.Source) != 256 || len(x.Type) != 128 {
		t.Fatal(x, e)
	}
	y, e := r.Get(x.ID)
	if e != nil || !bytes.Equal(ewJSON(t, x), ewJSON(t, y)) {
		t.Fatal(y, e)
	}
}
