// Package process provides finite, resumable ticks. Scheduling is owned by the caller.
package process

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

type Status string

const (
	Queued      Status = "queued"
	Running     Status = "running"
	Waiting     Status = "waiting"
	Approval    Status = "approval"
	Paused      Status = "paused"
	Reconciling Status = "reconciling"
	Succeeded   Status = "succeeded"
	Rejected    Status = "rejected"
	Stopped     Status = "canceled"
)

type Run struct {
	ID, Hash                  string
	Versions                  []string
	Revision                  uint64
	Status                    Status
	Previous                  Status
	Offset, Total, Remaining  int
	Cursor                    string
	Due, Deadline, LeaseUntil time.Time
	Error                     al.Code
	Results                   []json.RawMessage
	Event                     *EventGate     `json:"event_gate,omitempty"`
	Worker                    *WorkerPayload `json:"worker,omitempty"`
	GuardBinding              string         `json:"guard_binding,omitempty"`
}

type Host struct {
	DB    al.Store
	Clock al.Clock
}

func (h Host) now() time.Time {
	if h.Clock != nil {
		return h.Clock.Now()
	}
	return time.Now()
}

func read(s al.State, id string) (Run, error) {
	var r Run
	if json.Unmarshal(s.Data["run/"+id], &r) != nil || r.ID != id {
		return r, al.Reject(al.Conflict)
	}
	return r, nil
}

func put(s *al.State, r *Run) error {
	if r.Status == Succeeded || r.Status == Rejected || r.Status == Stopped {
		if r.Event != nil {
			r.Event.Input = nil
		}
		if r.Worker != nil {
			r.Worker.Input = nil
		}
	}
	r.Revision++
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	s.Data["run/"+r.ID] = b
	return nil
}

func (h Host) Get(id string) (r Run, e error) {
	e = h.DB.View(func(s al.State) error { var err error; r, err = read(s, id); return err })
	return
}

func (h Host) Start(id string, p *al.Plan, total, budget int) (Run, error) {
	if id == "" || total < 1 || budget < 1 {
		return Run{}, al.Reject(al.Invalid)
	}
	r := Run{ID: id, Hash: p.Hash(), Total: total, Remaining: budget, Status: Queued}
	for _, n := range p.Explain().Nodes {
		r.Versions = append(r.Versions, n.Atom.Key())
	}
	e := h.DB.Update(func(s *al.State) error {
		if _, ok := s.Data["run/"+id]; ok {
			return al.Reject(al.Conflict)
		}
		return put(s, &r)
	})
	return r, e
}

func (h Host) change(id string, rev uint64, fn func(*Run) error) (r Run, e error) {
	e = h.DB.Update(func(s *al.State) error {
		var err error
		r, err = read(*s, id)
		if err != nil || rev != r.Revision || slices.Contains([]Status{Succeeded, Stopped, Rejected}, r.Status) {
			return al.Reject(al.Conflict)
		}
		if err = fn(&r); err != nil {
			return err
		}
		return put(s, &r)
	})
	return
}

func (h Host) Control(id string, rev uint64, target Status) (Run, error) {
	return h.change(id, rev, func(r *Run) error {
		switch target {
		case Paused:
			if r.Status == Paused {
				return al.Reject(al.Conflict)
			}
			r.Previous = r.Status
		case Stopped:
		case Queued:
			switch r.Status {
			case Paused:
				target = r.Previous
				if target == Running {
					target = Queued
				}
			case Approval, Reconciling, Waiting:
				if r.Event != nil || r.Worker != nil {
					return al.Reject(al.Denied)
				}
			default:
				return al.Reject(al.Conflict)
			}
		default:
			return al.Reject(al.Invalid)
		}
		r.Status = target
		return nil
	})
}

func (h Host) Wait(id string, rev uint64, due, deadline time.Time) (Run, error) {
	return h.change(id, rev, func(r *Run) error {
		if r.Status != Queued || r.Event != nil || r.Worker != nil {
			return al.Reject(al.Conflict)
		}
		r.Status = Waiting
		r.Due = due
		r.Deadline = deadline
		return nil
	})
}

