// Package workerqueue coordinates bounded, pure work in one owner-run local
// coordinator. Node IDs are local caller assertions, not authentication.
package workerqueue

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const (
	stateKey      = "workerqueue/v1"
	jobPrefix     = stateKey + "/job/"
	retiredPrefix = stateKey + "/retired/"
	maxRetired    = 65536
	maxJobs       = 32
	maxNodes      = 32
	maxAttempts   = 16
	maxProposal   = 256 << 10
	maxInput      = 256 << 10
	maxOutput     = 512 << 10
)

var unchanged = errors.New("no queue changes")

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Retrying  Status = "retrying"
	Succeeded Status = "succeeded"
	Rejected  Status = "rejected"
	Canceled  Status = "canceled"
)

type Config struct {
	Nodes      []string
	Lease      time.Duration
	RetryDelay time.Duration
}

type Queue struct {
	db         al.Store
	atoms      al.Snapshot
	clock      al.Clock
	config     Config
	configHash string
}

type Assignment struct {
	Job, Node, Token, PlanHash, TaskHash string
	Attempt                              int
	LeaseUntil                           time.Time
	Formula, Inputs                      json.RawMessage
}

type Completion struct {
	Token, PlanHash, TaskHash string
	Attempt                   int
	Outputs                   json.RawMessage
	Error                     al.Code
}

type Receipt struct {
	Job     string
	Attempt int
	Status  Status
	Error   al.Code
	Due     time.Time
}

type Snapshot struct {
	Job, PlanHash, TaskHash     string
	Attempt, MaxAttempts        int
	Status                      Status
	Error                       al.Code
	Due, LeaseUntil, TerminalAt time.Time
	Result                      json.RawMessage `json:",omitempty"`
}

type manifest struct {
	ConfigHash string
	IDs        []string
	Retired    int `json:",omitempty"`
}

type settled struct {
	Token, Node, Digest string
	Receipt             Receipt
}

type record struct {
	Snapshot
	Node, Token     string
	Formula, Inputs json.RawMessage `json:",omitempty"`
	History         []settled
}

