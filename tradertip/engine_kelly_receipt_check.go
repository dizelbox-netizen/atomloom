package main

import (
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/strictjson"
)

func copyKellySources(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for id, raw := range in {
		out[id] = raw // immutable strings, never an execution capability
	}
	return out
}

func replayKellySource(raw, id string, at time.Time) (*kellyControlWire, error) {
	var source kellySizingRead
	if len(raw) == 0 || len(raw) > maxKellyReceiptSourceBytes || strictjson.Check([]byte(raw)) != nil || decisionStrictJSON([]byte(raw), &source) != nil ||
		source.Schema != kellySizingSchema && source.Schema != legacyRiskKellySizingSchema && source.Schema != legacyVersionedKellySizingSchema || source.Mode != "CAPTURED" || !source.Enabled || source.Before != 0 || source.After != 0 || source.ControlID != id {
		return nil, fmt.Errorf("original bounded Kelly control source required")
	}
	if err := verifyKellySizingRead(&source, source.StartedAt, at, true, source.PerTradeRisk); err != nil {
		return nil, err
	}
	w := kellyControlForRead(&source)
	if w.ID != id || !validFractionFlag(w.Factor, false) {
		return nil, fmt.Errorf("Kelly control identity differs from admitted history")
	}
	return &w, nil
}

func sameKellyControl(a, b *kellyControlWire) bool {
	return a != nil && b != nil && a.Schema == b.Schema && a.ID == b.ID && a.DatasetID == b.DatasetID && a.At.Equal(b.At) && a.ExpiresAt.Equal(b.ExpiresAt) &&
		a.SourceGeneration == b.SourceGeneration && a.OutcomeEpoch == b.OutcomeEpoch && a.PerTradeRisk == b.PerTradeRisk && a.Factor == b.Factor
}

func replayKellyGate(r kellyControlRead, sources map[string]string, used map[string]bool) error {
	if r.At.IsZero() || !r.Enabled || r.PendingOutcomes < 0 {
		return fmt.Errorf("required Kelly control observation missing")
	}
	switch r.Mode {
	case "BUSY":
		empty := kellyControlRead{At: r.At, Enabled: true, Mode: "BUSY", Outcome: "control_busy"}
		if !reflect.DeepEqual(r, empty) {
			return fmt.Errorf("busy Kelly observation invented a source snapshot")
		}
	case "OBSERVED":
		if !r.HasSource && (r.SourceGeneration != 0 || r.SourceReady || r.SourceMatches) || !r.RiskAvailable && r.ConfiguredRisk != 0 || r.Control == nil && r.SourceMatches {
			return fmt.Errorf("missing Kelly source invented observed state")
		}
		if r.Control != nil {
			id := r.Control.ID
			w, err := replayKellySource(sources[id], id, r.At)
			if err != nil || !sameKellyControl(w, r.Control) {
				return fmt.Errorf("Kelly control not bound to its original admitted source")
			}
			used[id] = true
		}
	default:
		return fmt.Errorf("unknown or disabled required Kelly control observation")
	}
	if kellyGateOutcome(r) != r.Outcome {
		return fmt.Errorf("Kelly gate differs from observed generation, epoch, risk or availability")
	}
	return nil
}

