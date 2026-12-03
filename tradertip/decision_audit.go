package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/broker"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
	"tradertip/internal/tune"
)

const decisionAuditMaxRecord = decisionEnvelopeMaxBytes

type decisionAuditRecord struct {
	SegmentParent          *decisionAuditParent            `json:",omitempty"`
	RecordingGap           *decisionAuditGap               `json:",omitempty"`
	SessionClocks          map[string]sessionClockDecision `json:",omitempty"`
	Confirmations          []decisionAuditConfirmation     `json:",omitempty"`
	Failure                *executionFailureObservation    `json:",omitempty"`
	ExecutionControl       *executionControlObservation    `json:",omitempty"`
	AdaptiveSizingVersion  int                             `json:",omitempty"`
	AdaptiveSizing         *adaptiveSizingRead             `json:",omitempty"`
	Version                int
	Session, Cycle, CodeID string
	Sequence               uint64
	At                     time.Time
	Stage                  string
	ActionIndex            int // index in execution_candidates, NOT the raw decide array
	Actions                []Action
	Envelope               *decisionEnvelope
	Outcome                string // bounded machine label; never raw broker errors/credentials
	Previous, Digest       string
}

type decisionAuditGap struct {
	FirstAt time.Time
	LastAt  time.Time
	Cycles  uint64
}

// Bounded, synchronous research journal. O_EXCL prevents overwriting history.
// Hash chaining detects corruption; it is not a signature or a WORM store.
type decisionAuditJournal struct {
	mu                        sync.Mutex
	file                      io.WriteCloser
	parameterFile             io.WriteCloser
	parameterSequence         uint64
	parameterPrevious         string
	session, codeID, previous string
	sequence, cycles          uint64
	openCycles                map[string]struct{}
	used, limit               int64
	err                       error
	closed                    bool
	openingPath               string
	openingCaptured           bool
	pendingDiskGap            decisionAuditGap
	lastMissedCycle           string
	missedCycles              uint64
}

func newDecisionAuditJournal(dir, codeID string, limit int64) (*decisionAuditJournal, error) {
	return openDecisionAuditJournal(dir, codeID, limit, nil)
}

func openDecisionAuditJournal(dir, codeID string, limit int64, parent *decisionAuditParent) (*decisionAuditJournal, error) {
	if !decisionValidHash(codeID) || limit < 1<<20 || limit > 1<<30 {
		return nil, fmt.Errorf("invalid decision audit identity/budget")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	parameters, err := os.OpenFile(filepath.Join(dir, "parameter-profiles.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("decision parameter audit creation failed")
	}
	j := &decisionAuditJournal{file: f, parameterFile: parameters, session: uuid.NewString(), codeID: codeID, limit: limit, openingPath: filepath.Join(dir, "opening.json")}
	if err = j.write(decisionAuditRecord{Stage: "session_start", ActionIndex: -1, SegmentParent: parent}); err != nil {
		_ = f.Close()
		_ = parameters.Close()
		return nil, err
	}
	return j, nil
}

func decisionAuditDigest(r decisionAuditRecord) (string, error) {
	r.Digest = ""
	raw, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}
func (j *decisionAuditJournal) write(r decisionAuditRecord) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.writeLocked(r)
}
func (j *decisionAuditJournal) writeLocked(r decisionAuditRecord) error {
	if j.err != nil {
		return j.err
	}
	if j.closed {
		j.err = fmt.Errorf("decision audit closed")
		return j.err
	}
	r.Version = 1
	r.Session = j.session
	r.CodeID = j.codeID
	r.Sequence = j.sequence + 1
	r.Previous = j.previous
	if r.At.IsZero() {
		r.At = time.Now().UTC()
	}
	var err error
	r.Digest, err = decisionAuditDigest(r)
	if err != nil {
		j.err = fmt.Errorf("decision audit encoding failed")
		return j.err
	}
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > decisionAuditMaxRecord || j.used+int64(len(raw)+1) > j.limit {
		j.err = fmt.Errorf("decision audit record/disk budget exceeded")
		return j.err
	}
	raw = append(raw, '\n')
	n, err := j.file.Write(raw)
	if err == nil && n != len(raw) {
		err = io.ErrShortWrite
	}
	if err == nil {
		if syncer, ok := j.file.(interface{ Sync() error }); ok {
			err = syncer.Sync()
		}
	}
	if err != nil {
		j.err = fmt.Errorf("decision audit write failed")
		return j.err
	}
	j.used += int64(n)
	j.sequence = r.Sequence
	j.previous = r.Digest
	switch r.Stage {
	case "decision", "capture_error":
		if j.openCycles == nil {
			j.openCycles = make(map[string]struct{})
		}
		j.openCycles[r.Cycle] = struct{}{}
	case "cycle_end":
		delete(j.openCycles, r.Cycle)
	}
	return nil
}
func (j *decisionAuditJournal) cycleID() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cycles++
	return j.session + "/" + strconv.FormatUint(j.cycles, 10)
}
func (j *decisionAuditJournal) Err() error { j.mu.Lock(); defer j.mu.Unlock(); return j.err }

