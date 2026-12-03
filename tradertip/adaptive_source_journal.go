package main

// Original controller transitions. This journal is separate from financial
// fills and research trials. It never grants execution or release authority.
import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/trades"
)

const adaptiveSourceSchema = "original-adaptive-transition-v1"
const adaptiveSourceLimit = 64 << 20

const (
	adaptiveResetCommitted        = "ticker_reset"
	adaptiveResetCheckpointFailed = "ticker_reset_checkpoint_failed"
)

type adaptiveSourceRecord struct {
	Schema, Phase, Operation, Origin  string
	Sequence                          int
	AdmissionVersion, FeedbackVersion int
	Epoch, Previous, ID               string
	ObservedAt, Clock                 time.Time
	Input                             json.RawMessage `json:",omitempty"`
	Before, After, Reason             string          `json:",omitempty"`
}

type adaptiveSourceRef struct {
	Schema, Epoch, HeadSHA256, StateSHA256, PrefixSHA256 string
	Records, Bytes                                       int
	LastAt                                               time.Time
	Durable                                              bool
}

type adaptiveSourceJournal struct {
	raw       []byte
	last      adaptiveSourceRecord
	epoch     string
	pending   bool
	path      string
	persisted int
}

type adaptiveConfigSource struct {
	Streak, MinTrades    int
	ScaleBits, BlockBits uint64
}

type adaptiveRebuildInput struct {
	From       time.Time
	Rows       []trades.Trade
	ReadFailed bool
}

type adaptiveRestoreInput struct {
	NeedsRebuild bool
	Resets       map[string]time.Time
}