func fingerprint(values ...any) string {
	raw, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

func validID(s string) bool {
	return len(s) <= 64 && !strings.Contains(s, ".") && al.ValidOperationKey(s+"@1.0.0")
}

func writeRecord(s *al.State, k string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	s.Data[k] = b
	return nil
}

func configure(store al.Store, atoms al.Snapshot, clock al.Clock, c Config) (*Queue, error) {
	if store == nil || len(c.Nodes) == 0 || len(c.Nodes) > maxNodes || c.Lease <= 0 ||
		c.Lease > 30*time.Second || c.RetryDelay <= 0 || c.RetryDelay > time.Minute {
		return nil, al.Reject(al.Invalid)
	}
	c.Nodes = slices.Clone(c.Nodes)
	slices.Sort(c.Nodes)
	for i, n := range c.Nodes {
		if !validID(n) || i > 0 && n == c.Nodes[i-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	if clock == nil {
		clock = al.RealClock{}
	}
	return &Queue{db: store, atoms: atoms, clock: clock, config: c, configHash: fingerprint("atomloom/workerqueue/config/v1", c)}, nil
}

func New(store al.Store, atoms al.Snapshot, clock al.Clock, c Config) (*Queue, error) {
	q, e := configure(store, atoms, clock, c)
	if e != nil {
		return nil, e
	}
	e = store.Update(func(s *al.State) error {
		if _, ok := s.Data[stateKey]; ok {
			if _, e := q.readManifest(*s); e != nil {
				return e
			}
			return unchanged
		}
		return writeRecord(s, stateKey, manifest{ConfigHash: q.configHash, IDs: []string{}})
	})
	if e != nil && e != unchanged {
		return nil, e
	}
	return q, nil
}

// OpenExisting verifies the configuration of a previously initialized queue.
// It reads only and does not create a queue in an unrelated store.
func OpenExisting(store al.Store, atoms al.Snapshot, clock al.Clock, c Config) (*Queue, error) {
	q, e := configure(store, atoms, clock, c)
	if e != nil {
		return nil, e
	}
	e = store.View(func(s al.State) error {
		if _, found := s.Data[stateKey]; !found {
			return al.Reject(al.Unavailable)
		}
		if _, e := q.readManifest(s); e != nil {
			return e
		}
		_, e := InspectState(s)
		return e
	})
	if e != nil {
		return nil, e
	}
	return q, nil
}

func (q *Queue) readManifest(s al.State) (manifest, error) {
	var m manifest
	if e := json.Unmarshal(s.Data[stateKey], &m); e != nil || m.ConfigHash != q.configHash || len(m.IDs) > maxJobs || m.Retired < 0 || m.Retired > maxRetired {
		return manifest{}, al.Reject(al.Conflict)
	}
	return m, nil
}

func readJob(s al.State, id string) (record, error) {
	raw, exists := s.Data[jobPrefix+id]
	if !exists {
		return record{}, al.Reject(al.Unavailable)
	}
	var r record
	if e := json.Unmarshal(raw, &r); e != nil || r.Job != id || r.Attempt < 0 || r.Attempt > r.MaxAttempts ||
		r.MaxAttempts < 1 || r.MaxAttempts > maxAttempts || len(r.History) > r.Attempt {
		return record{}, al.Reject(al.Conflict)
	}
	return r, nil
}

func (q *Queue) permitted(node string) bool {
	_, ok := slices.BinarySearch(q.config.Nodes, node)
	return ok
}

func queueCanceled(ctx context.Context) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	return nil
}

func (q *Queue) Submit(ctx context.Context, id string, f al.Formula, inputs al.Inputs, attempts int) (Snapshot, error) {
	raw, e := json.Marshal(f)
	if e != nil {
		return Snapshot{}, al.Reject(al.Invalid)
	}
	return q.SubmitDocument(ctx, id, raw, inputs, attempts)
}

// SubmitDocument accepts one formula or a self-contained pure bundle. The
// coordinator freezes the complete canonical document, including its
// local definitions, rather than saving an entry that can't replay alone.
func (q *Queue) SubmitDocument(ctx context.Context, id string, document []byte, inputs al.Inputs, attempts int) (Snapshot, error) {
	if e := queueCanceled(ctx); e != nil {
		return Snapshot{}, e
	}
	r, e := prepareQueueDocument(q.atoms, id, document, inputs, attempts)
	if e != nil {
		return Snapshot{}, e
	}
	e = q.db.Update(func(s *al.State) error {
		if e := queueCanceled(ctx); e != nil {
			return e
		}
		return q.admitRecord(s, r, false)
	})
	if e != nil {
		return Snapshot{}, e
	}
	return r.Snapshot, nil
}

// admitRecord mutates only the caller's private transaction snapshot. The
// ordinary SubmitDocument path always requires an initialized manifest.
func (q *Queue) admitRecord(s *al.State, r record, initialize bool) error {
	if s == nil || s.Data == nil {
		return al.Reject(al.Invalid)
	}
	id := r.Job
	var m manifest
	if _, exists := s.Data[stateKey]; !exists && initialize {
		// Do not adopt orphaned or retired queue state.
		for key := range s.Data {
			if strings.HasPrefix(key, stateKey+"/") {
				return al.Reject(al.Conflict)
			}
		}
		m = manifest{ConfigHash: q.configHash, IDs: []string{}}
	} else {
		var e error
		m, e = q.readManifest(*s)
		if e != nil {
			return e
		}
		if initialize {
			if e = q.validateScheduledIndex(*s, m); e != nil {
				return e
			}
		}
	}
	if _, ok := s.Data[jobPrefix+id]; ok {
		return al.Reject(al.Conflict)
	}
	if _, retired := s.Data[retiredPrefix+id]; retired {
		return al.Reject(al.Conflict)
	}
	if len(m.IDs) >= maxJobs {
		return al.Reject(al.Limit)
	}
	if e := writeRecord(s, jobPrefix+id, r); e != nil {
		return e
	}
	m.IDs = append(m.IDs, id)
	return writeRecord(s, stateKey, m)
}

// CheckDocument validates the same admission as SubmitDocument but never
// reads or mutates a queue. It does not check queue-local availability.
func CheckDocument(ctx context.Context, atoms al.Snapshot, id string, doc []byte, inputs al.Inputs, attempts int) (Snapshot, error) {
	if e := queueCanceled(ctx); e != nil {
		return Snapshot{}, e
	}
	r, e := prepareQueueDocument(atoms, id, doc, inputs, attempts)
	if e != nil {
		return Snapshot{}, e
	}
	if e = queueCanceled(ctx); e != nil {
		return Snapshot{}, e
	}
	return r.Snapshot, nil
}

func prepareQueueDocument(atoms al.Snapshot, id string, document []byte, inputs al.Inputs, attempts int) (record, error) {
	if !validID(id) || attempts < 1 || attempts > maxAttempts {
		return record{}, al.Reject(al.Invalid)
	}
	if len(document) > maxProposal {
		return record{}, al.Reject(al.Limit)
	}
	p, raw, e := compileQueueDocument(atoms, document)
	if e != nil {
		return record{}, e
	}
	if len(raw) > maxProposal {
		return record{}, al.Reject(al.Limit)
	}

	if inputs == nil {
		inputs = al.Inputs{}
	}
	in, e := json.Marshal(inputs)
	if e != nil {
		return record{}, al.Reject(al.Invalid)
	}
	if len(in) > maxInput {
		return record{}, al.Reject(al.Limit)
	}
	v, e := al.Decode(in)
	if e != nil {
		return record{}, e
	}
	input, ok := v.(al.Inputs)
	if !ok {
		return record{}, al.Reject(al.Invalid)
	}
	if e = p.ValidateInputs(input); e != nil {
		return record{}, e
	}
	r := record{Snapshot: Snapshot{Job: id, PlanHash: p.Hash(), MaxAttempts: attempts, Status: Queued},
		Formula: raw, Inputs: in}
	r.TaskHash = fingerprint("atomloom/workerqueue/task/v1", id, p.Hash(), r.Formula, r.Inputs, attempts)
	return r, nil
}

func (q *Queue) compileDocument(raw []byte) (*al.Plan, []byte, error) {
	return compileQueueDocument(q.atoms, raw)
}

func compileQueueDocument(atoms al.Snapshot, raw []byte) (*al.Plan, []byte, error) {
	c := al.Compiler{Atoms: atoms}
	b, bundle, e := textdsl.ParseBundleDocumentJSON(raw)
	if e != nil {
		return nil, nil, e
	}
	if !bundle {
		p, e := c.CompileJSON(raw)
		if e != nil {
			return nil, nil, e
		}
		return p, p.Canonical(), nil
	}
	p, e := b.Compile(c)
	if e != nil {
		return nil, nil, e
	}
	canonical, e := json.Marshal(b.JSONDocument(p))
	if e != nil {
		return nil, nil, al.Reject(al.Invalid)
	}
	return p, canonical, nil
}

func (q *Queue) validatePlan(r record) (*al.Plan, error) {
	if len(r.Formula) > maxProposal || len(r.Inputs) > maxInput ||
		r.TaskHash != fingerprint("atomloom/workerqueue/task/v1", r.Job, r.PlanHash, r.Formula, r.Inputs, r.MaxAttempts) {
		return nil, al.Reject(al.Conflict)
	}
	p, canonical, e := q.compileDocument(r.Formula)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(canonical, r.Formula) {
		return nil, al.Reject(al.Conflict)
	}
	if p.Hash() != r.PlanHash {
		return nil, al.Reject(al.Version)
	}
	return p, nil
}

func (r *record) clearLease() {
	r.Node, r.Token = "", ""
	r.LeaseUntil = time.Time{}
}

func (r *record) terminal(status Status, code al.Code, at time.Time) {
	r.Status, r.Error, r.TerminalAt = status, code, at.UTC()
	r.Due = time.Time{}
	r.Formula, r.Inputs = nil, nil
	r.clearLease()
}

// Claim durably decrements the attempt budget before returning an assignment.
// Queue order is submission order among ready tasks.
func (q *Queue) Claim(ctx context.Context, node string) (Assignment, bool, error) {
	return q.claim(ctx, node, nil)
}

// ClaimPinned claims only the supplied exact task identity. It never advances
// another job's expiry, rejection or retry. Ordinary Claim remains queue-wide.
func (q *Queue) ClaimPinned(ctx context.Context, node string, pin JobPin) (Assignment, bool, error) {
	if !validID(pin.Job) || !validIdentityPin(pin.PlanSHA256) || !validIdentityPin(pin.TaskSHA256) {
		return Assignment{}, false, al.Reject(al.Invalid)
	}
	return q.claim(ctx, node, &pin)
}

func (q *Queue) claim(ctx context.Context, node string, pin *JobPin) (Assignment, bool, error) {
	if !q.permitted(node) {
		return Assignment{}, false, al.Reject(al.Denied)
	}
	if e := queueCanceled(ctx); e != nil {
		return Assignment{}, false, e
	}
	var nonce [32]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		return Assignment{}, false, al.Reject(al.Unavailable)
	}
	token := hex.EncodeToString(nonce[:])
	var assigned Assignment
	e := q.db.Update(func(s *al.State) error {
		if e := queueCanceled(ctx); e != nil {
			return e
		}
		m, e := q.readManifest(*s)
		if e != nil {
			return e
		}
		now := q.clock.Now().UTC()
		changed := false
		ids := m.IDs
		if pin != nil {
			matches := 0
			for _, id := range ids {
				if id == pin.Job {
					matches++
				}
			}
			if matches != 1 {
				return al.Reject(al.Conflict)
			}
			ids = []string{pin.Job}
		}
		for _, id := range ids {
			r, e := readJob(*s, id)
			if e != nil {
				return e
			}
			if pin != nil {
				status, e := inspectKnownRecordStatus(r, now)
				if e != nil {
					return e
				}
				if _, e = matchKnownRecordIdentity(r, status, pin.PlanSHA256, pin.TaskSHA256); e != nil {
					return e
				}
			}
			switch r.Status {
			case Running:
				if now.Before(r.LeaseUntil) {
					continue
				}
				if r.Attempt == r.MaxAttempts {
					r.terminal(Rejected, al.Limit, now)
					if e = writeRecord(s, jobPrefix+id, r); e != nil {
						return e
					}
					changed = true
					continue
				}
			case Retrying:
				if now.Before(r.Due) {
					continue
				}
			case Queued:
			default:
				continue
			}
			if r.Attempt >= r.MaxAttempts {
				return al.Reject(al.Conflict)
			}
			if _, e = q.validatePlan(r); e != nil {
				code := al.CodeOf(e)
				switch code {
				case al.Version, al.Denied, al.Invalid:
					// A now-incompatible immutable task will not recover
					// on a later claim. Record the reason and keep scanning.
					r.terminal(Rejected, code, now)
					if e = writeRecord(s, jobPrefix+id, r); e != nil {
						return e
					}
					changed = true
					continue
				default:
					// A seal mismatch or unexpected infrastructure error
					// must leave the transaction uncommitted.
					return e
				}
			}
			if e = queueCanceled(ctx); e != nil {
				return e
			}
			r.Attempt++
			r.Node, r.Token, r.Status, r.LeaseUntil = node, token, Running, q.clock.Now().UTC().Add(q.config.Lease)
			r.Error, r.Due = "", time.Time{}
			if e = writeRecord(s, jobPrefix+id, r); e != nil {
				return e
			}
			assigned = Assignment{id, node, token, r.PlanHash, r.TaskHash, r.Attempt, r.LeaseUntil, bytes.Clone(r.Formula), bytes.Clone(r.Inputs)}
			return nil
		}
		if changed {
			return nil
		}
		return unchanged
	})
	if e == unchanged {
		return Assignment{}, false, nil
	}
	if e != nil {
		return Assignment{}, false, e
	}
	return assigned, assigned.Job != "", nil
}

func outputForPlan(p *al.Plan, raw json.RawMessage) (json.RawMessage, error) {
	v, e := al.Decode(raw)
	if e != nil {
		return nil, e
	}
	out, ok := v.(al.Inputs)
	required := p.Explain().Outputs
	if !ok || len(out) != len(required) {
		return nil, al.Reject(al.Invalid)
	}
	for k, kind := range required {
		value, exists := out[k]
		if !exists || !al.Matches(kind, value) {
			return nil, al.Reject(al.Invalid)
		}
	}
	b, e := json.Marshal(out)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > maxOutput {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}

// Finish checks the exact current lease. A byte-identical completion that
// already committed returns its original receipt even after restart/retry.
func (q *Queue) Finish(ctx context.Context, node, id string, c Completion) (Receipt, error) {
	if !q.permitted(node) {
		return Receipt{}, al.Reject(al.Denied)
	}
	if e := queueCanceled(ctx); e != nil {
		return Receipt{}, e
	}
	if !validID(id) || len(c.Token) != 64 || len(c.TaskHash) != 64 || len(c.PlanHash) != 64 || c.Attempt < 1 || c.Attempt > maxAttempts {
		return Receipt{}, al.Reject(al.Invalid)
	}
	if len(c.Outputs) > maxOutput {
		return Receipt{}, al.Reject(al.Limit)
	}
	switch c.Error {
	case "":
		if len(c.Outputs) == 0 {
			return Receipt{}, al.Reject(al.Invalid)
		}
	case al.Temporary, al.Unavailable, al.Failed, al.Invalid:
		if len(c.Outputs) != 0 {
			return Receipt{}, al.Reject(al.Invalid)
		}
	default:
		return Receipt{}, al.Reject(al.Invalid)
	}
	raw := bytes.Clone(c.Outputs)
	// Use []byte rather than RawMessage for exact byte-identity replay.
	d := fingerprint("atomloom/workerqueue/completion/v1", node, id, c.Token, c.TaskHash, c.PlanHash, c.Attempt, c.Error, []byte(raw))
	var receipt Receipt
	e := q.db.Update(func(s *al.State) error {
		if e := queueCanceled(ctx); e != nil {
			return e
		}
		r, e := readJob(*s, id)
		if e != nil {
			return e
		}
		for _, old := range r.History {
			if old.Token == c.Token {
				if old.Node != node || old.Digest != d {
					return al.Reject(al.Conflict)
				}
				receipt = old.Receipt
				return unchanged
			}
		}
		now := q.clock.Now().UTC()
		if r.Status != Running || r.Node != node || r.Token != c.Token || r.Attempt != c.Attempt ||
			r.PlanHash != c.PlanHash || r.TaskHash != c.TaskHash || !now.Before(r.LeaseUntil) {
			return al.Reject(al.Conflict)
		}
		p, e := q.validatePlan(r)
		if e != nil {
			return e
		}
		leaseUntil := r.LeaseUntil
		switch c.Error {
		case "":
			r.Result, e = outputForPlan(p, raw)
			if e != nil {
				return e
			}
			r.terminal(Succeeded, "", now)
		case al.Temporary, al.Unavailable:
			if r.Attempt == r.MaxAttempts {
				r.terminal(Rejected, al.Limit, now)
			} else {
				r.Status, r.Error, r.Due = Retrying, c.Error, now.Add(q.config.RetryDelay)
				r.clearLease()
			}
		default:
			r.terminal(Rejected, c.Error, now)
		}
		if e = queueCanceled(ctx); e != nil {
			return e
		}
		if !q.clock.Now().Before(leaseUntil) {
			return al.Reject(al.Conflict)
		}
		receipt = Receipt{id, r.Attempt, r.Status, r.Error, r.Due}
		r.History = append(r.History, settled{c.Token, node, d, receipt})
		return writeRecord(s, jobPrefix+id, r)
	})
	if e != nil && e != unchanged {
		return Receipt{}, e
	}
	return receipt, nil
}

func (q *Queue) Cancel(ctx context.Context, id string) error {
	if !validID(id) {
		return al.Reject(al.Invalid)
	}
	return q.db.Update(func(s *al.State) error {
		if e := queueCanceled(ctx); e != nil {
			return e
		}
		r, e := readJob(*s, id)
		if e != nil {
			return e
		}
		switch r.Status {
		case Queued, Running, Retrying:
			r.terminal(Canceled, al.Canceled, q.clock.Now())
		default:
			return al.Reject(al.Conflict)
		}
		return writeRecord(s, jobPrefix+id, r)
	})
}

// Get returns a result snapshot, not the staged task or lease token.
func (q *Queue) Get(id string) (Snapshot, error) {
	if !validID(id) {
		return Snapshot{}, al.Reject(al.Invalid)
	}
	var out Snapshot
	e := q.db.View(func(s al.State) error {
		r, e := readJob(s, id)
		if e == nil {
			out = r.Snapshot
			out.Result = bytes.Clone(out.Result)
		}
		return e
	})
	return out, e
}