type decisionAuditStatus struct {
	State              string `json:"state"`
	MissedCycles       uint64 `json:"missedCycles"`
	Segment            string `json:"segment,omitempty"`
	Session            string `json:"session,omitempty"`
	RotationPending    bool   `json:"rotationPending,omitempty"`
	IncompleteSegments uint64 `json:"incompleteSegments,omitempty"`
}

func (j *decisionAuditJournal) recordingStatus() decisionAuditStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	state := "recording"
	switch {
	case j.pendingDiskGap.Cycles != 0:
		state = "disk_full"
	case j.err != nil || j.closed:
		state = "unavailable"
	case j.missedCycles != 0:
		state = "recording_with_gap"
	}
	return decisionAuditStatus{State: state, MissedCycles: j.missedCycles}
}

func (j *decisionAuditJournal) Close() error {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return j.err
	}
	// A failed sidecar must not be followed by a successful session seal.
	if j.parameterFile != nil {
		if err := j.parameterFile.Close(); err != nil && j.err == nil {
			j.err = fmt.Errorf("decision parameter audit close failed")
		}
	}
	if j.err == nil && len(j.openCycles) != 0 {
		j.err = fmt.Errorf("decision audit closed with unfinished cycles")
	}
	if j.err == nil && j.missedCycles != 0 {
		j.err = fmt.Errorf("decision audit closed with a recording gap")
	}
	if j.err == nil {
		j.err = j.writeLocked(decisionAuditRecord{Stage: "session_end", ActionIndex: -1})
	}
	err := j.file.Close()
	j.closed = true
	if j.err == nil && err != nil {
		j.err = fmt.Errorf("decision audit close failed")
	}
	return j.err
}

