package process

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/event"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

// This separate one-shot profile is never a legacy Run or a provider trigger.
// The Store is trusted and owned by the caller; every method is explicit.
const eventWorkerPrefix = "event-worker/v1/"
const maxEventWorkerRuns = 64
const maxEventWorkerObject = 256 << 10

type EventWorkerStatus string

const (
	EventWorkerArmed    EventWorkerStatus = "armed"
	EventWorkerAccepted EventWorkerStatus = "accepted"
	EventWorkerAdmitted EventWorkerStatus = "admitted"
	EventWorkerCanceled EventWorkerStatus = "canceled"
)

// EventWorkerAdmission records one historical queue admission, not a Worker
// completion, current job existence, authorization, execution lease or result.
type EventWorkerAdmission struct {
	Job        string `json:"job"`
	PlanSHA256 string `json:"plan_sha256"`
	TaskSHA256 string `json:"task_sha256"`
}

type EventWorkerRecord struct {
	ID               string                `json:"id"`
	Binding          string                `json:"binding"`
	EventPlanSHA256  string                `json:"event_plan_sha256"`
	WorkerPlanSHA256 string                `json:"worker_plan_sha256"`
	Source           string                `json:"source"`
	Type             string                `json:"type"`
	NotBefore        time.Time             `json:"not_before"`
	Deadline         time.Time             `json:"deadline"`
	Revision         uint64                `json:"revision"`
	Status           EventWorkerStatus     `json:"status"`
	EventID          string                `json:"event_id,omitempty"`
	EventSHA256      string                `json:"event_sha256,omitempty"`
	Envelope         json.RawMessage       `json:"accepted_envelope,omitempty"`
	Result           json.RawMessage       `json:"worker_inputs,omitempty"`
	Admission        *EventWorkerAdmission `json:"admission,omitempty"`
}

// EventWorkerRoute freezes both plans against the same trusted Snapshot, and
// owns the only Store used for result and queue admission. It does not start a
// Worker, initialize a queue, or execute a handler at construction.
type EventWorkerRoute struct {
	store   al.Store
	clock   al.Clock
	plan    *al.Plan
	worker  *workerqueue.ScheduledRoute
	binding string
}

