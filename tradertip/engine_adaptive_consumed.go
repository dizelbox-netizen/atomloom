package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
)

const adaptiveConsumedSchema = "consumed-adaptive-blocking-v1"
const adaptiveAuditSuffix = "+adaptive-blocking-v1"

type adaptiveBlockingRead struct {
	Source                                 *adaptiveSourceRef `json:",omitempty"`
	SourceIssue                            string             `json:",omitempty"`
	Schema, Mode                           string
	At, StartedAt, CapturedAt, CompletedAt time.Time
	State                                  string
	Tickers                                []string
	Blocked                                map[string]bool
	ObservedScale                          float64
	Issue                                  string `json:",omitempty"`
}

type adaptiveConsumedBinding struct {
	ObservationID              string    `json:"observationID"`
	Mode                       string    `json:"mode"`
	SnapshotID                 string    `json:"snapshotID,omitempty"`
	CapturedAt                 time.Time `json:"capturedAt"`
	Tickers                    int       `json:"tickers"`
	BlockedTickers             int       `json:"blockedTickers"`
	ScaleAtBlockingRead        float64   `json:"scaleAtBlockingRead"`
	ClockBoundToCycle          bool      `json:"clockBoundToCycle"`
	Scope                      string    `json:"scope"`
	FinalSizingVerified        bool      `json:"finalSizingVerified"`
	FinalCapitalChecksVerified bool      `json:"finalCapitalChecksVerified"`
}

// Both ordinary and recorded Cycle consume one coherent native blocking read.
// The source lock covers native reads, detached copies and the bounded source
// fingerprint; no disk, store or broker access occurs. Later sizing and
// submission keep their independent reads and references.
func (e *Engine) adaptiveBlocksObserved(quotes []Quote, at time.Time, capture bool) (map[string]bool, string) {
	blocked := map[string]bool{}
	started := time.Now()
	source := e.adaptiveSource()
	e.mu.Lock()
	required := e.adaptiveRequired
	e.mu.Unlock()
	var doc *adaptiveBlockingRead
	if capture && (source != nil || required) {
		doc = &adaptiveBlockingRead{Schema: adaptiveConsumedSchema, Mode: "UNAVAILABLE", At: at, StartedAt: started,
			Tickers: make([]string, 0, len(quotes)), Blocked: blocked}
		for _, q := range quotes {
			doc.Tickers = append(doc.Tickers, q.Ticker)
		}
	}
	if source != nil {
		source.mu.Lock()
		if doc != nil {
			doc.Source, doc.SourceIssue = source.consumedSourceReferenceLocked()
		}
		for _, q := range quotes {
			if source.blockedLocked(q.Ticker) {
				blocked[q.Ticker] = true
			}
		}
		if doc == nil {
			source.mu.Unlock()
		} else {
			doc.Mode, doc.ObservedScale = "CAPTURED", source.scaleLocked()
			cfg, state, history, err := source.snapshotInputLocked()
			doc.CapturedAt = time.Now()
			source.mu.Unlock()
			if err == nil {
				var frozen *adaptation.Snapshot
				frozen, err = finishAdaptiveSnapshot(cfg, state, history, doc.CapturedAt)
				if err == nil {
					doc.State = string(frozen.Artifact())
				}
			}
			if err != nil {
				doc.Issue = "original_snapshot_unavailable"
			}
		}
	}
	if doc == nil {
		return blocked, ""
	}
	if doc.CapturedAt.IsZero() {
		doc.CapturedAt = time.Now()
	}
	doc.CompletedAt = time.Now()
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > decisionAuditMaxRecord {
		return blocked, `{"Schema":"consumed-adaptive-blocking-v1","Issue":"capture_unavailable"}`
	}
	return blocked, string(raw)
}

func bindOriginalAdaptiveProfile(profile *executionprofile.Snapshot, raw string) (*executionprofile.Snapshot, error) {
	if raw == "" {
		return profile, nil
	}
	var doc adaptiveBlockingRead
	if decisionStrictJSON([]byte(raw), &doc) != nil || doc.Schema != adaptiveConsumedSchema || doc.Issue != "" {
		return nil, fmt.Errorf("original adaptive capture unavailable")
	}
	if doc.Mode == "UNAVAILABLE" {
		return replaceObservedProfileComponent(profile, "adaptive", nil, "source_missing_at_original_read")
	}
	if doc.Mode != "CAPTURED" {
		return nil, fmt.Errorf("unknown original adaptive mode")
	}
	if _, err := adaptation.Parse([]byte(doc.State)); err != nil {
		return nil, err
	}
	return replaceObservedProfileComponent(profile, "adaptive", []byte(doc.State), "")
}

