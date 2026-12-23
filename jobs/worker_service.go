package jobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const serviceKey = "jobs/worker-service/v1"

type serviceAdmission struct {
	Tick int64              `json:"tick"`
	Slot int64              `json:"slot"`
	Pin  workerqueue.JobPin `json:"pin"`
}
type serviceMarker struct {
	Schema     int                `json:"schema"`
	Binding    string             `json:"binding"`
	Target     int64              `json:"max_slots"`
	Node       string             `json:"node"`
	Admissions []serviceAdmission `json:"admissions"`
}

// WorkerServiceReport is a compact terminal report, not a result delivery or
// health/remote execution attestation. Failed slots and terminal workers are
// counted independently. No task payload or lease secret is exposed.
type WorkerServiceReport struct {
	Reason          string `json:"reason"`
	MaxSlots        int64  `json:"max_slots"`
	Ticks           int64  `json:"ticks"`
	Succeeded       int64  `json:"schedule_succeeded"`
	Failed          int64  `json:"schedule_failed"`
	Admitted        int    `json:"admitted"`
	WorkerSucceeded int    `json:"worker_succeeded"`
	WorkerRejected  int    `json:"worker_rejected"`
	WorkerCanceled  int    `json:"worker_canceled"`
}

// serviceStore validates the complete dedicated Store on every read and both
// sides of every write. The same transaction that advances a schedule also
// appends its exact Worker pin to the immutable-binding journal. Ordinary
// schedules and queues do not use this adapter.
type serviceStore struct {
	base   al.Store
	runner *Runner
	seed   serviceMarker
	key    string
}
type serviceSnapshot struct {
	marker serviceMarker
	record Record
	ready  bool
	status []workerqueue.JobStatus
}

func serviceConflict() error { return al.Reject(al.Conflict) }
func serviceTerminal(s workerqueue.Status) bool {
	return s == workerqueue.Succeeded || s == workerqueue.Rejected || s == workerqueue.Canceled
}
func (s *serviceStore) inspect(st al.State) (serviceSnapshot, error) {
	var v serviceSnapshot
	bad := func() (serviceSnapshot, error) { return serviceSnapshot{}, serviceConflict() }
	raw := st.Data[serviceKey]
	if st.Format != 1 || len(st.Intents) != 0 || len(st.Grants) != 0 || len(st.Spent) != 0 || len(raw) == 0 || len(raw) > 32<<10 {
		return bad()
	}
	if json.Unmarshal(raw, &v.marker) != nil || v.marker.Schema != 1 || v.marker.Binding != s.seed.Binding ||
		v.marker.Target != s.seed.Target || v.marker.Node != s.seed.Node || v.marker.Admissions == nil || len(v.marker.Admissions) > int(s.seed.Target) {
		return bad()
	}
	canonical, e := json.Marshal(v.marker)
	if e != nil || !bytes.Equal(canonical, raw) {
		return bad()
	}
	if raw, ok := st.Data[s.key]; ok {
		v.record, e = s.runner.decodeRecord(raw)
		if e != nil || v.record.Ticks < 1 || v.record.Ticks > s.seed.Target || v.record.LastSlot < 0 ||
			v.record.NextDue-v.record.LastSlot != int64(s.runner.spec.Every/time.Second) ||
			v.record.Succeeded != int64(len(v.marker.Admissions)) {
			return bad()
		}
		v.ready = true
	} else if len(v.marker.Admissions) != 0 {
		return bad()
	}
	pins := make([]workerqueue.JobPin, 0, len(v.marker.Admissions))
	var previousTick int64
	var previousSlot int64 = -1
	for _, a := range v.marker.Admissions {
		if a.Tick <= previousTick || a.Tick > v.record.Ticks || a.Slot <= previousSlot || a.Slot > v.record.LastSlot ||
			a.Pin.Job != s.runner.workerID(Record{Ticks: a.Tick, LastSlot: a.Slot}) {
			return bad()
		}
		pins = append(pins, a.Pin)
		previousTick, previousSlot = a.Tick, a.Slot
	}
	if v.record.Worker != nil {
		if len(pins) == 0 || previousTick != v.record.Ticks || previousSlot != v.record.LastSlot ||
			pins[len(pins)-1] != pinOf(*v.record.Worker) {
			return bad()
		}
	} else if v.ready && (v.record.Error == "" || previousTick == v.record.Ticks) {
		return bad()
	}
	v.status, e = s.runner.route.ValidateDedicated(st, pins, serviceKey, s.key)
	if e != nil {
		return bad()
	}
	// A failed later slot cannot be recorded while an earlier admitted job
	// remains outstanding, even if the foreign writer knew the schedule pins.
	if len(v.status) > 0 && previousTick < v.record.Ticks && !serviceTerminal(v.status[len(v.status)-1].Status) {
		return bad()
	}
	return v, nil
}
func pinOf(w WorkerReceipt) workerqueue.JobPin {
	return workerqueue.JobPin{Job: w.Job, PlanSHA256: w.PlanSHA256, TaskSHA256: w.TaskSHA256}
}
func (s *serviceStore) View(fn func(al.State) error) error {
	return s.base.View(func(st al.State) error {
		if _, e := s.inspect(st); e != nil {
			return e
		}
		return fn(st)
	})
}
func (s *serviceStore) Update(fn func(*al.State) error) error {
	return s.base.Update(func(st *al.State) error {
		old, e := s.inspect(*st)
		if e != nil {
			return e
		}
		before := bytes.Clone(st.Data[s.key])
		marker := bytes.Clone(st.Data[serviceKey])
		if e = fn(st); e != nil {
			return e
		}
		if !bytes.Equal(marker, st.Data[serviceKey]) {
			return serviceConflict()
		}
		if !bytes.Equal(before, st.Data[s.key]) {
			if old.record.Ticks >= s.seed.Target || len(old.status) > 0 && !serviceTerminal(old.status[len(old.status)-1].Status) {
				return serviceConflict()
			}
			next, e := s.runner.decodeRecord(st.Data[s.key])
			if e != nil || next.Ticks != old.record.Ticks+1 || old.ready && next.LastSlot <= old.record.LastSlot {
				return serviceConflict()
			}
			if next.Worker != nil {
				old.marker.Admissions = append(old.marker.Admissions, serviceAdmission{next.Ticks, next.LastSlot, pinOf(*next.Worker)})
			}
			st.Data[serviceKey], e = json.Marshal(old.marker)
			if e != nil {
				return serviceConflict()
			}
		}
		_, e = s.inspect(*st)
		return e
	})
}
func (s *serviceStore) snapshot() (serviceSnapshot, error) {
	var v serviceSnapshot
	e := s.base.View(func(st al.State) error { var e error; v, e = s.inspect(st); return e })
	return v, e
}

