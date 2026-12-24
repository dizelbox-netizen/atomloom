package process

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

// LocalWorkerQueueConfig is the fixed CLI local-v1 queue profile. Each
// call returns a new configuration, never a queue or an initialized store.
func LocalWorkerQueueConfig() workerqueue.Config {
	return workerqueue.Config{Nodes: []string{"local-a", "local-b"}, Lease: 20 * time.Second, RetryDelay: time.Second}
}

// EventWorkerReviewDocument pins caller-supplied raw document bytes and a
// separately supplied semantic plan. No document path or state is accepted.
type EventWorkerReviewDocument struct {
	Document                   []byte
	DocumentSHA256, PlanSHA256 string
}
type EventWorkerReviewTrigger struct {
	Source    string `json:"source"`
	Type      string `json:"type"`
	NotBefore string `json:"not_before"`
	Deadline  string `json:"deadline"`
}
type EventWorkerReviewPlan struct {
	DocumentSHA256 string   `json:"document_sha256"`
	PlanSHA256     string   `json:"plan_sha256"`
	Inputs         al.Ports `json:"inputs"`
	Outputs        al.Ports `json:"outputs"`
}
type EventWorkerReview struct {
	Schema          int                      `json:"schema"`
	Binding         string                   `json:"binding"`
	QueueProfile    string                   `json:"queue_profile"`
	Attempts        int                      `json:"attempts"`
	Event           EventWorkerReviewPlan    `json:"event"`
	Worker          EventWorkerReviewPlan    `json:"worker"`
	RouteSpecJSON   string                   `json:"route_spec_json"`
	RouteSpecSHA256 string                   `json:"route_spec_sha256"`
	Trigger         EventWorkerReviewTrigger `json:"trigger"`
}

// Keep the same bounded timestamp grammar as the explicit CLI arm command.
// Review checks the declared window only; it does not consult the real clock
// or claim that a future arm (which checks current time) will succeed.
var eventWorkerReviewTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func eventWorkerReviewAt(raw string) (time.Time, error) {
	if len(raw) > 35 || !eventWorkerReviewTimestamp.MatchString(raw) {
		return time.Time{}, al.Reject(al.Invalid)
	}
	at, e := time.Parse(time.RFC3339Nano, raw)
	if e != nil || at.Year() < 1 || at.UTC().Year() < 1 || at.UTC().Year() > 9999 {
		return time.Time{}, al.Reject(al.Invalid)
	}
	return at.UTC(), nil
}

// This store deliberately cannot read or commit anything. Track unexpected
// access so a future accidental call cannot turn construction into a review.
type eventWorkerReviewStore struct{ calls int }

func (s *eventWorkerReviewStore) View(func(al.State) error) error {
	s.calls++
	return al.Reject(al.Denied)
}
func (s *eventWorkerReviewStore) Update(func(*al.State) error) error {
	s.calls++
	return al.Reject(al.Denied)
}

// ReviewEventWorkerRoute compiles a pinned event/Worker pair using the same
// constructor and local-v1 configuration as the explicit CLI route lifecycle.
// This is review only, not an authorization, arm, queue admission, execution,
// guarantee of payload compatibility, or binding of the trigger declaration.
func ReviewEventWorkerRoute(ctx context.Context, atoms al.Snapshot, event, worker EventWorkerReviewDocument, attempts int, trigger EventWorkerReviewTrigger) (EventWorkerReview, error) {
	var zero EventWorkerReview
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	if attempts < 1 || attempts > 16 {
		return zero, al.Reject(al.Invalid)
	}
	for _, d := range []EventWorkerReviewDocument{event, worker} {
		if len(d.Document) > maxEventWorkerObject {
			return zero, al.Reject(al.Limit)
		}
		if len(d.Document) == 0 || !eventWorkerPin(d.DocumentSHA256) || !eventWorkerPin(d.PlanSHA256) {
			return zero, al.Reject(al.Invalid)
		}
		if eventWorkerSHA(d.Document) != d.DocumentSHA256 {
			return zero, al.Reject(al.Conflict)
		}
	}
	due, e := eventWorkerReviewAt(trigger.NotBefore)
	if e != nil {
		return zero, e
	}
	deadline, e := eventWorkerReviewAt(trigger.Deadline)
	if e != nil {
		return zero, e
	}
	if e = eventWorkerConfig(trigger.Source, trigger.Type, due, deadline); e != nil {
		return zero, e
	}
	guard := &eventWorkerReviewStore{}
	route, e := NewEventWorkerRoute(guard, nil, atoms, event.Document, event.PlanSHA256, LocalWorkerQueueConfig(), worker.Document, worker.PlanSHA256, attempts)
	if guard.calls != 0 {
		return zero, al.Reject(al.Denied)
	}
	if e != nil {
		return zero, e
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	// Project the Worker ports by compiling the same flat or bundle JSON
	// profile already admitted by NewScheduledRoute; compare its pinned hash.
	compiler := al.Compiler{Atoms: atoms}
	bundle, isBundle, e := textdsl.ParseBundleDocumentJSON(worker.Document)
	if e != nil {
		return zero, e
	}
	var wp *al.Plan
	if isBundle {
		wp, e = bundle.Compile(compiler)
	} else {
		wp, e = compiler.CompileJSON(worker.Document)
	}
	if e != nil {
		return zero, e
	}
	if e = wp.RequirePure(); e != nil {
		return zero, e
	}
	if wp.Hash() != worker.PlanSHA256 || wp.Hash() != route.worker.PlanHash() {
		return zero, al.Reject(al.Version)
	}
	// Compact seven-field route spec matches the CLI review reader. Trigger
	// and raw documents are not part of this exported specification.
	spec, e := json.Marshal(al.Inputs{
		"schema": 1, "queue_profile": "local-v1", "attempts": attempts,
		"event_sha256": event.DocumentSHA256, "event_plan_sha256": event.PlanSHA256,
		"worker_sha256": worker.DocumentSHA256, "worker_plan_sha256": worker.PlanSHA256,
	})
	if e != nil {
		return zero, al.Reject(al.Failed)
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	return EventWorkerReview{
		Schema: 1, Binding: route.Binding(), QueueProfile: "local-v1", Attempts: attempts,
		Event:         EventWorkerReviewPlan{event.DocumentSHA256, event.PlanSHA256, route.plan.Inputs(), route.plan.Outputs()},
		Worker:        EventWorkerReviewPlan{worker.DocumentSHA256, worker.PlanSHA256, wp.Inputs(), wp.Outputs()},
		RouteSpecJSON: string(spec), RouteSpecSHA256: eventWorkerSHA(spec), Trigger: trigger,
	}, nil
}