func verifyConsumedAdaptive(profile string, envelope *decisionEnvelope, raw string, usedAt time.Time) (*adaptiveConsumedBinding, error) {
	configurationRaw, _, _, _, _, err := runtimeConfiguration(profile)
	if err != nil {
		return nil, err
	}
	var configuration struct{ ConfiguredComponents map[string]bool }
	var parts struct {
		Components []struct{ Name, State, Artifact string }
	}
	if json.Unmarshal(configurationRaw, &configuration) != nil || json.Unmarshal([]byte(profile), &parts) != nil {
		return nil, fmt.Errorf("adaptive profile unavailable")
	}
	var consumed EngineConfig
	if decisionDecodeFields(envelope.Input.Config, &consumed, decisionExternalFields, nil) != nil {
		return nil, fmt.Errorf("adaptive decision configuration unavailable")
	}
	configured := configuration.ConfiguredComponents["adaptive"]
	if raw == "" {
		if configured || len(consumed.BlockedTickers) != 0 {
			return nil, fmt.Errorf("original adaptive read missing")
		}
		for _, quote := range envelope.Input.Quotes {
			if quote.Trace.Blocked {
				return nil, fmt.Errorf("unbound adaptive trace")
			}
		}
		return nil, nil
	}
	var doc adaptiveBlockingRead
	if !configured || decisionStrictJSON([]byte(raw), &doc) != nil || doc.Schema != adaptiveConsumedSchema || doc.Issue != "" ||
		!doc.At.Equal(envelope.Input.At) || doc.StartedAt.IsZero() || doc.StartedAt.Before(doc.At) || doc.CapturedAt.Before(doc.StartedAt) || doc.CompletedAt.Before(doc.CapturedAt) ||
		doc.Blocked == nil || doc.Tickers == nil || len(doc.Tickers) != len(envelope.Input.Quotes) {
		return nil, fmt.Errorf("original adaptive blocking read invalid")
	}
	clockBound := envelope.Input.CycleInputsID != ""
	if clockBound && (usedAt.IsZero() || doc.CompletedAt.After(usedAt)) {
		return nil, fmt.Errorf("adaptive read outside original Cycle clocks")
	}
	var state, artifact string
	for _, part := range parts.Components {
		if part.Name == "adaptive" {
			state, artifact = part.State, part.Artifact
		}
	}
	result := &adaptiveConsumedBinding{ObservationID: researchstore.Hash([]byte(raw)), Mode: doc.Mode, CapturedAt: doc.CapturedAt,
		Tickers: len(doc.Tickers), ClockBoundToCycle: clockBound, Scope: "original_blocking_inputs_not_final_sizing_or_outcome_provenance"}
	var view *adaptation.Snapshot
	if doc.Mode == "CAPTURED" {
		if state != "CAPTURED" || artifact != doc.State {
			return nil, fmt.Errorf("profile does not retain original adaptive state")
		}
		view, err = adaptation.Parse([]byte(doc.State))
		if err != nil {
			return nil, err
		}
		_, scale, err := view.ReadNative("", doc.CapturedAt)
		if err != nil || scale != doc.ObservedScale {
			return nil, fmt.Errorf("adaptive observed scale mismatch")
		}
		result.SnapshotID, result.ScaleAtBlockingRead = view.Info().ID, scale
	} else if doc.Mode != "UNAVAILABLE" || state != "UNAVAILABLE" || artifact != "" || doc.State != "" || doc.ObservedScale != 0 {
		return nil, fmt.Errorf("invalid missing adaptive source declaration")
	}
	expected := map[string]bool{}
	for i, wire := range envelope.Input.Quotes {
		q, err := wire.restore()
		if err != nil || q.Ticker != doc.Tickers[i] {
			return nil, fmt.Errorf("adaptive quote sequence differs")
		}
		block := false
		if view != nil {
			block, _, err = view.ReadNative(q.Ticker, doc.CapturedAt)
			if err != nil {
				return nil, err
			}
		}
		if block {
			expected[q.Ticker] = true
		}
		// Auxiliary data quarantine strips entry features but retains the
		// native trace. Full primary-price replacement creates a fresh Quote
		// with Price=0 and clears it. Neither path removes cfg.BlockedTickers.
		trace := block && q.Price > 0
		if q.traceBlocked != trace {
			return nil, fmt.Errorf("decision adaptive trace differs from original read")
		}
	}
	if !reflect.DeepEqual(expected, doc.Blocked) || !reflect.DeepEqual(expected, consumed.BlockedTickers) {
		return nil, fmt.Errorf("decision consumed other adaptive blocks")
	}
	result.BlockedTickers = len(expected)
	return result, nil
}
