// Package jobs runs bounded, pure AtomLoom formulas on a durable interval.
package jobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sync"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const maxObject = 128 << 10

var jobID = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_-]{0,63}$")

type Spec struct {
	ID      string
	Every   time.Duration
	Initial al.Inputs
	Config  al.Inputs
}

type Record struct {
	Job        string         `json:"job"`
	Binding    string         `json:"binding"`
	NextDue    int64          `json:"next_due"`
	LastSlot   int64          `json:"last_slot"`
	Ticks      int64          `json:"ticks"`
	Succeeded  int64          `json:"succeeded"`
	Failed     int64          `json:"failed"`
	Error      al.Code        `json:"error,omitempty"`
	State      al.Inputs      `json:"state"`
	LastResult any            `json:"last_result"`
	Worker     *WorkerReceipt `json:"worker,omitempty"`
}

type Runner struct {
	mu      sync.Mutex
	store   al.Store
	plan    *al.Plan
	binding string
	spec    Spec
	route   *workerqueue.ScheduledRoute
}

func copyObject(in al.Inputs) (al.Inputs, error) {
	if in == nil {
		return al.Inputs{}, nil
	}
	b, err := json.Marshal(in)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > maxObject {
		return nil, al.Reject(al.Limit)
	}
	v, err := al.Decode(b)
	if err != nil {
		return nil, err
	}
	out, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return out, nil
}

// New deliberately ignores effect allowances of the host compiler. Scheduled
// automatic replay is only safe here because nothing outside the store can
// change. Effectful schedules must use the separate provider ledger API.
func New(store al.Store, c al.Compiler, f al.Formula, spec Spec) (*Runner, error) {
	c.Allow = nil
	if gaps := c.Gaps(f, nil); len(gaps) > 0 {
		return nil, fmt.Errorf("scheduled formula requires %q: %w", gaps[0].Operation, al.Reject(gaps[0].Reason))
	}
	p, err := c.Compile(f)
	if err != nil {
		return nil, err
	}
	return NewCompiled(store, p, spec)
}

// NewCompiled attaches a reviewed compiled plan to a durable schedule.
// Purity is checked again, even when a caller compiled with effect allowances.
func NewCompiled(store al.Store, p *al.Plan, spec Spec) (*Runner, error) {
	if store == nil || !jobID.MatchString(spec.ID) || spec.Every < time.Second || spec.Every > 30*24*time.Hour || spec.Every%time.Second != 0 {
		return nil, al.Reject(al.Invalid)
	}
	var err error
	spec.Initial, err = copyObject(spec.Initial)
	if err != nil {
		return nil, err
	}
	spec.Config, err = copyObject(spec.Config)
	if err != nil {
		return nil, err
	}
	if err := p.RequirePure(); err != nil {
		return nil, err
	}
	want := al.Ports{"state": al.Object, "config": al.Object, "tick": al.Int, "scheduled_at": al.Int}
	if !reflect.DeepEqual(p.Inputs(), want) || p.Explain().Outputs["state"] != al.Object {
		return nil, fmt.Errorf("job requires state, config, tick, scheduled_at and an object state output: %w", al.Reject(al.Invalid))
	}
	key, err := json.Marshal([]any{"atomloom/scheduled/v1", p.Hash(), spec})
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	return &Runner{store: store, plan: p, spec: spec, binding: fmt.Sprintf("%x", sha256.Sum256(key))}, nil
}

func (r *Runner) read() (Record, json.RawMessage, error) {
	var raw json.RawMessage
	key := "jobs/v1/" + r.spec.ID
	if err := r.store.View(func(s al.State) error { raw = bytes.Clone(s.Data[key]); return nil }); err != nil {
		return Record{}, nil, err
	}
	if len(raw) == 0 {
		return Record{}, nil, nil
	}
	out, err := r.decodeRecord(raw)
	return out, raw, err
}