// Only sealed files are accepted as complete offline evidence. Interrupted,
// reordered or truncated files return no partial prefix. A valid hash chain
// still does not imply a strategy or a captured decision passed validation.
func readDecisionAudit(reader io.Reader, maxBytes int64) ([]decisionAuditRecord, error) {
	if maxBytes <= 0 || maxBytes > 1<<30 {
		return nil, fmt.Errorf("invalid audit read budget")
	}
	raw, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes || len(raw) == 0 || raw[len(raw)-1] != '\n' {
		return nil, fmt.Errorf("unbounded/unfinished audit")
	}
	s := bufio.NewScanner(bytes.NewReader(raw))
	s.Buffer(make([]byte, 4096), decisionAuditMaxRecord+2)
	var records []decisionAuditRecord
	var previous, session, code string
	open := map[string]bool{}
	seenCycles := map[string]bool{}
	seenControls := map[string]bool{}
	for s.Scan() {
		var r decisionAuditRecord
		if err := decisionStrictJSON(s.Bytes(), &r); err != nil {
			return nil, err
		}
		digest, err := decisionAuditDigest(r)
		if err != nil || r.Version != 1 || r.Sequence != uint64(len(records)+1) || r.Previous != previous || r.Digest != digest || r.At.IsZero() || !decisionValidHash(r.CodeID) {
			return nil, fmt.Errorf("invalid audit chain")
		}
		if len(records) == 0 {
			if r.Stage != "session_start" || r.Cycle != "" {
				return nil, fmt.Errorf("missing session start")
			}
			session = r.Session
			code = r.CodeID
			id, err := uuid.Parse(session)
			if err != nil || id == uuid.Nil || id.String() != session {
				return nil, fmt.Errorf("invalid session ID")
			}
		}
		if r.Session != session || r.CodeID != code {
			return nil, fmt.Errorf("mixed audit identity")
		}
		if r.SegmentParent != nil && (r.Stage != "session_start" || !r.SegmentParent.valid(r.Session)) {
			return nil, fmt.Errorf("invalid prior audit segment")
		}
		if err := validateSessionClockRecord(r); err != nil {
			return nil, err
		}
		if err := validateDecisionAuditConfirmations(r); err != nil {
			return nil, err
		}
		if err := validateExecutionFailureRecord(r); err != nil {
			return nil, err
		}
		if r.AdaptiveSizingVersion < 0 || r.AdaptiveSizingVersion > 1 || r.AdaptiveSizingVersion != 0 && r.Stage != "decision" || r.AdaptiveSizing != nil && r.Stage != "adaptive_sizing" {
			return nil, fmt.Errorf("invalid adaptive sizing record scope")
		}
		if r.RecordingGap != nil || r.Stage == "recording_gap" {
			return nil, fmt.Errorf("decision audit contains a recording gap")
		}
		if r.ExecutionControl != nil && r.Stage != "execution_control" {
			return nil, fmt.Errorf("execution control observation outside its stage")
		}
		switch r.Stage {
		case "execution_control":
			if validateExecutionControlObservation(r) != nil || seenControls[r.ExecutionControl.ID] {
				return nil, fmt.Errorf("invalid or repeated execution control observation")
			}
			seenControls[r.ExecutionControl.ID] = true
		case "session_start":
			if len(records) != 0 {
				return nil, fmt.Errorf("repeated session start")
			}
		case "session_end":
			if len(open) != 0 || r.Cycle != "" || s.Scan() {
				return nil, fmt.Errorf("unfinished cycles or data after seal")
			}
		case "decision", "capture_error":
			if !validDecisionCycleID(r.Cycle, session) || seenCycles[r.Cycle] {
				return nil, fmt.Errorf("invalid cycle start")
			}
			open[r.Cycle] = true
			seenCycles[r.Cycle] = true
			if r.Stage == "decision" {
				if r.Envelope == nil || r.Envelope.CodeID != code {
					return nil, fmt.Errorf("missing decision envelope")
				}
				d, err := decisionEnvelopeDigest(r.Envelope)
				if err != nil || d != r.Envelope.Digest {
					return nil, fmt.Errorf("invalid decision envelope digest")
				}
			}
		case "after_rebalance", "execution_candidates", "execution_outcome", "adaptive_sizing", "cycle_end":
			if !open[r.Cycle] {
				return nil, fmt.Errorf("event outside cycle")
			}
			if r.Stage == "cycle_end" {
				delete(open, r.Cycle)
			}
			if r.Stage == "execution_outcome" && (r.ActionIndex < 0 || len(r.Actions) != 1) {
				return nil, fmt.Errorf("invalid execution event")
			}
			if r.Stage == "adaptive_sizing" && (r.ActionIndex < 0 || len(r.Actions) != 1 || r.AdaptiveSizing == nil) {
				return nil, fmt.Errorf("invalid adaptive sizing event")
			}
		default:
			return nil, fmt.Errorf("unknown audit stage")
		}
		records = append(records, r)
		previous = r.Digest
	}
	if s.Err() != nil {
		return nil, s.Err()
	}
	if len(records) < 2 || records[len(records)-1].Stage != "session_end" {
		return nil, fmt.Errorf("audit is not sealed")
	}
	return records, nil
}
func validDecisionCycleID(id, session string) bool {
	if len(id) <= len(session)+1 || id[:len(session)+1] != session+"/" {
		return false
	}
	n, err := strconv.ParseUint(id[len(session)+1:], 10, 64)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == id[len(session)+1:]
}

type engineDecisionAudit struct {
	journal      *decisionAuditJournal
	books        *candidateBookSampler
	rotation     *decisionAuditRotation // only the startup audit holds the segment selector
	snapshotLock sync.Locker
	parameters   func(tune.ParamProvider) (*executionprofile.Snapshot, error)
	metadata     interface {
		CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool)
	}
}