func verifyKellyEntryChecks(o *entryPreflightObservation, sources map[string]string, checks []kellyEntryCheck) error {
	if o == nil || len(checks) == 0 || len(checks) > maxEntryEvidenceChecks || len(sources) > maxEntryEvidenceChecks {
		return fmt.Errorf("original Kelly checks missing or over budget")
	}
	size := 0
	for id, raw := range sources {
		if !decisionValidHash(id) {
			return fmt.Errorf("invalid Kelly source identity")
		}
		size += len(raw)
	}
	if size > maxKellyReceiptSourceBytes {
		return fmt.Errorf("Kelly source evidence over budget")
	}
	used := map[string]bool{}
	prior, phase := o.CompletedAt, 0
	for i, c := range checks {
		stage := map[string]int{"pre_intent": 1, "pre_dispatch": 2, "adapter_guard": 3}[c.Stage]
		if stage == 0 || stage < phase || c.StartedAt.Before(prior) || c.Gate.At.Before(c.StartedAt) || c.CompletedAt.Before(c.Gate.At) || c.Action != o.Action {
			return fmt.Errorf("Kelly action, stage or clocks differ from request")
		}
		phase, prior = stage, c.CompletedAt
		if err := replayKellyGate(c.Gate, sources, used); err != nil {
			return err
		}
		expected := c
		expected.Equity, expected.BaseFraction, expected.UpperPrice, expected.StopDistance = 0, 0, 0, 0
		expected.CapitalCapacity, expected.RiskCapacity, expected.Notional, expected.StopRisk = 0, 0, 0, 0
		expected.Outcome = c.Gate.Outcome
		switch c.Kind {
		case "gate":
			if c.Stage == "pre_intent" {
				return fmt.Errorf("initial Kelly receipt requires actual capital admission")
			}
		case "capital":
			if c.Gate.Outcome == "allowed" {
				basis := replayEntryBasis(o)
				a := c.Action.action()
				expected.Outcome = "basis_invalid"
				if basis.baseFraction > 0 && a.StopDist > 0 && finiteReplay(a.StopDist) && basis.validate(a, c.Gate.At) == nil {
					expected.Equity, expected.BaseFraction, expected.UpperPrice = o.Account.Equity, basis.baseFraction, o.UpperPrice
					expected.StopDistance, expected.CapitalCapacity, expected.RiskCapacity, expected.Notional, expected.StopRisk = kellyCapitalValues(a, expected.Equity, expected.BaseFraction, expected.UpperPrice, c.Gate.Control)
					expected.Outcome = "allowed"
					if !nonnegativeEntryAmount(expected.CapitalCapacity) || !nonnegativeEntryAmount(expected.RiskCapacity) || !nonnegativeEntryAmount(expected.Notional) || !nonnegativeEntryAmount(expected.StopRisk) || expected.Notional > expected.CapitalCapacity || expected.StopRisk > expected.RiskCapacity {
						expected.Outcome = "cap_exceeded"
					}
				}
			}
		default:
			return fmt.Errorf("unknown Kelly check kind")
		}
		if !reflect.DeepEqual(c, expected) {
			return fmt.Errorf("Kelly cap arithmetic or outcome differs from original inputs")
		}
		if c.Gate.Outcome == "allowed" && c.Gate.ConfiguredRisk != o.RiskConfig.PerTradeRisk {
			return fmt.Errorf("allowed Kelly control changed preflight risk configuration")
		}
		if c.Outcome != "allowed" && i != len(checks)-1 {
			return fmt.Errorf("Kelly refusal followed by another entry check")
		}
	}
	if len(used) != len(sources) {
		return fmt.Errorf("unconsumed Kelly source appended to receipt")
	}
	return nil
}

func verifyKellyPreflightPair(first, last entryPreflightRecord) (bool, error) {
	if first.KellyRequired == nil || !*first.KellyRequired || first.KellyAdapterGuardRequired == nil || last.KellyRequired == nil || !*last.KellyRequired || last.KellyAdapterGuardRequired == nil || *first.KellyAdapterGuardRequired != *last.KellyAdapterGuardRequired {
		return false, fmt.Errorf("original required Kelly or adapter contract missing")
	}
	if err := verifyKellyEntryChecks(first.Preflight, last.KellySources, last.KellyChecks); err != nil {
		return false, err
	}
	if len(last.KellyChecks) < len(first.KellyChecks) || !reflect.DeepEqual(last.KellyChecks[:len(first.KellyChecks)], first.KellyChecks) {
		return false, fmt.Errorf("final Kelly checks replaced their original preparation")
	}
	for id, raw := range first.KellySources {
		if last.KellySources[id] != raw {
			return false, fmt.Errorf("final Kelly history replaced original source bytes")
		}
	}
	for _, c := range last.KellyChecks {
		if c.CompletedAt.After(last.At) || c.Stage != "pre_intent" && c.StartedAt.Before(first.At) {
			return false, fmt.Errorf("Kelly checks outside original preparation/conclusion clocks")
		}
		if last.AdapterCalled && c.CompletedAt.After(last.ResponseAt) {
			return false, fmt.Errorf("Kelly check recorded after adapter response")
		}
	}
	c := last.KellyChecks[len(last.KellyChecks)-1]
	requiredStage := "pre_dispatch"
	if *first.KellyAdapterGuardRequired && last.AdapterCalled {
		requiredStage = "adapter_guard"
	}
	stagePresent := c.Stage == requiredStage
	covered := stagePresent && (!last.AdapterCalled || *first.KellyAdapterGuardRequired)
	if last.AdapterCalled && last.Outcome != "adapter_guard_unsent" {
		if !stagePresent || c.Kind != "capital" || c.Outcome != "allowed" {
			return false, fmt.Errorf("adapter lacks its original final allowed Kelly capital check")
		}
	} else if c.Outcome != "allowed" && last.Outcome != "not_dispatched" && last.Outcome != "adapter_guard_unsent" {
		return false, fmt.Errorf("Kelly refusal invented an adapter execution")
	}
	return covered, nil
}