func adaptiveSourceHash(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

func adaptiveSourceRecordID(r adaptiveSourceRecord) string {
	r.ID = ""
	raw, _ := json.Marshal(r)
	return adaptiveSourceHash(raw)
}

func (a *adaptive) sourceStateLocked() ([]byte, error) {
	// Every decision-relevant native field is represented. Recorder/IO state
	// is deliberately separate; an evidence failure latches NeedsRebuild.
	state := adaptiveStateJSON{FeedbackVersion: adaptation.FeedbackPolicyVersion, AdmissionVersion: trades.LearningPolicyVersion,
		NeedsRebuild: a.needsRebuild, Day: a.day, LossStreak: a.lossStreak, Wins: a.wins, Losses: a.losses,
		Tickers: map[string]tickerStatJSON{}, TickerResets: a.tickerResets}
	for name, st := range a.tickers {
		if st == nil {
			return nil, fmt.Errorf("adaptive source ticker unavailable")
		}
		state.Tickers[name] = tickerStatJSON{N: st.n, Wins: st.wins, Pnl: st.pnl}
	}
	value := struct {
		Config                                       adaptiveConfig
		ConfigInvalid                                bool
		State                                        adaptiveStateJSON
		Admission                                    trades.LearningAdmission
		HistoryRoot                                  string
		HistoryRecords, SeenRecords, SeenCashRecords int
	}{a.cfg, a.configInvalid, state, a.admission, a.historyRoot, len(a.history), len(a.seen), len(a.seenCash)}
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > 16<<20 {
		return nil, fmt.Errorf("adaptive source state unavailable or over budget")
	}
	return raw, nil
}

func appendAdaptiveHistoryRoot(previous string, tr trades.Trade) string {
	raw, err := json.Marshal(trades.CopyTrade(tr))
	if err != nil {
		return ""
	}
	return adaptiveSourceHash(append(append([]byte(previous), '\n'), raw...))
}

func (a *adaptive) verifySourceHistoryLocked() bool {
	if len(a.history) != len(a.seen) || len(a.history) != len(a.seenCash) {
		return false
	}
	root := adaptiveSourceHash([]byte("[]"))
	for _, tr := range a.history {
		if tr.CashFlow == nil || a.seenCash[tr.CashFlow.Digest] != tr.ID || !trades.SameLearningRecord(a.seen[tr.ID], tr) {
			return false
		}
		root = appendAdaptiveHistoryRoot(root, tr)
	}
	return root == a.historyRoot
}

func (a *adaptive) sourceFailureLocked() {
	a.sourceErr = true
	a.needsRebuild = true
}

func (a *adaptive) initializeSource(raw adaptiveConfig) {
	input := adaptiveConfigSource{raw.Streak, raw.MinTrades, math.Float64bits(raw.Scale), math.Float64bits(raw.BlockWR)}
	p := a.beginSourceLocked("INITIALIZE", input, time.Now(), "CONFIGURATION")
	a.endSourceLocked(p, "initialized")
}

func (a *adaptive) beginSourceLocked(operation string, input any, clock time.Time, origin string) *adaptiveSourceRecord {
	j := a.sourceEvents
	if j == nil || a.sourceErr {
		return nil
	}
	if rows, ok := input.(adaptiveRebuildInput); ok && len(rows.Rows) > 10000 {
		a.sourceFailureLocked()
		return nil
	}
	if saved, ok := input.(adaptiveStateJSON); ok && len(saved.History) > 10000 {
		a.sourceFailureLocked()
		return nil
	}
	state, err := a.sourceStateLocked()
	before := adaptiveSourceHash(state)
	if operation == "INITIALIZE" && j.last.Sequence == 0 {
		before = adaptiveSourceHash([]byte("null"))
	}
	if err != nil || clock.IsZero() || j.pending || j.last.Sequence > 0 && j.last.After != before {
		a.sourceFailureLocked()
		return nil
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > 16<<20 {
		a.sourceFailureLocked()
		return nil
	}
	r := adaptiveSourceRecord{Schema: adaptiveSourceSchema, Phase: "BEGIN", Operation: operation, Origin: origin,
		Sequence: j.last.Sequence + 1, Epoch: j.epoch, Previous: j.last.ID, ObservedAt: time.Now().UTC(),
		Clock: clock.Round(0), Input: raw, Before: before}
	if err := j.append(r); err != nil {
		a.sourceFailureLocked()
		return nil
	}
	j.pending = true
	copy := j.last
	return &copy
}

func (a *adaptive) endSourceLocked(p *adaptiveSourceRecord, reason string) {
	if p == nil || a.sourceErr {
		return
	}
	j := a.sourceEvents
	raw, err := a.sourceStateLocked()
	if err != nil || !j.pending || p.ID != j.last.ID {
		a.sourceFailureLocked()
		return
	}
	r := adaptiveSourceRecord{Schema: adaptiveSourceSchema, Phase: "END", Operation: p.Operation, Origin: p.Origin,
		Sequence: p.Sequence + 1, Epoch: j.epoch, Previous: p.ID, ObservedAt: time.Now().UTC(),
		After: adaptiveSourceHash(raw), Reason: reason}
	if err := j.append(r); err != nil {
		a.sourceFailureLocked()
		return
	}
	j.pending = false
}

func (j *adaptiveSourceJournal) append(r adaptiveSourceRecord) error {
	if r.Sequence > 20002 || !j.last.ObservedAt.IsZero() && r.ObservedAt.Before(j.last.ObservedAt) {
		return fmt.Errorf("adaptive source clock or record budget exceeded")
	}
	r.AdmissionVersion, r.FeedbackVersion = trades.LearningPolicyVersion, adaptation.FeedbackPolicyVersion
	r.ID = adaptiveSourceRecordID(r)
	raw, err := json.Marshal(r)
	if err != nil || len(j.raw)+len(raw)+1 > adaptiveSourceLimit {
		return fmt.Errorf("adaptive source journal budget exceeded")
	}
	raw = append(raw, '\n')
	if j.path != "" {
		if err := writeAdaptiveSource(j.path, raw, j.raw, false); err != nil {
			return err
		}
		j.persisted += len(raw)
	}
	j.raw = append(j.raw, raw...)
	j.last = r
	if j.epoch == "" {
		j.epoch = r.ID
	}
	return nil
}

func adaptiveSourcePathAllowed(path string) bool {
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		base := filepath.Base(p)
		if len(base) > 1 && base[0] == '.' {
			return false
		}
		if p == filepath.Dir(p) {
			return true
		}
	}
}

func writeAdaptiveSource(path string, suffix, prefix []byte, initial bool) error {
	if !adaptiveSourcePathAllowed(path) {
		return fmt.Errorf("restricted adaptive source path")
	}
	for p := filepath.Dir(path); p != filepath.Dir(p); p = filepath.Dir(p) {
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("adaptive source parent is not owned")
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("adaptive source directory unavailable")
	}
	flags := os.O_RDWR | os.O_APPEND
	if initial {
		flags |= os.O_CREATE | os.O_EXCL
	}
	before, statErr := os.Lstat(path)
	if !initial && (statErr != nil || !before.Mode().IsRegular()) {
		return fmt.Errorf("adaptive source file unavailable")
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return fmt.Errorf("adaptive source file cannot be opened")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(prefix)) || !initial && !os.SameFile(before, info) {
		return fmt.Errorf("adaptive source identity or prefix changed")
	}
	got := make([]byte, len(prefix))
	if len(got) > 0 {
		if _, err := f.ReadAt(got, 0); err != nil || !bytes.Equal(got, prefix) {
			return fmt.Errorf("adaptive source prefix differs")
		}
	}
	if n, err := f.Write(suffix); err != nil || n != len(suffix) {
		return fmt.Errorf("adaptive source append incomplete")
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("adaptive source sync failed")
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) || current.Size() != int64(len(prefix)+len(suffix)) {
		return fmt.Errorf("adaptive source changed during append")
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("adaptive source close failed")
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("adaptive source directory unavailable")
	}
	defer dir.Close()
	return dir.Sync()
}

func (a *adaptive) bindSourceLocked(statePath string) {
	if statePath == "" || a.sourceEvents == nil || a.sourceErr {
		return
	}
	j := a.sourceEvents
	if j.path != "" {
		if j.path != filepath.Join(statePath+".adaptive", j.epoch+".jsonl") {
			a.sourceFailureLocked()
		}
		return
	}
	path := filepath.Join(statePath+".adaptive", j.epoch+".jsonl")
	if err := writeAdaptiveSource(path, j.raw, nil, true); err != nil {
		a.sourceFailureLocked()
		return
	}
	j.path, j.persisted = path, len(j.raw)
}

func (a *adaptive) sourceReferenceLocked() (*adaptiveSourceRef, error) {
	j := a.sourceEvents
	if j == nil || a.sourceErr || j.pending || j.last.Sequence == 0 {
		return nil, fmt.Errorf("original adaptive source unavailable")
	}
	raw, err := a.sourceStateLocked()
	if err != nil || adaptiveSourceHash(raw) != j.last.After || !a.verifySourceHistoryLocked() {
		a.sourceFailureLocked()
		return nil, fmt.Errorf("adaptive state differs from original recorded transition")
	}
	return &adaptiveSourceRef{Schema: adaptiveSourceSchema, Epoch: j.epoch, HeadSHA256: j.last.ID,
		StateSHA256: j.last.After, PrefixSHA256: adaptiveSourceHash(j.raw), Records: j.last.Sequence,
		Bytes: len(j.raw), LastAt: j.last.ObservedAt, Durable: j.path != "" && j.persisted == len(j.raw)}, nil
}

// Caller owns the same lock used by the native decision read. No filesystem,
// store or broker access occurs here. A failed original reference cannot be
// repaired by substituting a later state or silently releasing a restriction.
func (a *adaptive) consumedSourceReferenceLocked() (*adaptiveSourceRef, string) {
	ref, err := a.sourceReferenceLocked()
	if err != nil {
		a.sourceFailureLocked()
		return nil, "original_transition_reference_unavailable"
	}
	return ref, ""
}

func (a *adaptive) sourceEvidence() ([]byte, *adaptiveSourceRef, error) {
	a.mu.Lock()
	ref, err := a.sourceReferenceLocked()
	if err != nil {
		a.mu.Unlock()
		return nil, nil, err
	}
	raw, path := append([]byte(nil), a.sourceEvents.raw...), a.sourceEvents.path
	a.mu.Unlock()
	if path != "" {
		actual, err := readAdaptiveSourcePrefix(path, ref.Bytes)
		if err != nil || !bytes.Equal(actual, raw) {
			a.mu.Lock()
			a.sourceFailureLocked()
			a.mu.Unlock()
			return nil, nil, fmt.Errorf("durable adaptive source prefix differs")
		}
	}
	return raw, ref, nil
}

func readAdaptiveSourcePrefix(path string, size int) ([]byte, error) {
	if !adaptiveSourcePathAllowed(path) || size < 1 || size > adaptiveSourceLimit {
		return nil, fmt.Errorf("adaptive source read scope invalid")
	}
	for p := filepath.Dir(path); p != filepath.Dir(p); p = filepath.Dir(p) {
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("adaptive source parent is not owned")
		}
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() < int64(size) {
		return nil, fmt.Errorf("adaptive source unavailable")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("adaptive source unavailable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		return nil, fmt.Errorf("adaptive source identity changed")
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(f, raw); err != nil {
		return nil, fmt.Errorf("adaptive source prefix incomplete")
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, after) || after.Size() < int64(size) {
		return nil, fmt.Errorf("adaptive source identity changed")
	}
	return raw, nil
}

type adaptiveSourceReport struct {
	Schema                      string
	Reference                   adaptiveSourceRef
	Transitions                 int
	CheckpointInputsObserved    bool
	OriginalTransitionsReplayed bool
	FullAdmissionProvenance     bool
	ExecutionAuthorized         bool
	ValidatedOOS                bool
	LiveApproved                bool
	Scope                       string
}

// Replay current code on exact captured inputs. No archived producer, broker,
// wall-clock decision, model training, filesystem mutation or reset authority.
func replayAdaptiveSource(raw []byte, ref adaptiveSourceRef) (adaptiveSourceReport, error) {
	return replayAdaptiveSourceInspect(raw, ref, nil)
}

// inspect receives only the fully verified, private replay state. It cannot
// change the native source, a captured prefix or any execution permissions.
func replayAdaptiveSourceInspect(raw []byte, ref adaptiveSourceRef, inspect func(*adaptive) error) (adaptiveSourceReport, error) {
	var report adaptiveSourceReport
	if len(raw) == 0 || len(raw) > adaptiveSourceLimit || raw[len(raw)-1] != '\n' || ref.Schema != adaptiveSourceSchema || ref.Bytes != len(raw) || ref.PrefixSHA256 != adaptiveSourceHash(raw) || ref.Records < 2 || ref.Records > 20002 || ref.Records%2 != 0 {
		return report, fmt.Errorf("adaptive source reference or budget differs")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var state *adaptive
	var prior, pending adaptiveSourceRecord
	var reason, epoch string
	var resetTicker string
	count := 0
	checkpoint := false
	for decoder.More() {
		var r adaptiveSourceRecord
		var line json.RawMessage
		if err := decoder.Decode(&line); err != nil || decisionStrictJSON(line, &r) != nil {
			return report, fmt.Errorf("invalid adaptive source record")
		}
		canonical, err := json.Marshal(r)
		if err != nil || !bytes.Equal(canonical, line) || r.Schema != adaptiveSourceSchema || r.AdmissionVersion != trades.LearningPolicyVersion || r.FeedbackVersion != adaptation.FeedbackPolicyVersion || r.ID != adaptiveSourceRecordID(r) || r.Sequence != count+1 || r.Previous != prior.ID || r.Epoch != epoch || r.ObservedAt.IsZero() || !prior.ObservedAt.IsZero() && r.ObservedAt.Before(prior.ObservedAt) {
			return report, fmt.Errorf("adaptive source sequence or identity differs")
		}
		if count%2 == 0 {
			if r.Phase != "BEGIN" || r.Clock.IsZero() || r.After != "" || r.Reason != "" || r.Clock.After(r.ObservedAt) && r.Operation != "DAY" {
				return report, fmt.Errorf("adaptive source begin invalid")
			}
			if count == 0 {
				var c adaptiveConfigSource
				if r.Operation != "INITIALIZE" || r.Origin != "CONFIGURATION" || r.Before != adaptiveSourceHash([]byte("null")) || decisionStrictJSON(r.Input, &c) != nil {
					return report, fmt.Errorf("adaptive source initialization absent")
				}
				state = newAdaptiveState(adaptiveConfig{Streak: c.Streak, Scale: math.Float64frombits(c.ScaleBits), BlockWR: math.Float64frombits(c.BlockBits), MinTrades: c.MinTrades})
				reason = "initialized"
				epoch = r.ID
			} else {
				before, err := state.sourceStateLocked()
				if err != nil || adaptiveSourceHash(before) != r.Before {
					return report, fmt.Errorf("adaptive source before-state differs")
				}
				switch r.Operation {
				case "OUTCOME":
					var tr trades.Trade
					if r.Origin != "DIRECT" && r.Origin != "OUTBOX" && r.Origin != "RECOVERY" || decisionStrictJSON(r.Input, &tr) != nil {
						return report, fmt.Errorf("adaptive outcome input invalid")
					}
					reason = state.applyAccountLocked(tr, r.Clock)
				case "REBUILD":
					var input adaptiveRebuildInput
					if r.Origin != "STORE" || decisionStrictJSON(r.Input, &input) != nil || len(input.Rows) > 10000 {
						return report, fmt.Errorf("adaptive store input invalid")
					}
					ok := state.applyRebuildLocked(input.Rows, input.ReadFailed, r.Clock)
					reason = map[bool]string{true: "store_rebuilt", false: "store_unavailable"}[ok]
				case "ATTRIBUTION_REBUILD":
					var input adaptiveAttributionRebuildInput
					if r.Origin != "SANDBOX_RECONCILIATION" || decisionStrictJSON(r.Input, &input) != nil || len(input.Rows) > 10000 {
						return report, fmt.Errorf("adaptive attribution input invalid")
					}
					reason = adaptiveAttributionResult(state.applyAttributionRebuildLocked(input, r.Clock))
				case "DAY":
					if r.Origin != "CONTROLLER" || string(r.Input) != "null" || !state.day.IsZero() && !adaptation.FeedbackDay(r.Clock).After(state.day) {
						return report, fmt.Errorf("adaptive day transition invalid")
					}
					state.day = adaptation.FeedbackDay(r.Clock)
					state.replayFeedbackLocked(r.Clock)
					reason = "day_advanced"
				case "TICKER_RESET":
					if r.Origin != "OWNER" || decisionStrictJSON(r.Input, &resetTicker) != nil || state.tickers[resetTicker] == nil {
						return report, fmt.Errorf("adaptive ticker reset source invalid")
					}
					reason = adaptiveResetCommitted
				case "RESTORE":
					var input adaptiveStateJSON
					if r.Origin != "CHECKPOINT" || decisionStrictJSON(r.Input, &input) != nil || len(input.History) > 10000 {
						return report, fmt.Errorf("adaptive checkpoint input invalid")
					}
					state.applyRestoreLocked(input, r.Clock)
					reason, checkpoint = "checkpoint_consumed", true
				case "RESTORE_RESTRICTIONS":
					var input adaptiveRestoreInput
					if r.Origin != "CHECKPOINT" || decisionStrictJSON(r.Input, &input) != nil || len(input.Resets) > 10000 {
						return report, fmt.Errorf("adaptive checkpoint restriction input invalid")
					}
					state.applyRestoreRestrictionsLocked(input, r.Clock)
					reason, checkpoint = "checkpoint_restrictions_consumed", true
				default:
					return report, fmt.Errorf("unknown adaptive source operation")
				}
			}
			pending = r
		} else {
			if pending.Operation == "TICKER_RESET" {
				switch r.Reason {
				case adaptiveResetCommitted:
					state.applyTickerResetLocked(resetTicker, pending.Clock)
				case adaptiveResetCheckpointFailed:
					reason = adaptiveResetCheckpointFailed
				}
			}
			after, err := state.sourceStateLocked()
			if err != nil || r.Phase != "END" || r.Operation != pending.Operation || r.Origin != pending.Origin || !r.Clock.IsZero() || len(r.Input) != 0 || r.Before != "" || r.After != adaptiveSourceHash(after) || r.Reason != reason {
				return report, fmt.Errorf("adaptive source result or reason differs")
			}
		}
		prior = r
		count++
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF || count != ref.Records || prior.ID != ref.HeadSHA256 || prior.After != ref.StateSHA256 || epoch != ref.Epoch || !prior.ObservedAt.Equal(ref.LastAt) {
		return report, fmt.Errorf("adaptive source captured prefix differs")
	}
	report = adaptiveSourceReport{Schema: "adaptive-source-replay-v1", Reference: ref, Transitions: count / 2,
		CheckpointInputsObserved: checkpoint, OriginalTransitionsReplayed: true,
		Scope: "captured_current_controller_transitions_not_prior_checkpoint_authenticity_or_full_runtime_admission"}
	if inspect != nil {
		if err := inspect(state); err != nil {
			return adaptiveSourceReport{}, err
		}
	}
	return report, nil
}