func validateDecisionAuditOptions(dir, code string, sandbox, live, trade bool, kind string, mib int) error {
	if dir == "" {
		if code != "" {
			return fmt.Errorf("decision-code-id requires decision-audit-dir")
		}
		return nil
	}
	if !sandbox || live || !trade || kind != "tinkoff" {
		return fmt.Errorf("decision audit is available only for explicitly selected sandbox trading")
	}
	if !decisionValidHash(code) || mib < 1 || mib > 1024 {
		return fmt.Errorf("decision audit requires source SHA256 and a 1–1024 MiB budget")
	}
	return nil
}

// Configuration is startup-only. Unknown and LIVE brokers cannot opt in.
func configureDecisionAudit(e *Engine, dir, codeID string, limit int64) error {
	if dir == "" {
		return nil
	}
	mode, ok := e.br.(interface{ Live() bool })
	if !ok || mode.Live() {
		return fmt.Errorf("decision recording requires an explicit sandbox broker")
	}
	metadata, ok := e.br.(interface {
		CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool)
	})
	if !ok {
		return fmt.Errorf("cached instrument evidence is unavailable")
	}
	if e.decisionAudit != nil {
		return fmt.Errorf("decision audit already configured")
	}
	j, err := newDecisionAuditJournal(dir, codeID, limit)
	if err != nil {
		return err
	}
	e.decisionAudit = &engineDecisionAudit{journal: j, metadata: metadata, snapshotLock: &e.mu, parameters: e.captureDecisionParameterProfile}
	return nil
}
func (e *Engine) closeDecisionAudit() error {
	audit := e.decisionAudit
	if audit == nil {
		return nil
	}
	e.cycleMu.Lock()
	defer e.cycleMu.Unlock()
	if r := audit.rotation; r != nil {
		r.mu.Lock()
		r.closed = true
		audit = r.active
		r.mu.Unlock()
	}
	audit.books.close()
	return audit.journal.Close()
}

type decisionCycleAudit struct {
	journal           *decisionAuditJournal
	id                string
	ended             bool
	captured          bool
	envelope          *decisionEnvelope
	endHash           string
	rejectedProactive rejectedProactiveEvidence
}