// WorkerService owns one dedicated trusted Store. It is cooperative and
// foreground only: the caller owns the clock, process lifecycle and executor.
// No automatic restart, pruning, network listener or external effect.
type WorkerService struct {
	mu     sync.Mutex
	store  *serviceStore
	runner *Runner
	atoms  al.Snapshot
	config workerqueue.Config
	clock  al.Clock
	node   string
	target int64
}

// configureWorkerService only constructs the exact reviewed binding. It never
// reads or modifies the supplied Store. Both open and read-only inspection use it.
func configureWorkerService(ctx context.Context, base al.Store, p *al.Plan, spec Spec, atoms al.Snapshot,
	config workerqueue.Config, doc []byte, workerPlan string, attempts int, node string, target int64, clock al.Clock) (*WorkerService, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if target < 1 || target > 32 || node != "local-a" && node != "local-b" {
		return nil, al.Reject(al.Invalid)
	}
	config.Nodes = slices.Clone(config.Nodes)
	if clock == nil {
		clock = al.RealClock{}
	}
	// Fixed node also must be admitted by the reviewed queue configuration.
	found := false
	for _, n := range config.Nodes {
		if n == node {
			found = true
		}
	}
	if !found {
		return nil, al.Reject(al.Denied)
	}
	r, e := NewQueuedCompiled(base, p, spec, atoms, config, doc, workerPlan, attempts)
	if e != nil {
		return nil, e
	}
	raw, e := json.Marshal([]any{"atomloom/watch-worker-service/v1", r.binding, node, target})
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	s := &serviceStore{base: base, runner: r, key: "jobs/v1/" + r.spec.ID, seed: serviceMarker{Schema: 1, Binding: fmt.Sprintf("%x", sha256.Sum256(raw)), Target: target, Node: node, Admissions: []serviceAdmission{}}}
	return &WorkerService{store: s, runner: r, atoms: atoms, config: config, clock: clock, node: node, target: target}, nil
}

