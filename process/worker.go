package process

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxWorkerFormula = 256 << 10
	maxWorkerInput   = 256 << 10
	maxWorkerOutput  = 512 << 10
)

// WorkerPayload is immutable task input owned by the trusted coordinator.
type WorkerPayload struct {
	TaskHash string
	Nonce    string
	Input    json.RawMessage
}

// Work is one fenced assignment. Clients cannot configure commands, paths,
// permissions, network destinations or execution providers with this value.
type Work struct {
	Binding, PlanHash string
	Formula, Inputs   json.RawMessage
}

type WorkResult struct {
	Binding, PlanHash string
	Outputs           json.RawMessage
}

// WorkerExecutor is supplied by a trusted host. Type and identity checks
// cannot prove semantic correctness of an untrusted executor.
type WorkerExecutor func(context.Context, Work) (WorkResult, error)

func workerDigest(values ...any) string {
	b, _ := json.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// StartWorker binds a single pure computation and its exact input before
// dispatch. It uses the same durable Run record and revision fencing as Tick.
func (h Host) StartWorker(id string, p *al.Plan, inputs al.Inputs, budget int) (Run, error) {
	if h.DB == nil || !waitID(id) || budget < 1 || budget > 16 {
		return Run{}, al.Reject(al.Invalid)
	}
	if err := checkPurePlan(p); err != nil {
		return Run{}, err
	}
	document, e := p.PortableJSON()
	if e != nil {
		return Run{}, e
	}
	if len(document) > maxWorkerFormula {
		return Run{}, al.Reject(al.Limit)
	}
	if inputs == nil {
		inputs = al.Inputs{}
	}
	b, err := json.Marshal(inputs)
	if err != nil {
		return Run{}, al.Reject(al.Invalid)
	}
	if len(b) > maxWorkerInput {
		return Run{}, al.Reject(al.Limit)
	}
	v, err := al.Decode(b)
	if err != nil {
		return Run{}, err
	}
	frozen, ok := v.(al.Inputs)
	if !ok {
		return Run{}, al.Reject(al.Invalid)
	}
	if err = p.ValidateInputs(frozen); err != nil {
		return Run{}, err
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return Run{}, al.Reject(al.Unavailable)
	}
	r := Run{ID: id, Hash: p.Hash(), Status: Queued, Total: 1, Remaining: budget,
		Worker: &WorkerPayload{TaskHash: workerDigest("atomloom/worker-task/v1", id, p.Hash(), json.RawMessage(b)), Nonce: fmt.Sprintf("%x", nonce), Input: b}}
	for _, n := range p.Explain().Nodes {
		r.Versions = append(r.Versions, n.Atom.Key())
	}
	err = h.DB.Update(func(s *al.State) error {
		if _, exists := s.Data["run/"+id]; exists {
			return al.Reject(al.Conflict)
		}
		return put(s, &r)
	})
	return r, err
}

// TickWorker dispatches only the frozen task to the host-provided executor.
// Duration is the maximum execution time and lease length for this attempt.
func (h Host) TickWorker(ctx context.Context, id string, rev uint64, p *al.Plan, fn WorkerExecutor, timeout time.Duration) (Run, error) {
	if h.DB == nil || !waitID(id) || fn == nil || timeout <= 0 || timeout > 30*time.Second {
		return Run{}, al.Reject(al.Invalid)
	}
	return h.tick(ctx, id, rev, p, nil, al.Limits{Timeout: timeout}, fn)
}

func runWorker(ctx context.Context, p *al.Plan, r Run, fn WorkerExecutor) (al.Inputs, error) {
	if err := ctx.Err(); err != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(r.Worker.Nonce) != 32 || len(r.Worker.Input) == 0 || len(r.Worker.Input) > maxWorkerInput ||
		workerDigest("atomloom/worker-task/v1", r.ID, p.Hash(), r.Worker.Input) != r.Worker.TaskHash {
		return nil, al.Reject(al.Conflict)
	}
	formula, e := p.PortableJSON()
	if e != nil {
		return nil, e
	}
	if len(formula) > maxWorkerFormula {
		return nil, al.Reject(al.Limit)
	}
	binding := workerDigest("atomloom/worker-lease/v1", r.Worker.TaskHash, r.Worker.Nonce, r.Revision)
	work := Work{binding, p.Hash(), formula, bytes.Clone(r.Worker.Input)}
	reply, err := fn(ctx, work)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if err != nil {
		switch al.CodeOf(err) {
		case al.Pending, al.Unknown:
			return nil, al.Reject(al.Failed)
		default:
			return nil, err
		}
	}
	if reply.Binding != binding || reply.PlanHash != p.Hash() {
		return nil, al.Reject(al.Conflict)
	}
	if len(reply.Outputs) > maxWorkerOutput {
		return nil, al.Reject(al.Limit)
	}
	raw, err := al.Decode(reply.Outputs)
	if err != nil {
		return nil, err
	}
	out, ok := raw.(al.Inputs)
	expected := p.Explain().Outputs
	if !ok || len(out) != len(expected) {
		return nil, al.Reject(al.Invalid)
	}
	for k, kind := range expected {
		v, ok := out[k]
		if !ok || !al.Matches(kind, v) {
			return nil, al.Reject(al.Invalid)
		}
	}
	return out, nil
}