func (d *engineDecisionAudit) decide(a decisionArguments, lot func(string) int, deps decisionDependencies, p tune.ParamProvider, inputs ...*cycleInputsObservation) ([]Action, *decisionCycleAudit) {
	c := &decisionCycleAudit{journal: d.journal, id: d.journal.cycleID()}
	// Observe parameters before calling the original decision exactly once.
	// Unavailable evidence changes only audit usability, never trade behavior.
	var profile *executionprofile.Snapshot
	if d.parameters != nil {
		profile, _ = d.parameters(p)
	}
	a.Instruments = map[string]decisionInstrument{}
	for _, q := range a.Quotes {
		var instrument decisionInstrument
		if info, ok := d.metadata.CachedInstrumentMetadata(q.Ticker); ok && !info.KnownAt.After(a.At) {
			instrument = decisionInstrument{Lot: info.Lot, Tick: info.Tick, KnownAt: info.KnownAt, Source: info.Source}
		}
		a.Instruments[q.Ticker] = instrument
	}
	var cycleObservation string
	var experienceObservation string
	var adaptiveObservation string
	if len(inputs) == 1 && inputs[0] != nil {
		d.publishOpening(inputs[0].Account)
		experienceObservation = inputs[0].experienceObservation
		adaptiveObservation = inputs[0].adaptiveObservation
		inputs[0].ConsumedAt = time.Now()
		cycleObservation = encodeCycleInputs(inputs[0])
		if cycleObservation != "" {
			a.CycleInputsID = researchstore.Hash([]byte(cycleObservation))
		}
	}
	if experienceObservation != "" {
		profile, _ = bindOriginalExperienceProfile(profile, experienceObservation)
	}
	if adaptiveObservation != "" {
		profile, _ = bindOriginalAdaptiveProfile(profile, adaptiveObservation)
	}
	var proactiveBefore, proactiveIssue string
	if profile != nil {
		proactiveBefore, proactiveIssue = captureDecisionProactiveBefore(deps.Proactive, a.At)
	}
	acts, envelope, err := observeDecision(a, d.journal.codeID, lot, deps, p, d.snapshotLock)
	stage, outcome := "decision", "captured_not_validated"
	if err != nil {
		stage, outcome = "capture_error", "incomplete_decision_evidence"
		log.Printf("[decision-audit] цикл %s: неполное свидетельство решения (%v)", c.id, err)
	}
	rejectedProactive, _ := d.journal.writeParameterProfileObservedContext(c.id, a.At, profile, envelope, cycleObservation, experienceObservation, adaptiveObservation, proactiveBefore, proactiveIssue, a.Quotes...)
	sizingVersion := 0
	if stage == "decision" {
		sizingVersion = 1
	}
	c.captured = d.journal.write(decisionAuditRecord{Cycle: c.id, At: a.At, Stage: stage, ActionIndex: -1, Envelope: envelope, Outcome: outcome, AdaptiveSizingVersion: sizingVersion}) == nil && stage == "decision"
	if c.captured && d.books != nil {
		c.envelope = envelope
		c.rejectedProactive = rejectedProactive
	}
	return acts, c
}
func (c *decisionCycleAudit) stage(stage string, acts []Action) {
	if c != nil {
		_ = c.journal.write(decisionAuditRecord{Cycle: c.id, Stage: stage, ActionIndex: -1, Actions: acts})
	}
}
func (c *decisionCycleAudit) action(index int, a Action, outcome string) {
	if c != nil {
		_ = c.journal.write(decisionAuditRecord{Cycle: c.id, Stage: "execution_outcome", ActionIndex: index, Actions: []Action{a}, Outcome: outcome})
	}
}
func (c *decisionCycleAudit) end() {
	if c != nil && !c.ended {
		c.ended = true
		c.journal.mu.Lock()
		err := c.journal.writeLocked(decisionAuditRecord{Cycle: c.id, Stage: "cycle_end", ActionIndex: -1})
		if err == nil {
			c.endHash = c.journal.previous
		}
		c.journal.mu.Unlock()
		if err != nil {
			log.Printf("[decision-audit] цикл %s: %v; журнал непригоден как полное свидетельство", c.id, err)
		}
	}
}

type decisionCorrelation struct{ CycleID, ActionID string }
type decisionCorrelationKey struct{}

// Empty means legacy/manual evidence without a recorded Cycle. A populated
// origin must identify one canonical action within that same recorded Cycle.
// This validates structure only, never authorizes trading or proves ancestry.
func validDecisionCorrelation(link decisionCorrelation) bool {
	if link.CycleID == "" && link.ActionID == "" {
		return true
	}
	parts := strings.Split(link.CycleID, "/")
	if len(parts) != 2 || len(link.ActionID) > 160 {
		return false
	}
	id, err := uuid.Parse(parts[0])
	if err != nil || id == uuid.Nil || id.String() != parts[0] || !validDecisionCycleID(link.CycleID, parts[0]) {
		return false
	}
	prefix := link.CycleID + "/execution/"
	if !strings.HasPrefix(link.ActionID, prefix) {
		return false
	}
	index := strings.TrimPrefix(link.ActionID, prefix)
	n, err := strconv.ParseUint(index, 10, 64)
	return err == nil && strconv.FormatUint(n, 10) == index
}

func decisionLink(ctx context.Context) decisionCorrelation {
	if ctx == nil {
		return decisionCorrelation{}
	}
	v, _ := ctx.Value(decisionCorrelationKey{}).(decisionCorrelation)
	return v
}
func (c *decisionCycleAudit) context(ctx context.Context, index int) context.Context {
	if c == nil {
		return ctx
	}
	return context.WithValue(ctx, decisionCorrelationKey{}, decisionCorrelation{c.id, c.id + "/execution/" + strconv.Itoa(index)})
}
func (c *decisionCycleAudit) place(ctx context.Context, e *Engine, index int, a Action) error {
	if c == nil {
		return e.placeAutomatic(ctx, a)
	}
	c.action(index, a, "placement_attempt")
	err := e.placeAutomatic(c.context(ctx, index), a)
	status := "placement_returned_success"
	if err != nil {
		status = "placement_returned_error"
	}
	c.actionFailure(index, a, status, err)
	return err
}
