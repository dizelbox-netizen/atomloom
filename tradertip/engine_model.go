package main

import (
	"errors"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/model"
)

// SetModel owns a frozen view independently of research rebuilds. A Sandbox
// grant must bind this exact view before it can influence broker entries.
func (e *Engine) SetModel(m *model.Analyzer) {
	var frozen *model.InferenceSnapshot
	var issue string
	if m != nil {
		var err error
		frozen, err = m.Snapshot()
		if err != nil {
			issue = "snapshot_invalid"
			if errors.Is(err, model.ErrSnapshotBusy) {
				issue = "snapshot_busy"
			}
		}
	}
	e.modelMu.Lock()
	e.model, e.modelSnapshot, e.modelSnapshotIssue = m, frozen, issue
	e.modelConfigured = e.modelConfigured || m != nil
	e.modelMu.Unlock()
}

// Model returns only the researcher, for UI analysis and rebuilding. Mutating
// it cannot alter the separately owned inference snapshot.
func (e *Engine) Model() *model.Analyzer {
	e.modelMu.RLock()
	defer e.modelMu.RUnlock()
	return e.model
}

type modelExecutionState struct {
	Mode              string             `json:"mode"`
	Snapshot          model.SnapshotInfo `json:"snapshot"`
	SnapshotIssue     string             `json:"snapshotIssue,omitempty"`
	EntriesBlocked    bool               `json:"entriesBlocked"`
	ExecutionEligible bool               `json:"executionEligible"`
	LiveAuthorized    bool               `json:"liveAuthorized"`
}

func (e *Engine) modelState() modelExecutionState {
	if e == nil {
		return modelExecutionState{Mode: "RESEARCH_ONLY"}
	}
	e.modelMu.RLock()
	configured, snapshot, issue := e.modelConfigured, e.modelSnapshot, e.modelSnapshotIssue
	e.modelMu.RUnlock()
	state := modelExecutionState{Mode: "DISABLED", Snapshot: snapshot.Info(), SnapshotIssue: issue}
	if !configured {
		return state
	}
	if _, backed := e.br.(broker.AccountSnapshotter); backed {
		state.Mode, state.EntriesBlocked = "RESEARCH_ONLY", true
		if e.experienceInferenceAllowed(state.Snapshot, time.Now()) {
			state.Mode, state.EntriesBlocked, state.ExecutionEligible = "SANDBOX_REVIEWED", false, true
		}
		return state
	}
	state.Mode = "FROZEN_RESEARCH"
	if snapshot == nil {
		state.Mode = "UNAVAILABLE"
	}
	return state
}

func (e *Engine) inferenceModel() *model.InferenceSnapshot {
	return e.inferenceModelAt(time.Now())
}

func (e *Engine) inferenceModelAt(at time.Time) *model.InferenceSnapshot {
	e.modelMu.RLock()
	snapshot := e.modelSnapshot
	e.modelMu.RUnlock()
	if _, backed := e.br.(broker.AccountSnapshotter); backed {
		if !e.experienceInferenceAllowed(snapshot.Info(), at) {
			return nil
		}
	}
	return snapshot
}

// Startup proves the full definition. Inference additionally checks the current
// selection, account and exact frozen model. Submission rechecks the entire
// current definition and the resulting decision.
func (e *Engine) experienceInferenceAllowed(snapshot model.SnapshotInfo, at time.Time) bool {
	profile := e.portfolioProfile
	return profile != nil && profile.matchesExperience(profile.startup, snapshot, at) &&
		e.checkPortfolioSelection() == nil && e.checkPortfolioAccount(profile) == nil &&
		profile.grant.CheckDefinition(profile.startup, at) == nil
}
