package main

// The receipt travels with the results of ONE paired provider call. Capturing
// it is opt-in; verification is offline and has no readers, clocks or broker.
import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/ai2runtime"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

const ai2ConsumedSchema = "ai2-consumed-observation-v1"
const decisionConsumedAuditSchema = "decision-parameter-audit-v2"
const ai2SnapshotAuditSuffix = "+ai2-snapshots"

type ai2ConsumedObservation struct {
	Schema     string           `json:"schema"`
	ReceivedAt time.Time        `json:"receivedAt"`           // all recorded source bytes/results available
	Trace      ai2ProviderTrace `json:"trace"`                // At is the actual eligibility/request clock
	SnapshotID string           `json:"snapshotID,omitempty"` // journal reference to the original Trace.State
}

type ai2ConsumedBinding struct {
	Ticker            string    `json:"ticker"`
	ObservationID     string    `json:"observationID"`
	RuntimeID         string    `json:"runtimeID"`
	RulesID           string    `json:"rulesID"`
	ReleaseID         string    `json:"releaseID,omitempty"`
	RecordID          string    `json:"recordID,omitempty"`
	RequestedAt       time.Time `json:"requestedAt"`
	ReceivedAt        time.Time `json:"receivedAt"`
	UsedAt            time.Time `json:"usedAt"`
	Sources           []string  `json:"sources"`
	CandidateEligible bool      `json:"candidateEligible"`
}

func ai2ObservationHash(raw string) string { return researchstore.Hash([]byte(raw)) }

func ai2ObservedSignalsAt(a *AI2, ticker string, at time.Time) (strategy.Result, strategy.Result) {
	var trace ai2ProviderTrace
	m, p := ai2ResultsAt(a, ticker, at, &trace)
	// No additional reads are allowed here, including on capture failure.
	observation := ai2ConsumedObservation{Schema: ai2ConsumedSchema, ReceivedAt: time.Now(), Trace: trace}
	if a == nil {
		observation.Trace.Issue = "source_unavailable"
	}
	if len(observation.Trace.State) > strategy.MaxProviderObservation/2 {
		observation.Trace.State = ""
		observation.Trace.Issue = "snapshot_over_budget"
	}
	raw, err := json.Marshal(observation)
	if err != nil || len(raw) > strategy.MaxProviderObservation {
		return m, p // absent evidence must never be advertised as verified
	}
	return strategy.WithProviderObservation(m, string(raw)), strategy.WithProviderObservation(p, string(raw))
}

func collectConsumedAI2(quotes []Quote) ([]string, []string, error) {
	var rows, snapshots []string
	seen := make(map[string]bool)
	total := 0
	for _, q := range quotes {
		if q.ai2ObservationID == "" && q.ai2Observation == "" {
			continue
		}
		raw := q.ai2Observation
		if raw == "" || len(raw) > strategy.MaxProviderObservation || q.ai2ObservationID != ai2ObservationHash(raw) {
			return nil, nil, fmt.Errorf("consumed AI2 receipt unavailable")
		}
		var observation ai2ConsumedObservation
		if decisionStrictJSON([]byte(raw), &observation) != nil || observation.Schema != ai2ConsumedSchema || observation.SnapshotID != "" {
			return nil, nil, fmt.Errorf("consumed AI2 receipt invalid")
		}
		if state := observation.Trace.State; state != "" {
			canonical, err := json.Marshal(observation)
			if len(state) > strategy.MaxProviderObservation/2 || err != nil || string(canonical) != raw {
				return nil, nil, fmt.Errorf("consumed AI2 receipt cannot be preserved")
			}
			observation.SnapshotID = ai2ObservationHash(state)
			observation.Trace.State = ""
			if !seen[observation.SnapshotID] {
				seen[observation.SnapshotID] = true
				total += len(state)
				snapshots = append(snapshots, state)
			}
			compact, err := json.Marshal(observation)
			if err != nil {
				return nil, nil, err
			}
			raw = string(compact)
		}
		total += len(raw)
		// Account for JSON string escaping and leave room for profile/metadata.
		if total > decisionAuditMaxRecord/4 || len(rows) >= 4096 {
			return nil, nil, fmt.Errorf("consumed AI2 receipts over budget")
		}
		rows = append(rows, raw)
	}
	return rows, snapshots, nil
}

func verifyConsumedAI2(envelope *decisionEnvelope, rows []string, capturedAt ...time.Time) ([]ai2ConsumedBinding, error) {
	return verifyConsumedAI2WithSnapshots(envelope, rows, nil, capturedAt...)
}

