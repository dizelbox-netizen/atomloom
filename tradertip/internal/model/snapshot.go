package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/trades"
)

var ErrSnapshotBusy = errors.New("research model busy; no snapshot captured")

// InferenceSnapshot has no learning, persistence or deployment operations.
// All mutable data are owned by the snapshot, never by the research analyzer.
// Its identity proves content equality, not independent validation or approval.
type InferenceSnapshot struct {
	id               string
	artifact         string
	state            snapshotArtifact
	stats            *Stats
	training         TrainingReport
	persistenceError string
}

type snapshotStatistics struct {
	Global      stat            `json:"global"`
	ByTick      map[string]stat `json:"byTicker"`
	GlobalClean stat            `json:"globalClean"`
	ByTickClean map[string]stat `json:"byTickerClean"`
	Recent      []regimeRecord  `json:"recent"`
}

// Only the fields actually read by RegimeBias are retained. Full source
// records stay in the account store; the training digest binds their identity.
type regimeRecord struct {
	Ticker        string  `json:"ticker"`
	Regime        string  `json:"regime"`
	ExitTime      string  `json:"exitTime"`
	EntryTime     string  `json:"entryTime"`
	PnLPct        float64 `json:"pnlPct"`
	ExitDistorted bool    `json:"exitDistorted"`
}

type snapshotArtifact struct {
	Version               int                `json:"version"`
	FeatureSchemaVersion  int                `json:"featureSchemaVersion"`
	TrainingPolicyVersion int                `json:"trainingPolicyVersion"`
	Enabled               bool               `json:"enabled"`
	Trades                int                `json:"trades"`
	NeedsRebuild          bool               `json:"needsRebuild"`
	StateReason           string             `json:"stateReason"`
	DatasetSHA256         string             `json:"datasetSHA256"`
	LatestOutcomeAt       time.Time          `json:"latestOutcomeAt"`
	Net                   mlp                `json:"net"`
	Statistics            snapshotStatistics `json:"statistics"`
}

// SnapshotInfo is safe to display. It contains no source trade records,
// checkpoint paths, comments, broker configuration or credentials.
type SnapshotInfo struct {
	ID                    string    `json:"id"`
	DatasetSHA256         string    `json:"datasetSHA256"`
	Trades                int       `json:"trades"`
	FeatureSchemaVersion  int       `json:"featureSchemaVersion"`
	TrainingPolicyVersion int       `json:"trainingPolicyVersion"`
	LatestOutcomeAt       time.Time `json:"latestOutcomeAt"`
	Usable                bool      `json:"usable"`
	Reason                string    `json:"reason,omitempty"`
}

// These explicit contracts fail closed when a new field has not been audited.
// Inference constants and algorithms are additionally bound by the code ID in
// the full release profile (not implemented by this content snapshot).
var analyzerSnapshotFields = map[string]string{
	"mu": "synchronization", "stats": "inference", "net": "inference",
	"path": "persistence_only", "nTr": "inference", "on": "inference",
	"history": "latest_outcome_and_dataset_provenance", "training": "dataset_provenance",
	"needsRebuild": "inference", "stateReason": "inference_hold",
	"persistenceError": "research_diagnostic", "rebuildRequests": "research_scheduler",
}

var statsSnapshotFields = map[string]string{
	"mu": "synchronization", "global": "statistics", "byTick": "statistics",
	"trades": "inference_regime_records", "globalClean": "statistics", "byTickClean": "statistics",
}

var networkSnapshotFields = map[string]string{
	"W1": "inference", "B1": "inference", "W2": "inference", "B2": "inference",
}

var aggregateSnapshotFields = map[string]string{
	"N": "statistics", "Wins": "statistics", "WinSum": "statistics", "LossSum": "statistics",
	"WinSumPct": "statistics", "LossSumPct": "statistics",
}

func classifiedSnapshotFields(typ reflect.Type, fields map[string]string) error {
	if typ.NumField() != len(fields) {
		return fmt.Errorf("%s snapshot field contract is incomplete", typ.Name())
	}
	for i := 0; i < typ.NumField(); i++ {
		if fields[typ.Field(i).Name] == "" {
			return fmt.Errorf("unclassified %s snapshot field", typ.Name())
		}
	}
	return nil
}