// OpenWorkerService requires an empty newly created Store or an exact prior
// service marker. Use a separately owner-private exclusively locked store
// when persisting to disk. Invalid pins and bounds are checked before mutation.
func OpenWorkerService(ctx context.Context, base al.Store, p *al.Plan, spec Spec, atoms al.Snapshot,
	config workerqueue.Config, doc []byte, workerPlan string, attempts int, node string, target int64, clock al.Clock) (*WorkerService, error) {
	w, e := configureWorkerService(ctx, base, p, spec, atoms, config, doc, workerPlan, attempts, node, target, clock)
	if e != nil {
		return nil, e
	}
	s := w.store
	// Check before initialization, then repeat inside the transaction.
	var fresh bool
	e = base.View(func(st al.State) error {
		if _, ok := st.Data[serviceKey]; ok {
			_, e := s.inspect(st)
			return e
		}
		if st.Format != 1 || st.Revision != 0 || len(st.Data) != 0 || len(st.Intents) != 0 || len(st.Grants) != 0 || len(st.Spent) != 0 {
			return serviceConflict()
		}
		fresh = true
		return nil
	})
	if e != nil {
		return nil, e
	}
	if fresh {
		e = base.Update(func(st *al.State) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if st.Format != 1 || st.Revision != 0 || len(st.Data) != 0 || len(st.Intents) != 0 || len(st.Grants) != 0 || len(st.Spent) != 0 {
				return serviceConflict()
			}
			b, e := json.Marshal(s.seed)
			if e != nil {
				return e
			}
			st.Data[serviceKey] = b
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	// The runner already pins all inputs/config, but its route keeps the base
	// store only as immutable configuration. Every actual read/write goes via s.
	w.runner.store = s
	return w, nil
}

func (w *WorkerService) report(v serviceSnapshot) WorkerServiceReport {
	r := WorkerServiceReport{Reason: "target_reached", MaxSlots: w.target, Ticks: v.record.Ticks, Succeeded: v.record.Succeeded, Failed: v.record.Failed, Admitted: len(v.status)}
	for _, s := range v.status {
		switch s.Status {
		case workerqueue.Succeeded:
			r.WorkerSucceeded++
		case workerqueue.Rejected:
			r.WorkerRejected++
		case workerqueue.Canceled:
			r.WorkerCanceled++
		}
	}
	return r
}
func serviceDelay(now, deadline time.Time) time.Duration {
	// Re-evaluate after clock adjustments; avoid a tight loop on a fixed clock.
	d := deadline.Sub(now)
	if d <= 0 {
		return time.Millisecond * 10
	}
	return min(d, time.Second)
}

// Advance performs at most one schedule slot OR one exact pinned Worker claim
// and computation. If an outstanding owned lease is not ready, returns a
// positive bounded delay. Terminal Worker failures are counted, not retried
// outside the fixed queue policy. Explicit target counts all attempted slots.
func (w *WorkerService) Advance(ctx context.Context, fn process.WorkerExecutor) (*WorkerServiceReport, time.Duration, error) {
	if w == nil || fn == nil {
		return nil, 0, al.Reject(al.Invalid)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if ctx.Err() != nil {
		return nil, 0, al.Reject(al.Canceled)
	}
	v, e := w.store.snapshot()
	if e != nil {
		return nil, 0, e
	}
	now := w.clock.Now()
	if len(v.status) > 0 && !serviceTerminal(v.status[len(v.status)-1].Status) {
		last := v.status[len(v.status)-1]
		if last.Deadline != nil && now.Before(*last.Deadline) {
			return nil, serviceDelay(now, *last.Deadline), nil
		}
		pin := v.marker.Admissions[len(v.marker.Admissions)-1].Pin
		q, e := workerqueue.OpenExisting(w.store, w.atoms, w.clock, w.config)
		if e != nil {
			return nil, 0, e
		}
		a, ok, e := q.ClaimPinned(ctx, w.node, pin)
		if e != nil {
			return nil, 0, e
		}
		if !ok {
			return nil, 10 * time.Millisecond, nil
		} // expired final attempt can settle without assignment
		child, cancel := context.WithTimeout(ctx, min(12*time.Second, w.config.Lease))
		res, e := fn(child, process.Work{Binding: a.Token, PlanHash: a.PlanHash, Formula: a.Formula, Inputs: a.Inputs})
		if child.Err() != nil {
			e = al.Reject(al.Canceled)
		}
		cancel()
		if ctx.Err() != nil {
			return nil, 0, al.Reject(al.Canceled)
		}
		c := workerqueue.Completion{Token: a.Token, TaskHash: a.TaskHash, PlanHash: a.PlanHash, Attempt: a.Attempt}
		if e != nil {
			switch code := al.CodeOf(e); code {
			case al.Canceled:
				c.Error = al.Temporary
			case al.Temporary, al.Unavailable, al.Invalid:
				c.Error = code
			default:
				c.Error = al.Failed
			}
		} else if res.Binding != a.Token || res.PlanHash != a.PlanHash || len(res.Outputs) > 512<<10 {
			c.Error = al.Failed
		} else {
			c.Outputs = res.Outputs
		}
		_, e = q.Finish(ctx, w.node, pin.Job, c)
		return nil, 0, e
	}
	if v.ready && v.record.Ticks == w.target {
		r := w.report(v)
		return &r, 0, nil
	}
	if v.ready && now.Before(time.Unix(v.record.NextDue, 0)) {
		return nil, serviceDelay(now, time.Unix(v.record.NextDue, 0)), nil
	}
	_, ran, e := w.runner.Tick(ctx, now)
	if e != nil {
		return nil, 0, e
	}
	if !ran {
		return nil, 10 * time.Millisecond, nil
	}
	return nil, 0, nil
}

func (w *WorkerService) Run(ctx context.Context, fn process.WorkerExecutor) (WorkerServiceReport, error) {
	for {
		report, delay, e := w.Advance(ctx, fn)
		if e != nil {
			return WorkerServiceReport{}, e
		}
		if report != nil {
			return *report, nil
		}
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return WorkerServiceReport{}, al.Reject(al.Canceled)
			}
		}
	}
}
