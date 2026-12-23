package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

// WorkerReceipt binds a successful slot to its committed local queue admission.
// It is not a completion result, authorization, lease, or attestation.
type WorkerReceipt struct {
	Job        string `json:"job"`
	PlanSHA256 string `json:"plan_sha256"`
	TaskSHA256 string `json:"task_sha256"`
}

// NewQueuedCompiled creates an explicitly separate schedule profile. The
// schedule's result must be an object containing the exact Worker inputs.
// All validation is inert. Both the schedule and the queue use this one Store;
// a successful Tick commits both or neither, without a cross-store handoff.
func NewQueuedCompiled(store al.Store, p *al.Plan, spec Spec, atoms al.Snapshot, config workerqueue.Config, document []byte, workerPlan string, attempts int) (*Runner, error) {
	r, e := NewCompiled(store, p, spec)
	if e != nil {
		return nil, e
	}
	if p.Explain().Outputs["result"] != al.Object {
		return nil, al.Reject(al.Invalid)
	}
	route, e := workerqueue.NewScheduledRoute(store, atoms, config, document, workerPlan, attempts)
	if e != nil {
		return nil, e
	}
	key, e := json.Marshal([]any{"atomloom/scheduled-queue/v1", r.binding, route.Binding()})
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	r.binding = fmt.Sprintf("%x", sha256.Sum256(key))
	r.route = route
	return r, nil
}

func (r *Runner) workerID(s Record) string {
	raw, _ := json.Marshal([]any{"atomloom/scheduled-queue/job/v1", r.binding, s.LastSlot, s.Ticks})
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	return "s" + hash[:63]
}

func (r *Runner) validateWorkerReceipt(record Record, fields al.Inputs) error {
	value, has := fields["worker"]
	if r.route == nil || record.Error != "" {
		if has || record.Worker != nil {
			return al.Reject(al.Conflict)
		}
		return nil
	}
	m, ok := value.(al.Inputs)
	if !has || !ok || len(m) != 3 || record.Worker == nil || record.Ticks < 1 {
		return al.Reject(al.Conflict)
	}
	for _, k := range []string{"job", "plan_sha256", "task_sha256"} {
		if _, ok := m[k].(string); !ok {
			return al.Reject(al.Conflict)
		}
	}
	obj, ok := record.LastResult.(al.Inputs)
	if !ok {
		return al.Reject(al.Conflict)
	}
	prepared, e := r.route.Prepare(context.Background(), r.workerID(record), obj)
	if e != nil {
		return al.Reject(al.Conflict)
	}
	pin := prepared.Snapshot()
	if *record.Worker != (WorkerReceipt{Job: pin.Job, PlanSHA256: pin.PlanHash, TaskSHA256: pin.TaskHash}) {
		return al.Reject(al.Conflict)
	}
	return nil
}