// Snapshot copies a coherent view without waiting for research locks or disk.
// A busy or invalid source returns an error, never a stale previous snapshot.
// Call before installing the resulting snapshot in an execution profile.
func (a *Analyzer) Snapshot() (*InferenceSnapshot, error) {
	if a == nil {
		return nil, errors.New("research model absent")
	}
	if err := classifiedSnapshotFields(reflect.TypeOf(Analyzer{}), analyzerSnapshotFields); err != nil {
		return nil, err
	}
	if err := classifiedSnapshotFields(reflect.TypeOf(Stats{}), statsSnapshotFields); err != nil {
		return nil, err
	}
	if err := classifiedSnapshotFields(reflect.TypeOf(mlp{}), networkSnapshotFields); err != nil {
		return nil, err
	}
	if err := classifiedSnapshotFields(reflect.TypeOf(stat{}), aggregateSnapshotFields); err != nil {
		return nil, err
	}
	if !a.mu.TryRLock() {
		return nil, ErrSnapshotBusy
	}
	defer a.mu.RUnlock()
	if a.stats == nil || a.net == nil || a.nTr < 0 || len(a.history) != a.nTr || a.training.Accepted != a.nTr {
		return nil, errors.New("inconsistent research model state")
	}
	if !a.stats.mu.TryRLock() {
		return nil, ErrSnapshotBusy
	}
	defer a.stats.mu.RUnlock()
	st := snapshotStatistics{Global: a.stats.global, GlobalClean: a.stats.globalClean,
		ByTick: map[string]stat{}, ByTickClean: map[string]stat{}, Recent: make([]regimeRecord, 0, len(a.stats.trades))}
	for k, v := range a.stats.byTick {
		if v == nil {
			return nil, errors.New("invalid model statistics")
		}
		st.ByTick[k] = *v
	}
	for k, v := range a.stats.byTickClean {
		if v == nil {
			return nil, errors.New("invalid clean model statistics")
		}
		st.ByTickClean[k] = *v
	}
	for _, t := range a.stats.trades {
		st.Recent = append(st.Recent, regimeRecord{Ticker: t.Ticker, Regime: t.Regime, ExitTime: t.ExitTime,
			EntryTime: t.EntryTime, PnLPct: t.PnLPct, ExitDistorted: t.ExitDistorted})
	}
	var latest time.Time
	for _, t := range a.history {
		exit, err := time.Parse(time.RFC3339Nano, t.ExitTime)
		if err != nil {
			return nil, errors.New("invalid model outcome time")
		}
		if exit.After(latest) {
			latest = exit.UTC()
		}
	}
	if a.nTr > 0 && a.training.DatasetSHA256 == "" {
		return nil, errors.New("model dataset identity missing")
	}
	state := snapshotArtifact{Version: 1, FeatureSchemaVersion: featureSchemaVersion, TrainingPolicyVersion: trainingPolicyVersion,
		Enabled: a.on, Trades: a.nTr, NeedsRebuild: a.needsRebuild, StateReason: a.stateReason,
		DatasetSHA256: a.training.DatasetSHA256, LatestOutcomeAt: latest, Net: *a.net, Statistics: st}
	data, err := json.Marshal(state) // rejects non-finite network and statistics
	if err != nil {
		return nil, errors.New("model snapshot contains invalid numbers")
	}
	h := sha256.Sum256(data)
	copyStats := NewStats()
	copyStats.global, copyStats.globalClean = st.Global, st.GlobalClean
	for k, v := range st.ByTick {
		c := v
		copyStats.byTick[k] = &c
	}
	for k, v := range st.ByTickClean {
		c := v
		copyStats.byTickClean[k] = &c
	}
	for _, r := range st.Recent {
		copyStats.trades = append(copyStats.trades, trades.Trade{Ticker: r.Ticker, Regime: r.Regime, ExitTime: r.ExitTime,
			EntryTime: r.EntryTime, PnLPct: r.PnLPct, ExitDistorted: r.ExitDistorted})
	}
	return &InferenceSnapshot{id: hex.EncodeToString(h[:]), artifact: string(data), state: state, stats: copyStats,
		training: a.training.clone(), persistenceError: a.persistenceError}, nil
}

func (s *InferenceSnapshot) Info() SnapshotInfo {
	if s == nil {
		return SnapshotInfo{Reason: "snapshot_absent"}
	}
	a := s.state
	info := SnapshotInfo{ID: s.id, DatasetSHA256: a.DatasetSHA256, Trades: a.Trades,
		FeatureSchemaVersion: a.FeatureSchemaVersion, TrainingPolicyVersion: a.TrainingPolicyVersion, LatestOutcomeAt: a.LatestOutcomeAt}
	switch {
	case !a.Enabled:
		info.Reason = "model_disabled"
	case a.NeedsRebuild:
		info.Reason = "rebuild_required"
	case a.Trades == 0:
		info.Reason = "no_training_observations"
	default:
		info.Usable = true
	}
	return info
}

// Artifact returns an independent byte slice for offline evidence storage. It
// is deliberately absent from HTTP responses and carries no release authority.
func (s *InferenceSnapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.artifact)
}

type Estimate struct {
	Bias    float64
	NetEdge float64
}

// ResearchInfo describes exactly this captured model. Retrospective accuracy
// remains explicitly retrospective, even when presented beside an identity.
func (s *InferenceSnapshot) ResearchInfo(history []trades.Trade) Info {
	if s == nil {
		return Info{}
	}
	view := &Analyzer{stats: s.stats, nTr: s.state.Trades, on: s.state.Enabled,
		training: s.training, needsRebuild: s.state.NeedsRebuild, stateReason: s.state.StateReason,
		persistenceError: s.persistenceError}
	return view.Info(history)
}

// Evaluate uses explicit market time, preserving decay without allowing labels
// learned later than that time to leak into a historical decision.
func (s *InferenceSnapshot) Evaluate(f Features, at time.Time) Estimate {
	if !s.Info().Usable || !finiteFeatures(f) || at.IsZero() || at.Before(s.state.LatestOutcomeAt) {
		return Estimate{}
	}
	var edge float64
	if s.state.Trades >= minNetTrades {
		edge = (s.state.Net.predict(featureVector(f)) - .5) * 2
	}
	bias := s.stats.RegimeBias(f.Ticker, f.Regime, at)
	return Estimate{Bias: .7*bias + .3*edge, NetEdge: edge}
}
