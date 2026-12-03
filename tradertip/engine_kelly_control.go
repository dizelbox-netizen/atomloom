package main

import (
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/researchstore"
	"tradertip/internal/trades"
)

type kellyControlWire struct {
	Schema, ID, DatasetID          string
	At                             time.Time
	ExpiresAt                      time.Time `json:",omitempty"`
	SourceGeneration, OutcomeEpoch uint64
	PerTradeRisk, Factor           float64
}

type kellyEntryControl struct {
	source   *trades.Store
	wire     kellyControlWire
	snapshot string // immutable original read; created before execution locks
}

func kellyControlForRead(r *kellySizingRead) kellyControlWire {
	w := kellyControlWire{Schema: "kelly-entry-control-v1", DatasetID: r.Admission.DatasetSHA256, At: r.At, SourceGeneration: r.SourceGeneration, OutcomeEpoch: r.OutcomeEpoch, PerTradeRisk: r.PerTradeRisk, Factor: r.Factor}
	// An unchanged file can contain an outcome not yet available at this read.
	// Once that outcome becomes available the causal prefix must be read again.
	for _, row := range r.Input {
		exit, err := time.Parse(time.RFC3339Nano, row.ExitTime)
		if err == nil && exit.After(r.At) && (w.ExpiresAt.IsZero() || exit.Before(w.ExpiresAt)) {
			w.ExpiresAt = exit
		}
	}
	raw, _ := json.Marshal(w)
	w.ID = researchstore.Hash(raw)
	return w
}

// Caller owns mu. A close invalidates control before its history is published;
// a history read overtaken by that close cannot publish an older calibration.
func (e *Engine) invalidateKellyControlLocked() {
	e.kellyOutcomeEpoch++
	e.kellyControl = nil
}

func (e *Engine) publishKellyControl(store *trades.Store, r *kellySizingRead) {
	if r.Mode != "CAPTURED" || r.Issue != "" || r.CaptureIssue != "" || r.Input == nil || r.SourceGeneration == 0 || !validFractionFlag(r.Factor, false) {
		return
	}
	version, ready := store.SnapshotVersion()
	if !ready || version != r.SourceGeneration {
		return
	}
	w := kellyControlForRead(r)
	original := *r
	original.ControlID, original.Before, original.After = w.ID, 0, 0
	snapshot, err := json.Marshal(original)
	if err != nil || len(snapshot) > decisionAuditMaxRecord {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.cfg.KellyCap || e.trades != store || e.kellyOutcomeEpoch != r.OutcomeEpoch || len(e.closedOutbox) != 0 {
		return
	}
	version, ready = store.SnapshotVersion()
	if !ready || version != r.SourceGeneration {
		return
	}
	e.kellyControl = &kellyEntryControl{source: store, wire: w, snapshot: string(snapshot)}
	r.ControlID = w.ID
}

// The final path copies private controller state and checks an atomic source
// generation. It never reads a file, calls a model/broker or waits on Store.mu.
func (e *Engine) currentKellyControl(now time.Time) (*kellyControlWire, error) {
	r, _ := e.observeKellyControl(now)
	if r.Outcome == "disabled" {
		return nil, nil
	}
	if r.Outcome != "allowed" {
		return nil, fmt.Errorf("Kelly entry %s; fresh admission required", r.Outcome)
	}
	return r.Control, nil
}

func (e *Engine) checkKellyCapital(a Action, basis *brokerEntryEvidence, now time.Time) error {
	return e.checkKellyCapitalObserved(a, basis, now, "pre_intent")
}