func (r *Runner) decodeRecord(raw json.RawMessage) (Record, error) {
	var out Record
	v, err := al.Decode(raw)
	fields, ok := v.(al.Inputs)
	if err != nil || !ok {
		return Record{}, al.Reject(al.Conflict)
	}
	if err = json.Unmarshal(raw, &out); err != nil || out.Job != r.spec.ID || out.Binding != r.binding ||
		out.Ticks < 0 || out.Succeeded < 0 || out.Failed < 0 || out.Ticks-out.Succeeded != out.Failed ||
		out.NextDue <= out.LastSlot {
		return Record{}, al.Reject(al.Conflict)
	}
	// Recover exact int64 values instead of the JSON decoder's default float64.
	out.State, ok = fields["state"].(al.Inputs)
	if !ok {
		return Record{}, al.Reject(al.Conflict)
	}
	out.LastResult = fields["last_result"]
	if e := r.validateWorkerReceipt(out, fields); e != nil {
		return Record{}, e
	}
	return out, nil
}

// Snapshot reads a durable result without creating or running the job.
func (r *Runner) Snapshot() (Record, bool, error) {
	out, raw, err := r.read()
	return out, len(raw) > 0, err
}

// Tick commits at most one latest due slot. Missed intervals are coalesced, not
// replayed. A failed slot advances the schedule but preserves the last good state.
func (r *Runner) Tick(ctx context.Context, now time.Time) (Record, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Record{}, false, err
	}
	sec := now.Unix()
	if sec < 0 || sec > 253402300799 {
		return Record{}, false, al.Reject(al.Invalid)
	}
	old, before, err := r.read()
	if err != nil {
		return Record{}, false, err
	}
	if len(before) == 0 {
		old = Record{Job: r.spec.ID, Binding: r.binding, NextDue: sec, State: r.spec.Initial}
	}
	if sec < old.NextDue {
		return old, false, nil
	}
	if old.Ticks == int64(^uint64(0)>>1) {
		return Record{}, false, al.Reject(al.Limit)
	}
	every := int64(r.spec.Every / time.Second)
	slot := old.NextDue + (sec-old.NextDue)/every*every
	next := old
	next.LastSlot, next.NextDue = slot, slot+every
	next.Ticks++
	next.Worker = nil
	input := al.Inputs{"state": old.State, "config": r.spec.Config, "tick": next.Ticks, "scheduled_at": slot}
	result, runErr := r.plan.Execute(ctx, input, al.Limits{Steps: 10000, Bytes: 4 << 20, Timeout: 3 * time.Second})
	if ctx.Err() != nil {
		return Record{}, false, ctx.Err()
	}
	if runErr == nil {
		next.State = result["state"].(al.Inputs)
		next.LastResult = result["result"]
		payload, e := json.Marshal([]any{next.State, next.LastResult})
		if e != nil || len(payload) > maxObject {
			runErr = al.Reject(al.Limit)
		}
	}
	if runErr != nil {
		next.Error = al.CodeOf(runErr)
		next.Failed++
		next.State, next.LastResult = old.State, old.LastResult
	} else {
		next.Error = ""
		next.Succeeded++
	}
	var admission workerqueue.ScheduledAdmission
	if r.route != nil && runErr == nil {
		object, ok := next.LastResult.(al.Inputs)
		if !ok {
			return Record{}, false, al.Reject(al.Invalid)
		}
		admission, err = r.route.Prepare(ctx, r.workerID(next), object)
		if err != nil {
			return Record{}, false, err
		}
		pin := admission.Snapshot()
		next.Worker = &WorkerReceipt{Job: pin.Job, PlanSHA256: pin.PlanHash, TaskSHA256: pin.TaskHash}
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return Record{}, false, al.Reject(al.Invalid)
	}
	key := "jobs/v1/" + r.spec.ID
	err = r.store.Update(func(s *al.State) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !bytes.Equal(before, s.Data[key]) {
			return al.Reject(al.Conflict)
		}
		if r.route != nil && runErr == nil {
			if e := r.route.Commit(ctx, s, admission); e != nil {
				return e
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.Data[key] = raw
		return nil
	})
	if err != nil {
		return Record{}, false, err
	}
	// Return this commit, even if another worker advances the next slot.
	out, err := r.decodeRecord(raw)
	return out, err == nil, err
}

func (r *Runner) Run(ctx context.Context, onCommit func(Record) error) error {
	for {
		status, ran, err := r.Tick(ctx, time.Now())
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if ran && onCommit != nil {
			if err := onCommit(status); err != nil {
				return err
			}
		}
		wait := min(time.Until(time.Unix(status.NextDue, 0)), time.Minute)
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil
		}
	}
}
