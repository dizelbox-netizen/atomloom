package tune

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"tradertip/internal/strictjson"
)

// Identity covers execution restrictions and effective bases, never mutable
// learning counters. It is an integrity identifier, not a release certificate.
type ExecutionProfileInfo struct {
	SchemaVersion int    `json:"schemaVersion"`
	ID            string `json:"id"`
	Version       int    `json:"version"`
	Mode          string `json:"mode"`
	Bases         Bases  `json:"bases"`
	Pinned        bool   `json:"pinned"`
	EntryBlocked  bool   `json:"entryBlocked"`
	Reason        string `json:"reason,omitempty"`
}

type ExecutionSnapshotProvider interface {
	SnapshotExecution(Bases) (*ExecutionSnapshot, error)
}

// Maps and cell pointers are private, detached, and never exposed to callers.
type ExecutionSnapshot struct {
	info     ExecutionProfileInfo
	table    *LiveTable
	artifact string
}

var ErrExecutionSnapshotBusy = errors.New("execution policy busy; no snapshot captured")

type TryExecutionSnapshotProvider interface {
	TrySnapshotExecution(Bases) (*ExecutionSnapshot, error)
}

func (p *LiveProvider) SnapshotExecution(flags Bases) (*ExecutionSnapshot, error) {
	p.mu.Lock()
	info, table, err := p.captureExecutionLocked(flags)
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return encodeExecutionSnapshot(info, table)
}

// Diagnostic capture does not wait behind learning or persistence. JSON is
// encoded only after the detached policy has left the provider lock.
func (p *LiveProvider) TrySnapshotExecution(flags Bases) (*ExecutionSnapshot, error) {
	if !p.mu.TryLock() {
		return nil, ErrExecutionSnapshotBusy
	}
	info, table, err := p.captureExecutionLocked(flags)
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return encodeExecutionSnapshot(info, table)
}

func (p *LiveProvider) captureExecutionLocked(flags Bases) (ExecutionProfileInfo, *LiveTable, error) {
	if !validBases(flags) {
		return ExecutionProfileInfo{}, nil, fmt.Errorf("invalid execution flag bases")
	}
	if err := validatePolicyTable(p.tbl); err != nil {
		return ExecutionProfileInfo{}, nil, err
	}
	clean := func(st *CellState) *CellState {
		if !st.tightened() {
			return nil
		}
		return &CellState{MinScoreSteps: st.MinScoreSteps, RVOLSteps: st.RVOLSteps, TurnSteps: st.TurnSteps, Forbidden: st.Forbidden, Gates: st.Gates}
	}
	table := &LiveTable{Version: p.tbl.Version, Global: clean(p.tbl.Global), Cells: map[string]*CellState{}, Axes: map[string]*CellState{}}
	for i, m := range []map[string]*CellState{p.tbl.Cells, p.tbl.Axes} {
		dst := table.Cells
		if i == 1 {
			dst = table.Axes
		}
		for k, st := range m {
			if c := clean(st); c != nil {
				dst[k] = c
			}
		}
	}
	bases := maxBases(flags, p.bases)
	if p.hasSavedPin {
		bases = maxBases(bases, p.savedPinned)
	}
	info := ExecutionProfileInfo{SchemaVersion: 1, Version: table.Version, Mode: p.mode, Bases: bases, Pinned: p.hasSavedPin, Reason: p.entryBlockReasonLocked()}
	info.EntryBlocked = info.Reason != ""
	return info, table, nil
}

type executionSnapshotArtifact struct {
	Info  ExecutionProfileInfo
	Table *LiveTable
}

func encodeExecutionSnapshot(info ExecutionProfileInfo, table *LiveTable) (*ExecutionSnapshot, error) {
	info.ID = ""
	data, err := json.Marshal(struct {
		Info  ExecutionProfileInfo
		Table *LiveTable
	}{info, table})
	if err != nil || len(data) > 8<<20 {
		return nil, fmt.Errorf("execution policy artifact invalid or over budget")
	}
	info.ID = historicalHash(data)
	return &ExecutionSnapshot{info: info, table: table, artifact: string(data)}, nil
}

func (s *ExecutionSnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.artifact)
}

// ParseExecutionSnapshot restores only a detached restriction calculator.
// It cannot learn, publish a policy, authorize entry or read financial files.
func ParseExecutionSnapshot(raw []byte) (*ExecutionSnapshot, error) {
	if len(raw) == 0 || len(raw) > 8<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid execution policy artifact")
	}
	var doc executionSnapshotArtifact
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil || doc.Table == nil || doc.Info.ID != "" || doc.Info.SchemaVersion != 1 || doc.Info.Version != doc.Table.Version ||
		!validBases(doc.Info.Bases) || (doc.Info.Mode != ModeOff && doc.Info.Mode != ModeObserve && doc.Info.Mode != ModeApply) ||
		doc.Info.EntryBlocked != (doc.Info.Reason != "") || validatePolicyTable(doc.Table) != nil {
		return nil, fmt.Errorf("invalid execution policy state")
	}
	canonical, err := json.Marshal(doc)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("execution policy artifact is not canonical")
	}
	view, err := encodeExecutionSnapshot(doc.Info, doc.Table)
	if err != nil || !bytes.Equal(view.Artifact(), raw) {
		return nil, fmt.Errorf("execution policy identity mismatch")
	}
	return view, nil
}

func (s *ExecutionSnapshot) Info() ExecutionProfileInfo { return s.info }
func (s *ExecutionSnapshot) Thresholds(c EntryCtx) (Thresholds, error) {
	if s.info.EntryBlocked {
		return Thresholds{Forbidden: true}, nil
	}
	if s.info.Mode == ModeOff {
		return Thresholds{}, nil
	}
	return resolvePolicyThresholds(s.table, c)
}
func (s *ExecutionSnapshot) Active(c EntryCtx) Thresholds {
	th, err := s.Thresholds(c)
	if err != nil {
		return Thresholds{Forbidden: true}
	}
	return th
}
func (s *ExecutionSnapshot) RequiresContext() bool {
	return s.info.Bases != (Bases{}) || s.table.Global != nil || len(s.table.Cells) > 0 || len(s.table.Axes) > 0
}
func (s *ExecutionSnapshot) Version() string                      { return fmt.Sprintf("t%d", s.info.Version) }
func (s *ExecutionSnapshot) Close()                               {}
func (s *ExecutionSnapshot) Observe(EntryCtx, Outcome, time.Time) {}
func (s *ExecutionSnapshot) Report(time.Time, float64, float64)   {}
