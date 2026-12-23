package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const WorkerServiceStatusMaxBytes = 64 << 10

// WorkerServiceResultReceipt describes a stored canonical JSON result without
// returning its body. The output contract is reported once at the root.
type WorkerServiceResultReceipt struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}
type WorkerServiceJobObservation struct {
	Ordinal       int                         `json:"ordinal"`
	Tick          int64                       `json:"tick"`
	Slot          int64                       `json:"slot"`
	Job           string                      `json:"job"`
	PlanSHA256    string                      `json:"plan_sha256"`
	TaskSHA256    string                      `json:"task_sha256"`
	Status        workerqueue.Status          `json:"status"`
	Attempt       int                         `json:"attempt"`
	MaxAttempts   int                         `json:"max_attempts"`
	Code          *al.Code                    `json:"code"`
	DeadlineKind  string                      `json:"deadline_kind"`
	Deadline      *time.Time                  `json:"deadline"`
	ResultReceipt *WorkerServiceResultReceipt `json:"result_receipt"`
}
type WorkerServiceStatusReport struct {
	Schema            int                           `json:"schema"`
	Observation       string                        `json:"observation"`
	StoreRevision     string                        `json:"store_revision"`
	MaxSlots          int64                         `json:"max_slots"`
	Ticks             int64                         `json:"ticks"`
	Succeeded         int64                         `json:"schedule_succeeded"`
	Failed            int64                         `json:"schedule_failed"`
	LastSlot          *int64                        `json:"last_slot"`
	NextDue           *int64                        `json:"next_due"`
	LastScheduleError *al.Code                      `json:"last_schedule_error"`
	Admitted          int                           `json:"admitted"`
	WorkerSucceeded   int                           `json:"worker_succeeded"`
	WorkerRejected    int                           `json:"worker_rejected"`
	WorkerCanceled    int                           `json:"worker_canceled"`
	WorkerPending     int                           `json:"worker_pending"`
	TargetSettled     bool                          `json:"target_settled"`
	WorkerOutputPorts al.Ports                      `json:"worker_output_ports"`
	Jobs              []WorkerServiceJobObservation `json:"jobs"`
}

// InspectWorkerService accepts one already-read committed State from a
// trusted owner's private store. It never opens, initializes, repairs or
// changes a store and never executes a plan or consults a clock. Stored
// deadlines are observed data, not a classification of liveness or expiry.
func InspectWorkerService(ctx context.Context, st al.State, p *al.Plan, spec Spec, atoms al.Snapshot,
	cfg workerqueue.Config, doc []byte, workerPlan string, attempts int, node string, target int64) (WorkerServiceStatusReport, error) {
	var zero WorkerServiceStatusReport
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	if st.Revision == 0 {
		return zero, serviceConflict()
	}
	w, e := configureWorkerService(ctx, &al.Memory{}, p, spec, atoms, cfg, doc, workerPlan, attempts, node, target, nil)
	if e != nil {
		return zero, e
	}
	v, e := w.store.inspect(st)
	if e != nil {
		return zero, e
	}
	wp, e := textdsl.CompileDocumentJSON(doc, al.Compiler{Atoms: atoms})
	if e != nil || wp.Hash() != workerPlan || wp.RequirePure() != nil {
		return zero, serviceConflict()
	}
	ports := wp.Outputs()
	if ports == nil {
		ports = al.Ports{}
	}
	out := WorkerServiceStatusReport{Schema: 1, Observation: "committed_store_snapshot", StoreRevision: strconv.FormatUint(st.Revision, 10),
		MaxSlots: target, Ticks: v.record.Ticks, Succeeded: v.record.Succeeded, Failed: v.record.Failed, Admitted: len(v.status),
		WorkerOutputPorts: ports, Jobs: make([]WorkerServiceJobObservation, 0, len(v.status))}
	if v.ready {
		// Validate persisted numeric bounds before projecting timestamps.
		if v.record.LastSlot < 0 || v.record.LastSlot > 253402300799 || v.record.NextDue <= v.record.LastSlot || v.record.NextDue > 253402300799+30*24*3600 {
			return zero, serviceConflict()
		}
		out.LastSlot = &v.record.LastSlot
		out.NextDue = &v.record.NextDue
		if v.record.Error != "" {
			if al.CodeOf(al.Reject(v.record.Error)) != v.record.Error {
				return zero, serviceConflict()
			}
			out.LastScheduleError = &v.record.Error
		}
	}
	for i, status := range v.status {
		if ctx.Err() != nil {
			return zero, al.Reject(al.Canceled)
		}
		a := v.marker.Admissions[i]
		j := WorkerServiceJobObservation{Ordinal: i + 1, Tick: a.Tick, Slot: a.Slot, Job: a.Pin.Job,
			PlanSHA256: a.Pin.PlanSHA256, TaskSHA256: a.Pin.TaskSHA256, Status: status.Status, Attempt: status.Attempt,
			MaxAttempts: status.MaxAttempts, DeadlineKind: "none"}
		if status.Code != "" {
			code := status.Code
			j.Code = &code
		}
		switch status.Status {
		case workerqueue.Queued:
			out.WorkerPending++
		case workerqueue.Running:
			out.WorkerPending++
			j.DeadlineKind = "lease_until"
			j.Deadline = status.Deadline
		case workerqueue.Retrying:
			out.WorkerPending++
			j.DeadlineKind = "retry_due"
			j.Deadline = status.Deadline
		case workerqueue.Rejected:
			out.WorkerRejected++
		case workerqueue.Canceled:
			out.WorkerCanceled++
		case workerqueue.Succeeded:
			out.WorkerSucceeded++
			r, e := workerqueue.InspectPinnedResult(st, j.Job, j.PlanSHA256, j.TaskSHA256)
			if e != nil || r.Attempt != j.Attempt || len(r.Result) != len(ports) {
				return zero, serviceConflict()
			}
			for key, kind := range ports {
				value, ok := r.Result[key]
				if !ok || !al.Matches(kind, value) {
					return zero, serviceConflict()
				}
			}
			raw, e := json.Marshal(r.Result)
			if e != nil || len(raw) > 512<<10 {
				return zero, serviceConflict()
			}
			sum := sha256.Sum256(raw)
			j.ResultReceipt = &WorkerServiceResultReceipt{int64(len(raw)), hex.EncodeToString(sum[:])}
		default:
			return zero, serviceConflict()
		}
		if (j.DeadlineKind == "none") != (j.Deadline == nil) {
			return zero, serviceConflict()
		}
		out.Jobs = append(out.Jobs, j)
	}
	out.TargetSettled = out.Ticks == target && out.WorkerPending == 0
	if out.Admitted != out.WorkerPending+out.WorkerSucceeded+out.WorkerRejected+out.WorkerCanceled {
		return zero, serviceConflict()
	}
	raw, e := json.Marshal(out)
	if e != nil || len(raw) > WorkerServiceStatusMaxBytes {
		return zero, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return zero, al.Reject(al.Canceled)
	}
	return out, nil
}
