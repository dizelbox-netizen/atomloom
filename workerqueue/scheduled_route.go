package workerqueue

import (
	"bytes"
	"context"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"time"
)

// ScheduledRoute freezes a trusted, pure, reviewed Worker document and queue
// configuration. Construction never initializes a store. The caller must
// admit a prepared job inside the same Store.Update as its schedule commit.
type ScheduledRoute struct {
	queue         *Queue
	document      []byte
	binding, plan string
	attempts      int
}

// NewScheduledRoute compiles with the trusted stock snapshot, and pins exact
// canonical document, semantic plan, queue configuration, and attempt policy.
func NewScheduledRoute(store al.Store, atoms al.Snapshot, config Config, document []byte, expectedPlan string, attempts int) (*ScheduledRoute, error) {
	if len(expectedPlan) != 64 || attempts < 1 || attempts > maxAttempts || len(document) == 0 || len(document) > maxProposal {
		return nil, al.Reject(al.Invalid)
	}
	pin, e := hex.DecodeString(expectedPlan)
	if e != nil || hex.EncodeToString(pin) != expectedPlan {
		return nil, al.Reject(al.Invalid)
	}
	q, e := configure(store, atoms, nil, config)
	if e != nil {
		return nil, e
	}
	p, canonical, e := compileQueueDocument(atoms, document)
	if e != nil {
		return nil, e
	}
	if e = p.RequirePure(); e != nil {
		return nil, e
	}
	if p.Hash() != expectedPlan {
		return nil, al.Reject(al.Version)
	}
	if len(canonical) > maxProposal {
		return nil, al.Reject(al.Limit)
	}
	binding := fingerprint("atomloom/workerqueue/scheduled-route/v1", q.configHash, expectedPlan, canonical, attempts)
	if binding == "" {
		return nil, al.Reject(al.Invalid)
	}
	return &ScheduledRoute{q, canonical, binding, expectedPlan, attempts}, nil
}

func (r *ScheduledRoute) Binding() string  { return r.binding }
func (r *ScheduledRoute) PlanHash() string { return r.plan }

// ScheduledAdmission contains a validated, detached task and can only be
// committed by the route that prepared it. It is not an execution capability.
type ScheduledAdmission struct {
	route  *ScheduledRoute
	record record
}

func (r *ScheduledRoute) Prepare(ctx context.Context, id string, input al.Inputs) (ScheduledAdmission, error) {
	if r == nil || r.queue == nil {
		return ScheduledAdmission{}, al.Reject(al.Invalid)
	}
	if e := queueCanceled(ctx); e != nil {
		return ScheduledAdmission{}, e
	}
	rec, e := prepareQueueDocument(r.queue.atoms, id, r.document, input, r.attempts)
	if e != nil {
		return ScheduledAdmission{}, e
	}
	if rec.PlanHash != r.plan {
		return ScheduledAdmission{}, al.Reject(al.Version)
	}
	if e = queueCanceled(ctx); e != nil {
		return ScheduledAdmission{}, e
	}
	return ScheduledAdmission{r, rec}, nil
}
func (p ScheduledAdmission) Snapshot() Snapshot { return p.record.Snapshot }

// Commit mutates the supplied owned Store.Update snapshot; it never reenters
// the store or executes a formula. Use only for a transaction on the same
// store supplied to NewScheduledRoute. A non-nil error MUST abort that
// transaction. When absent the queue manifest is created in this transaction.
func (r *ScheduledRoute) Commit(ctx context.Context, state *al.State, p ScheduledAdmission) error {
	if r == nil || r.queue == nil || p.route != r {
		return al.Reject(al.Invalid)
	}
	if e := queueCanceled(ctx); e != nil {
		return e
	}
	return r.queue.admitRecord(state, p.record, true)
}

// validateScheduledIndex rejects an inconsistent existing queue before a
// schedule may commit. Normal SubmitDocument retains its legacy behavior.
// One bounded index scan and at most 32 active record checks; retired markers
// have the existing 65,536 cap. Existing jobs are not recompiled or executed.
func (q *Queue) validateScheduledIndex(s al.State, m manifest) error {
	if _, e := InspectState(s); e != nil {
		return al.Reject(al.Conflict)
	}
	ids := make(map[string]bool, len(m.IDs))
	for _, id := range m.IDs {
		ids[id] = true
	}
	retired := 0
	for key, raw := range s.Data {
		if strings.HasPrefix(key, jobPrefix) {
			id := strings.TrimPrefix(key, jobPrefix)
			if !ids[id] || len(raw) > 2<<20 {
				return al.Reject(al.Conflict)
			}
		} else if strings.HasPrefix(key, retiredPrefix) {
			id := strings.TrimPrefix(key, retiredPrefix)
			retired++
			if retired > maxRetired || !validID(id) || ids[id] || !bytes.Equal(bytes.TrimSpace(raw), []byte("true")) {
				return al.Reject(al.Conflict)
			}
		} else if strings.HasPrefix(key, stateKey+"/") {
			return al.Reject(al.Conflict)
		}
	}
	if retired != m.Retired {
		return al.Reject(al.Conflict)
	}
	for _, id := range m.IDs {
		rec, e := readJob(s, id)
		if e != nil || !validIdentityPin(rec.PlanHash) || !validIdentityPin(rec.TaskHash) {
			return al.Reject(al.Conflict)
		}
		status, e := inspectKnownRecordStatus(rec, time.Time{})
		if e != nil {
			return al.Reject(al.Conflict)
		}
		if _, e = matchKnownRecordIdentity(rec, status, rec.PlanHash, rec.TaskHash); e != nil {
			return al.Reject(al.Conflict)
		}
		if rec.Status == Running {
			if !q.permitted(rec.Node) || !validIdentityPin(rec.Token) {
				return al.Reject(al.Conflict)
			}
		} else if rec.Node != "" || rec.Token != "" {
			return al.Reject(al.Conflict)
		}
		if rec.Status == Succeeded {
			if _, e = InspectResult(s, id); e != nil {
				return al.Reject(al.Conflict)
			}
		} else if !absentResultPayload(rec.Result) {
			return al.Reject(al.Conflict)
		}
		previous := 0
		tokens := map[string]bool{}
		for _, old := range rec.History {
			receipt := old.Receipt
			if !q.permitted(old.Node) || !validIdentityPin(old.Token) || !validIdentityPin(old.Digest) || tokens[old.Token] ||
				old.Token == rec.Token || receipt.Job != id || receipt.Attempt <= previous || receipt.Attempt > rec.Attempt {
				return al.Reject(al.Conflict)
			}
			switch receipt.Status {
			case Retrying, Rejected, Succeeded:
			default:
				return al.Reject(al.Conflict)
			}
			previous = receipt.Attempt
			tokens[old.Token] = true
		}
	}
	return nil
}