func eventWorkerSHA(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
func eventWorkerPin(s string) bool {
	b, e := hex.DecodeString(s)
	return len(s) == 64 && e == nil && hex.EncodeToString(b) == s
}
func eventWorkerDigest(values ...any) string { b, _ := json.Marshal(values); return eventWorkerSHA(b) }

func NewEventWorkerRoute(store al.Store, clock al.Clock, atoms al.Snapshot, eventDocument []byte, expectedEventPlan string, config workerqueue.Config, workerDocument []byte, expectedWorkerPlan string, attempts int) (*EventWorkerRoute, error) {
	if store == nil || len(eventDocument) == 0 || len(eventDocument) > maxEventWorkerObject || !eventWorkerPin(expectedEventPlan) {
		return nil, al.Reject(al.Invalid)
	}
	c := al.Compiler{Atoms: atoms}
	bundle, isBundle, e := textdsl.ParseBundleDocumentJSON(eventDocument)
	if e != nil {
		return nil, e
	}
	var p *al.Plan
	if isBundle {
		p, e = bundle.Compile(c)
	} else {
		p, e = c.CompileJSON(eventDocument)
	}
	if e != nil {
		return nil, e
	}
	if e = p.RequirePure(); e != nil {
		return nil, e
	}
	if p.Hash() != expectedEventPlan {
		return nil, al.Reject(al.Version)
	}
	outputs := p.Outputs()
	if len(outputs) != 1 || outputs["result"] != al.Object {
		return nil, al.Reject(al.Invalid)
	}
	w, e := workerqueue.NewScheduledRoute(store, atoms, config, workerDocument, expectedWorkerPlan, attempts)
	if e != nil {
		return nil, e
	}
	portable, e := p.PortableJSON()
	if e != nil {
		return nil, e
	}
	if len(portable) > maxEventWorkerObject {
		return nil, al.Reject(al.Limit)
	}
	binding := eventWorkerDigest("atomloom/event-worker-route/v1", p.Hash(), eventWorkerSHA(portable), w.Binding())
	return &EventWorkerRoute{store, clock, p, w, binding}, nil
}
func (r *EventWorkerRoute) now() time.Time {
	if r.clock != nil {
		return r.clock.Now().UTC()
	}
	return time.Now().UTC()
}
func (r *EventWorkerRoute) ready() bool {
	return r != nil && r.store != nil && r.plan != nil && r.worker != nil
}
func (r *EventWorkerRoute) Binding() string {
	if !r.ready() {
		return ""
	}
	return r.binding
}

func eventWorkerConfig(source, kind string, due, deadline time.Time) error {
	if !utf8.ValidString(source) || !utf8.ValidString(kind) || len(source) > 256 || len(kind) > 128 || due.IsZero() || !deadline.After(due) {
		return al.Reject(al.Invalid)
	}
	probe := event.Envelope{SpecVersion: "1.0", ID: "config", Source: source, Type: kind, Time: due.UTC().Format(time.RFC3339Nano), Data: al.Inputs{}}
	_, e := probe.Object()
	return e
}

// The new profile accepts the closed six-field event envelope. Canonical UTC
// time and typed decoded data, not the order or whitespace of JSON, bind it.
// In particular unrecognized extension attributes are refused, not ignored.
func (r *EventWorkerRoute) canonicalEvent(raw []byte) (event.Envelope, []byte, time.Time, error) {
	var zero event.Envelope
	if len(raw) == 0 || len(raw) > maxEventWorkerObject {
		return zero, nil, time.Time{}, al.Reject(al.Limit)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return zero, nil, time.Time{}, e
	}
	obj, ok := v.(al.Inputs)
	if !ok || len(obj) != 6 {
		return zero, nil, time.Time{}, al.Reject(al.Invalid)
	}
	m, e := event.Parse(obj)
	if e != nil {
		return zero, nil, time.Time{}, e
	}
	if !waitID(m.ID) || len(m.Source) > 256 || len(m.Type) > 128 {
		return zero, nil, time.Time{}, al.Reject(al.Invalid)
	}
	if e = r.plan.ValidateInputs(m.Data); e != nil {
		return zero, nil, time.Time{}, e
	}
	at, e := time.Parse(time.RFC3339Nano, m.Time)
	if e != nil {
		return zero, nil, time.Time{}, al.Reject(al.Invalid)
	}
	at = at.UTC()
	m.Time = at.Format(time.RFC3339Nano)
	canonical, e := json.Marshal(m)
	if e != nil {
		return zero, nil, time.Time{}, al.Reject(al.Invalid)
	}
	if len(canonical) > maxEventWorkerObject {
		return zero, nil, time.Time{}, al.Reject(al.Limit)
	}
	return m, canonical, at, nil
}
func (r *EventWorkerRoute) jobID(x EventWorkerRecord) string {
	h := eventWorkerDigest("atomloom/event-worker-queue/job/v1", r.binding, x.ID, x.Source, x.Type, x.NotBefore.UTC().Format(time.RFC3339Nano), x.Deadline.UTC().Format(time.RFC3339Nano), x.EventID, x.EventSHA256)
	return "e" + h[:63]
}
func (r *EventWorkerRoute) prepare(ctx context.Context, x EventWorkerRecord) (workerqueue.ScheduledAdmission, error) {
	v, e := al.Decode(x.Result)
	if e != nil {
		return workerqueue.ScheduledAdmission{}, e
	}
	obj, ok := v.(al.Inputs)
	if !ok {
		return workerqueue.ScheduledAdmission{}, al.Reject(al.Invalid)
	}
	canonical, e := json.Marshal(obj)
	if e != nil || !bytes.Equal(canonical, x.Result) {
		return workerqueue.ScheduledAdmission{}, al.Reject(al.Conflict)
	}
	return r.worker.Prepare(ctx, r.jobID(x), obj)
}
func eventWorkerReceipt(p workerqueue.ScheduledAdmission) EventWorkerAdmission {
	pin := p.Snapshot()
	return EventWorkerAdmission{pin.Job, pin.PlanHash, pin.TaskHash}
}

// read validates the profile record, including reconstructing the exact Worker
// task pin from the committed worker inputs. No queue job is claimed or read.
func (r *EventWorkerRoute) read(s al.State, id string) (EventWorkerRecord, []byte, error) {
	var x EventWorkerRecord
	raw := s.Data[eventWorkerPrefix+id]
	if len(raw) == 0 || len(raw) > maxEventWorkerObject+4096 || json.Unmarshal(raw, &x) != nil || x.ID != id || !waitID(id) {
		return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
	}
	x.NotBefore = x.NotBefore.UTC()
	x.Deadline = x.Deadline.UTC()
	canonical, e := json.Marshal(x)
	if e != nil || !bytes.Equal(canonical, raw) {
		return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
	}
	if x.Binding != r.binding || x.EventPlanSHA256 != r.plan.Hash() || x.WorkerPlanSHA256 != r.worker.PlanHash() {
		return EventWorkerRecord{}, nil, al.Reject(al.Version)
	}
	if e = eventWorkerConfig(x.Source, x.Type, x.NotBefore, x.Deadline); e != nil {
		return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
	}
	hasEvent := x.EventID != ""
	if hasEvent {
		if !waitID(x.EventID) || !eventWorkerPin(x.EventSHA256) {
			return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
		}
	} else if x.EventSHA256 != "" {
		return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
	}
	switch x.Status {
	case EventWorkerArmed:
		if x.Revision != 1 || hasEvent || len(x.Envelope) != 0 || len(x.Result) != 0 || x.Admission != nil {
			return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
		}
	case EventWorkerAccepted:
		if x.Revision != 2 || !hasEvent || len(x.Envelope) == 0 || len(x.Result) != 0 || x.Admission != nil {
			return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
		}
		m, body, at, e := r.canonicalEvent(x.Envelope)
		if e != nil || !bytes.Equal(body, x.Envelope) || m.ID != x.EventID || m.Source != x.Source || m.Type != x.Type || at.Before(x.NotBefore) || !at.Before(x.Deadline) || eventWorkerSHA(body) != x.EventSHA256 {
			return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
		}
	case EventWorkerAdmitted:
		if x.Revision != 3 || !hasEvent || len(x.Envelope) != 0 || len(x.Result) == 0 || len(x.Result) > maxEventWorkerObject || x.Admission == nil {
			return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
		}
		p, e := r.prepare(context.Background(), x)
		if e != nil || *x.Admission != eventWorkerReceipt(p) {
			return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
		}
	case EventWorkerCanceled:
		if (hasEvent && x.Revision != 3) || (!hasEvent && x.Revision != 2) || len(x.Envelope) != 0 || len(x.Result) != 0 || x.Admission != nil {
			return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
		}
	default:
		return EventWorkerRecord{}, nil, al.Reject(al.Conflict)
	}
	return x, bytes.Clone(raw), nil
}
func eventWorkerWrite(s *al.State, x EventWorkerRecord) error {
	if s == nil || s.Data == nil {
		return al.Reject(al.Invalid)
	}
	b, e := json.Marshal(x)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > maxEventWorkerObject+4096 {
		return al.Reject(al.Limit)
	}
	s.Data[eventWorkerPrefix+x.ID] = b
	return nil
}

func (r *EventWorkerRoute) Get(id string) (EventWorkerRecord, error) {
	if !r.ready() || !waitID(id) {
		return EventWorkerRecord{}, al.Reject(al.Invalid)
	}
	var x EventWorkerRecord
	e := r.store.View(func(s al.State) error { var e error; x, _, e = r.read(s, id); return e })
	return x, e
}

// Arm only stores reviewed pins and event constraints. At most 64 lifetime
// route IDs in one store; there is intentionally no automatic deletion/reuse.
// A Store error can occur after publication; inspect Get with identical pins.
func (r *EventWorkerRoute) Arm(id, source, kind string, notBefore, deadline time.Time) (EventWorkerRecord, error) {
	if !r.ready() || !waitID(id) {
		return EventWorkerRecord{}, al.Reject(al.Invalid)
	}
	if e := eventWorkerConfig(source, kind, notBefore, deadline); e != nil {
		return EventWorkerRecord{}, e
	}
	if !deadline.After(r.now()) {
		return EventWorkerRecord{}, al.Reject(al.Invalid)
	}
	x := EventWorkerRecord{ID: id, Binding: r.binding, EventPlanSHA256: r.plan.Hash(), WorkerPlanSHA256: r.worker.PlanHash(), Source: source, Type: kind, NotBefore: notBefore.UTC(), Deadline: deadline.UTC(), Revision: 1, Status: EventWorkerArmed}
	e := r.store.Update(func(s *al.State) error {
		if _, ok := s.Data[eventWorkerPrefix+id]; ok {
			return al.Reject(al.Conflict)
		}
		n := 0
		for k := range s.Data {
			if strings.HasPrefix(k, eventWorkerPrefix) {
				if !waitID(strings.TrimPrefix(k, eventWorkerPrefix)) {
					return al.Reject(al.Conflict)
				}
				n++
				if n >= maxEventWorkerRuns {
					return al.Reject(al.Limit)
				}
			}
		}
		if !deadline.After(r.now()) {
			return al.Reject(al.Conflict)
		}
		return eventWorkerWrite(s, x)
	})
	if e != nil {
		return EventWorkerRecord{}, e
	}
	return x, nil
}

var eventWorkerNoWrite = errors.New("exact event-worker replay")

// Signal trusts only the explicitly authenticated caller. The event is not a
// credential. Exact accepted replay is read-only, even after admission or cancel.
// A post-publication Store error is unknown; inspect Get or replay exactly.
func (r *EventWorkerRoute) Signal(id string, rev uint64, raw []byte) (x EventWorkerRecord, accepted bool, err error) {
	if !r.ready() || !waitID(id) {
		return x, false, al.Reject(al.Invalid)
	}
	m, body, at, e := r.canonicalEvent(raw)
	if e != nil {
		return x, false, e
	}
	digest := eventWorkerSHA(body)
	err = r.store.Update(func(s *al.State) error {
		var e error
		x, _, e = r.read(*s, id)
		if e != nil {
			return e
		}
		if m.Source != x.Source || m.Type != x.Type {
			return al.Reject(al.Denied)
		}
		if x.EventID != "" {
			if x.EventID == m.ID && x.EventSHA256 == digest {
				return eventWorkerNoWrite
			}
			return al.Reject(al.Conflict)
		}
		if rev != x.Revision || x.Status != EventWorkerArmed {
			return al.Reject(al.Conflict)
		}
		now := r.now()
		if now.Before(x.NotBefore) || !now.Before(x.Deadline) || at.Before(x.NotBefore) || at.After(now) {
			return al.Reject(al.Conflict)
		}
		x.EventID = m.ID
		x.EventSHA256 = digest
		x.Envelope = body
		x.Status = EventWorkerAccepted
		x.Revision++
		return eventWorkerWrite(s, x)
	})
	if errors.Is(err, eventWorkerNoWrite) {
		return x, false, nil
	}
	if err != nil {
		return EventWorkerRecord{}, false, err
	}
	return x, true, nil
}

// Advance executes only the pure pinned event plan with bounded local limits.
// Explicit digest and revision fence accepted input. On a successful commit,
// one result+receipt and one queue admission are persisted atomically. A
// concurrent loser may receive Conflict and retry; pure evaluation is not
// exactly once. Precommit/callback failures do not commit this invocation.
// A Store error after publishing its transaction (or lost reply) is unknown:
// read Get or retry with exactly the same accepted digest and route pins.
func (r *EventWorkerRoute) Advance(ctx context.Context, id string, rev uint64, expectedEventSHA256 string) (EventWorkerRecord, bool, error) {
	if !r.ready() || !waitID(id) || !eventWorkerPin(expectedEventSHA256) || ctx == nil {
		return EventWorkerRecord{}, false, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return EventWorkerRecord{}, false, al.Reject(al.Canceled)
	}
	var x EventWorkerRecord
	var before []byte
	e := r.store.View(func(s al.State) error { var e error; x, before, e = r.read(s, id); return e })
	if e != nil {
		return EventWorkerRecord{}, false, e
	}
	if x.EventSHA256 != expectedEventSHA256 {
		return EventWorkerRecord{}, false, al.Reject(al.Conflict)
	}
	if x.Status == EventWorkerAdmitted {
		return x, false, nil
	}
	if x.Status != EventWorkerAccepted || x.Revision != rev {
		return EventWorkerRecord{}, false, al.Reject(al.Conflict)
	}
	m, _, _, e := r.canonicalEvent(x.Envelope)
	if e != nil {
		return EventWorkerRecord{}, false, e
	}
	out, e := r.plan.Execute(ctx, m.Data, al.Limits{Steps: 10000, Bytes: 4 << 20, Timeout: 3 * time.Second})
	if ctx.Err() != nil {
		return EventWorkerRecord{}, false, al.Reject(al.Canceled)
	}
	if e != nil {
		return EventWorkerRecord{}, false, e
	}
	obj, ok := out["result"].(al.Inputs)
	if !ok || len(out) != 1 {
		return EventWorkerRecord{}, false, al.Reject(al.Invalid)
	}
	result, e := json.Marshal(obj)
	if e != nil {
		return EventWorkerRecord{}, false, al.Reject(al.Invalid)
	}
	if len(result) > maxEventWorkerObject {
		return EventWorkerRecord{}, false, al.Reject(al.Limit)
	}
	x.Result = result
	p, e := r.prepare(ctx, x)
	if e != nil {
		return EventWorkerRecord{}, false, e
	}
	receipt := eventWorkerReceipt(p)
	x.Admission = &receipt
	x.Envelope = nil
	x.Status = EventWorkerAdmitted
	x.Revision++
	e = r.store.Update(func(s *al.State) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if !bytes.Equal(before, s.Data[eventWorkerPrefix+id]) {
			return al.Reject(al.Conflict)
		}
		if e := r.worker.Commit(ctx, s, p); e != nil {
			return e
		}
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		return eventWorkerWrite(s, x)
	})
	if e != nil {
		return EventWorkerRecord{}, false, e
	}
	return x, true, nil
}

// Cancel only an armed/accepted route, before admission. No Worker cancellation
// is implied. As with Signal, this is an explicit trusted host action.
// If Store reports an uncertain failure, inspect Get before any further action.
func (r *EventWorkerRoute) Cancel(id string, rev uint64) (EventWorkerRecord, error) {
	if !r.ready() || !waitID(id) {
		return EventWorkerRecord{}, al.Reject(al.Invalid)
	}
	var x EventWorkerRecord
	e := r.store.Update(func(s *al.State) error {
		var e error
		x, _, e = r.read(*s, id)
		if e != nil {
			return e
		}
		if x.Revision != rev || (x.Status != EventWorkerArmed && x.Status != EventWorkerAccepted) {
			return al.Reject(al.Conflict)
		}
		x.Status = EventWorkerCanceled
		x.Envelope = nil
		x.Revision++
		return eventWorkerWrite(s, x)
	})
	if e != nil {
		return EventWorkerRecord{}, e
	}
	return x, nil
}