func verifyConsumedAI2WithSnapshots(envelope *decisionEnvelope, rows, snapshots []string, capturedAt ...time.Time) ([]ai2ConsumedBinding, error) {
	if envelope == nil || len(rows) > 4096 || len(snapshots) > len(rows) {
		return nil, fmt.Errorf("bounded AI2 decision observation required")
	}
	usedAt := envelope.Input.At
	if len(capturedAt) > 1 {
		return nil, fmt.Errorf("one bound AI2 consumption clock required")
	}
	if len(capturedAt) == 1 {
		if capturedAt[0].IsZero() || capturedAt[0].Before(envelope.Input.At) {
			return nil, fmt.Errorf("AI2 capture clock precedes decision argument")
		}
		usedAt = capturedAt[0]
	}
	expected := map[string]decisionQuote{}
	for _, wire := range envelope.Input.Quotes {
		if wire.Trace.AI2ObservationID != "" {
			if _, duplicate := expected[wire.Trace.AI2ObservationID]; duplicate {
				return nil, fmt.Errorf("AI2 receipt reused across decision quotes")
			}
			expected[wire.Trace.AI2ObservationID] = wire
		}
	}
	if len(expected) != len(rows) {
		return nil, fmt.Errorf("AI2 receipt coverage differs from consumed decisions")
	}
	var bindings []ai2ConsumedBinding
	total := 0
	states := make(map[string]string, len(snapshots))
	parsed := make(map[string]*ai2runtime.Snapshot, len(snapshots))
	for _, raw := range snapshots {
		total += len(raw)
		if raw == "" || len(raw) > strategy.MaxProviderObservation/2 || total > decisionAuditMaxRecord/4 {
			return nil, fmt.Errorf("AI2 snapshot verification budget exceeded")
		}
		id := ai2ObservationHash(raw)
		if _, duplicate := states[id]; duplicate {
			return nil, fmt.Errorf("AI2 snapshot repeated in journal")
		}
		states[id] = raw
	}
	for _, raw := range rows {
		total += len(raw)
		if len(raw) > strategy.MaxProviderObservation || total > decisionAuditMaxRecord/4 {
			return nil, fmt.Errorf("AI2 receipt verification budget exceeded")
		}
		var observation ai2ConsumedObservation
		if decisionStrictJSON([]byte(raw), &observation) != nil || observation.Schema != ai2ConsumedSchema {
			return nil, fmt.Errorf("AI2 receipt invalid")
		}
		snapshotID := observation.SnapshotID
		if snapshotID != "" {
			canonical, err := json.Marshal(observation)
			snapshot, ok := states[snapshotID]
			if err != nil || string(canonical) != raw || !ok || observation.Trace.State != "" {
				return nil, fmt.Errorf("AI2 receipt snapshot reference invalid")
			}
			observation.SnapshotID = ""
			observation.Trace.State = snapshot
			// The decision binds the full original receipt by hash.
			original, err := json.Marshal(observation)
			if err != nil || len(original) > strategy.MaxProviderObservation {
				return nil, fmt.Errorf("AI2 receipt reconstruction failed")
			}
			raw = string(original)
		}
		id := ai2ObservationHash(raw)
		wire, ok := expected[id]
		if !ok {
			return nil, fmt.Errorf("AI2 receipt identity not consumed by decision")
		}
		delete(expected, id)
		trace := observation.Trace
		if trace.Issue != "" || trace.At.IsZero() || observation.ReceivedAt.IsZero() || observation.ReceivedAt.Before(trace.At) || observation.ReceivedAt.After(usedAt) {
			return nil, fmt.Errorf("AI2 receipt unavailable or outside decision clocks")
		}
		state := parsed[snapshotID]
		if state == nil {
			var err error
			state, err = ai2runtime.Parse([]byte(trace.State))
			if err != nil {
				return nil, err
			}
			if snapshotID != "" {
				parsed[snapshotID] = state
			}
		}
		original, err := state.At(trace.Ticker, trace.At)
		if err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(original.Module, trace.Module) || !reflect.DeepEqual(original.Forecast, trace.Forecast) {
			return nil, fmt.Errorf("AI2 original provider result differs from native replay")
		}
		// Preserve both clocks. A grant expiring in between is not retroactively
		// certified just because the original request once passed admission.
		used, err := state.At(trace.Ticker, usedAt)
		if err != nil {
			return nil, err
		}
		q, err := wire.restore()
		if err != nil || q.Ticker != trace.Ticker {
			return nil, fmt.Errorf("AI2 receipt ticker differs from decision")
		}
		binding := ai2ConsumedBinding{Ticker: q.Ticker, ObservationID: id, RuntimeID: state.ID(), RulesID: state.Rules().ID(),
			ReleaseID: original.ReleaseID, RecordID: original.RecordSHA256,
			RequestedAt: trace.At, ReceivedAt: observation.ReceivedAt, UsedAt: usedAt, CandidateEligible: original.CandidateEligible}
		for _, component := range []struct {
			original, current strategy.Result
			slot              int
		}{
			{original.Module, used.Module, 13}, {original.Forecast, used.Forecast, 14},
		} {
			r := component.original
			score, selected := q.StratsMap[r.Name]
			fired, present := q.StratsFired[r.Name]
			if len(q.Strats) != 0 && len(q.Strats) != strategy.NStrategies {
				return nil, fmt.Errorf("AI2 feature vector has invalid length")
			}
			if !selected && !present {
				if len(q.Strats) != 0 && q.Strats[component.slot] != 0 {
					return nil, fmt.Errorf("disabled AI2 source has a nonzero consumed feature")
				}
				continue
			}
			if !selected || !present || score != r.Score || fired != r.Fired || component.current.Score != score || component.current.Fired != fired {
				return nil, fmt.Errorf("decision consumed a different or expired AI2 result")
			}
			if len(q.Strats) != 0 && (len(q.Strats) != strategy.NStrategies || q.Strats[component.slot] != r.Score) {
				return nil, fmt.Errorf("AI2 feature vector differs from provider receipt")
			}
			binding.Sources = append(binding.Sources, r.Name)
		}
		if len(binding.Sources) == 0 {
			return nil, fmt.Errorf("AI2 receipt has no selected consumed source")
		}
		bindings = append(bindings, binding)
	}
	if len(parsed) != len(states) {
		return nil, fmt.Errorf("AI2 snapshot not used by any receipt")
	}
	return bindings, nil
}