// Bind the trusted caller before any source or provider call. A different
// subject, host or business operation would generate new provider keys for
// the same page. Never infer an owner for a previously attempted legacy run.
func (r *Run) bindGuard(p *al.Plan, l al.Limits) error {
	if r.GuardBinding == "" {
		if p.RequirePure() == nil || !slices.ContainsFunc(p.Explain().Nodes, func(n al.Node) bool {
			return n.Atom.Effect == al.Write || n.Atom.Effect == al.External
		}) {
			return nil
		}
		if !r.LeaseUntil.IsZero() || r.Offset != 0 || len(r.Results) != 0 {
			return al.Reject(al.Conflict)
		}
	}
	binding := "simulation"
	if l.Simulate == nil {
		if l.Guard == nil {
			return al.Reject(al.Denied)
		}
		id := l.Guard.Identity
		if id.Subject == "" || id.Host == "" || id.Operation == "" {
			return al.Reject(al.Denied)
		}
		// The logical run is fixed by Host.Tick, independent of the calling worker.
		raw, _ := json.Marshal([]string{"page-guard/v1", r.ID, r.Hash, id.Subject, id.Host, id.Operation})
		binding = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	if r.GuardBinding != "" && r.GuardBinding != binding {
		return al.Reject(al.Denied)
	}
	r.GuardBinding = binding
	return nil
}

// Source must return the same item for a given cursor across retries.
type Source func(context.Context, int, string) (al.Inputs, string, error)

func (h Host) Tick(ctx context.Context, id string, rev uint64, p *al.Plan, source Source, l al.Limits) (Run, error) {
	return h.tick(ctx, id, rev, p, source, l, nil)
}

func (h Host) tick(ctx context.Context, id string, rev uint64, p *al.Plan, source Source, l al.Limits, worker WorkerExecutor) (Run, error) {
	if p == nil {
		return Run{}, al.Reject(al.Invalid)
	}
	// Keep the checked identity even if a source callback mutates the caller's guard.
	if l.Guard != nil {
		snapshot := *l.Guard
		l.Guard = &snapshot
	}
	if l.Timeout <= 0 {
		l.Timeout = 30 * time.Second
	}
	if worker != nil && ctx.Err() != nil {
		return Run{}, al.Reject(al.Canceled)
	}
	r, e := h.change(id, rev, func(r *Run) error {
		now := h.now()
		if worker != nil && ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if r.Hash != p.Hash() {
			return al.Reject(al.Version)
		}
		if (r.Worker != nil) != (worker != nil) {
			return al.Reject(al.Denied)
		}
		if r.Worker != nil {
			if e := checkPurePlan(p); e != nil {
				return e
			}
		} else if r.Event != nil {
			if source != nil {
				return al.Reject(al.Denied)
			}
			if e := checkPurePlan(p); e != nil {
				return e
			}
		} else if source == nil {
			return al.Reject(al.Invalid)
		}
		awaitingEvent := r.Event != nil && r.Event.ID == ""
		if r.Status == Waiting && (r.Event == nil || awaitingEvent) && !r.Deadline.IsZero() && !now.Before(r.Deadline) {
			r.Status = Rejected
			r.Error = al.Limit
			return nil
		}
		if awaitingEvent || r.Status != Queued && !(r.Status == Waiting && !r.Due.IsZero() && !now.Before(r.Due)) && !(r.Status == Running && !now.Before(r.LeaseUntil)) {
			return al.Reject(al.Conflict)
		}
		if r.Event == nil && r.Worker == nil {
			if err := r.bindGuard(p, l); err != nil {
				return err
			}
		}
		if r.Remaining <= 0 {
			r.Status = Rejected
			r.Error = al.Limit
			return nil
		}
		r.Status = Running
		r.Remaining--
		r.LeaseUntil = now.Add(l.Timeout)
		return nil
	})
	if e != nil || r.Status != Running {
		return r, e
	}
	ctx, cancel := context.WithTimeout(ctx, l.Timeout)
	defer cancel()
	var out al.Inputs
	var cursor string
	var err error
	if worker != nil {
		out, err = runWorker(ctx, p, r, worker)
	} else {
		var in al.Inputs
		if r.Event != nil {
			in, cursor, err = eventInput(r)
			l.Guard = nil
			l.Checkpoint = nil
			l.Simulate = nil
			l.OnSimulation = nil
		} else {
			in, cursor, err = source(ctx, r.Offset, r.Cursor)
		}
		if err == nil {
			if l.Guard != nil {
				g := *l.Guard
				g.Identity.Run = id
				g.Identity.Operation = fmt.Sprintf("%s/%s/%d", g.Identity.Operation, id, r.Offset)
				h.fenceGuard(r, &g)
				l.Guard = &g
			}
			l.Clock = h.Clock
			out, err = p.Execute(ctx, in, l)
		}
	}
	return h.change(id, r.Revision, func(x *Run) error {
		if !h.now().Before(x.LeaseUntil) {
			return al.Reject(al.Conflict)
		}
		if worker != nil && ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		x.Error = ""
		x.Status = Queued
		if err != nil {
			x.Error = al.CodeOf(err)
			switch x.Error {
			case al.Pending:
				x.Status = Approval
			case al.Unknown:
				x.Status = Reconciling
			case al.Canceled:
				x.Status = Stopped
			case al.Unavailable, al.Temporary:
				x.Status = Waiting
				x.Due = h.now().Add(time.Minute)
			default:
				x.Status = Rejected
			}
			return nil
		}
		data, e := json.Marshal(out)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		x.Results = append(x.Results, data)
		x.Offset++
		x.Cursor = cursor
		if x.Offset == x.Total {
			x.Status = Succeeded
		}
		return nil
	})
}

type Message struct {
	ID, Stream, Cursor string
	At                 time.Time
	Data               json.RawMessage
}

type Receiver interface {
	Next(context.Context, string) (Message, error)
}

func (h Host) Accept(m Message, late time.Duration, apply func(*al.State, Message) error) (bool, error) {
	if m.ID == "" || m.Stream == "" || m.Cursor == "" || m.At.IsZero() || m.At.After(h.now()) || late < 0 || len(m.Data) > al.MaxBytes {
		return false, al.Reject(al.Invalid)
	}
	key := fmt.Sprintf("event/%x", sha256.Sum256([]byte(fmt.Sprintf("%q/%q", m.Stream, m.ID))))
	accepted := false
	e := h.DB.Update(func(s *al.State) error {
		if _, ok := s.Data[key]; ok {
			return nil
		}
		if late > 0 && h.now().Sub(m.At) > late {
			return al.Reject(al.Conflict)
		}
		if e := apply(s, m); e != nil {
			return e
		}
		s.Data[key] = json.RawMessage("true")
		s.Data["cursor/"+m.Stream], _ = json.Marshal(m.Cursor)
		accepted = true
		return nil
	})
	return accepted && e == nil, e
}

func (h Host) Poll(ctx context.Context, stream string, source Receiver, late time.Duration, apply func(*al.State, Message) error) (bool, error) {
	var cursor string
	if e := h.DB.View(func(s al.State) error {
		if b, ok := s.Data["cursor/"+stream]; ok {
			return json.Unmarshal(b, &cursor)
		}
		return nil
	}); e != nil {
		return false, e
	}
	m, e := source.Next(ctx, cursor)
	if e != nil {
		return false, e
	}
	if m.Stream != stream {
		return false, al.Reject(al.Invalid)
	}
	return h.Accept(m, late, func(s *al.State, m Message) error {
		var current string
		if b, ok := s.Data["cursor/"+stream]; ok {
			if json.Unmarshal(b, &current) != nil {
				return al.Reject(al.Invalid)
			}
		}
		if current != cursor {
			return al.Reject(al.Conflict)
		}
		return apply(s, m)
	})
}
