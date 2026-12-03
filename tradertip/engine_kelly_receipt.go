package main

import (
	"fmt"
	"math"
	"time"
)

const entryKellyPreflightRecordSchema = "entry-preflight-request-v3-kelly-control"
const maxKellyReceiptSourceBytes = maxEntryPreflightBytes / 4 // technical evidence budget, no truncation

type kellyControlRead struct {
	At                                                   time.Time
	Enabled                                              bool
	Mode, Outcome                                        string
	HasSource, SourceMatches, SourceReady, RiskAvailable bool
	SourceGeneration, OutcomeEpoch                       uint64
	PendingOutcomes                                      int
	ConfiguredRisk                                       float64
	Control                                              *kellyControlWire `json:",omitempty"`
}

type kellyEntryCheck struct {
	StartedAt, CompletedAt                            time.Time
	Stage, Kind, Outcome                              string
	Action                                            entryFinancialAction
	Gate                                              kellyControlRead
	Equity, BaseFraction, UpperPrice, StopDistance    float64
	CapitalCapacity, RiskCapacity, Notional, StopRisk float64
}

func kellyGateOutcome(r kellyControlRead) string {
	if !r.Enabled {
		return "disabled"
	}
	if r.Mode == "BUSY" {
		return "control_busy"
	}
	if !r.HasSource || r.Control == nil || !r.SourceMatches || !r.RiskAvailable {
		return "control_missing"
	}
	w := r.Control
	if r.PendingOutcomes != 0 || r.OutcomeEpoch != w.OutcomeEpoch || !r.SourceReady || r.SourceGeneration != w.SourceGeneration || r.At.Before(w.At) ||
		!w.ExpiresAt.IsZero() && !r.At.Before(w.ExpiresAt) || !validFractionFlag(w.Factor, false) || !validFractionFlag(w.PerTradeRisk, false) || r.ConfiguredRisk != w.PerTradeRisk {
		return "control_stale"
	}
	return "allowed"
}

// Snapshot only private runtime state and atomic observed Store generation.
// The immutable source bytes were encoded at admission, outside order/trade locks.
func (e *Engine) observeKellyControl(now time.Time) (kellyControlRead, string) {
	return e.observeKellyControlWithClock(func() time.Time { return now })
}

func (e *Engine) observeKellyControlWithClock(clock func() time.Time) (kellyControlRead, string) {
	r := kellyControlRead{Enabled: e.cfg.KellyCap, Mode: "DISABLED"}
	if !r.Enabled {
		r.At = clock()
		r.Outcome = "disabled"
		return r, ""
	}
	if !e.mu.TryLock() {
		r.At = clock()
		r.Mode, r.Outcome = "BUSY", "control_busy"
		return r, ""
	}
	source, current, rk := e.trades, e.kellyControl, e.rk
	r.Mode, r.OutcomeEpoch, r.PendingOutcomes = "OBSERVED", e.kellyOutcomeEpoch, len(e.closedOutbox)
	e.mu.Unlock()
	r.HasSource, r.RiskAvailable = source != nil, rk != nil
	r.SourceGeneration, r.SourceReady = source.SnapshotVersion()
	if rk != nil {
		r.ConfiguredRisk = rk.Config().PerTradeRisk
	}
	original := ""
	if current != nil {
		w := current.wire
		r.Control, r.SourceMatches, original = &w, current.source == source, current.snapshot
	}
	r.At = clock()
	r.Outcome = kellyGateOutcome(r)
	return r, original
}

// Kelly receipt fields are request-owned under orderMu, including the adapter
// callback. They are copied only after that callback returns; Engine.mu is not
// needed and a busy-state refusal never blocks merely to log its own refusal.
func appendKellyCheck(basis *brokerEntryEvidence, c kellyEntryCheck, source string) error {
	if basis == nil || basis.preflight == nil || !c.Gate.Enabled {
		return nil
	}
	if len(basis.kellyChecks) >= maxEntryEvidenceChecks {
		basis.kellyIssue = "kelly_checks_over_budget"
		return fmt.Errorf("Kelly receipt checks over budget")
	}
	if c.Gate.Control != nil {
		id := c.Gate.Control.ID
		if source == "" {
			basis.kellyIssue = "kelly_original_source_missing"
			return fmt.Errorf("original Kelly receipt source unavailable")
		}
		if basis.kellySources == nil {
			basis.kellySources = map[string]string{}
		}
		if old, exists := basis.kellySources[id]; exists {
			if old != source {
				basis.kellyIssue = "kelly_source_conflict"
				return fmt.Errorf("Kelly receipt source identity conflict")
			}
		} else {
			if basis.kellySourceBytes+len(source) > maxKellyReceiptSourceBytes {
				basis.kellyIssue = "kelly_sources_over_budget"
				return fmt.Errorf("complete Kelly receipt source over budget")
			}
			basis.kellySources[id] = source
			basis.kellySourceBytes += len(source)
		}
	}
	basis.kellyChecks = append(basis.kellyChecks, c)
	return nil
}

func (e *Engine) checkKellyGateObserved(a Action, basis *brokerEntryEvidence, now time.Time, stage string) error {
	r, source := e.observeKellyControlWithClock(time.Now)
	c := kellyEntryCheck{StartedAt: now, CompletedAt: time.Now(), Stage: stage, Kind: "gate", Action: financialAction(a), Gate: r, Outcome: r.Outcome}
	if err := appendKellyCheck(basis, c, source); err != nil {
		return err
	}
	if r.Outcome != "allowed" && r.Outcome != "disabled" {
		return fmt.Errorf("Kelly entry %s; fresh admission required", r.Outcome)
	}
	return nil
}

func kellyCapitalValues(a Action, equity, base, upper float64, control *kellyControlWire) (distance, capital, risk, notional, stopRisk float64) {
	distance = a.StopDist
	if a.IsBuy && !a.Short && !a.Cover {
		distance = repriceLongStopDistance(a.Price, upper, distance)
	}
	capital = equity * base * control.Factor
	risk = equity * control.PerTradeRisk * control.Factor
	notional = upper * float64(a.Shares)
	stopRisk = notional * distance
	return
}

func (e *Engine) checkKellyCapitalObserved(a Action, basis *brokerEntryEvidence, now time.Time, stage string) (err error) {
	r, source := e.observeKellyControlWithClock(time.Now)
	c := kellyEntryCheck{StartedAt: now, Stage: stage, Kind: "capital", Action: financialAction(a), Gate: r, Outcome: r.Outcome}
	defer func() {
		c.CompletedAt = time.Now()
		if captureErr := appendKellyCheck(basis, c, source); captureErr != nil {
			err = captureErr
		}
	}()
	if r.Outcome == "disabled" {
		return nil
	}
	if r.Outcome != "allowed" {
		return fmt.Errorf("Kelly entry %s; fresh admission required", r.Outcome)
	}
	c.Outcome = "basis_invalid"
	if basis == nil || basis.baseFraction <= 0 || a.StopDist <= 0 || math.IsNaN(a.StopDist) || math.IsInf(a.StopDist, 0) {
		return fmt.Errorf("verified capital and stop basis required for Kelly entry")
	}
	if err := basis.validate(a, r.At); err != nil {
		return err
	}
	c.Equity, c.BaseFraction, c.UpperPrice = basis.account.Equity, basis.baseFraction, basis.upperPrice
	c.StopDistance, c.CapitalCapacity, c.RiskCapacity, c.Notional, c.StopRisk = kellyCapitalValues(a, c.Equity, c.BaseFraction, c.UpperPrice, r.Control)
	c.Outcome = "cap_exceeded"
	if !nonnegativeEntryAmount(c.CapitalCapacity) || !nonnegativeEntryAmount(c.RiskCapacity) || !nonnegativeEntryAmount(c.Notional) || !nonnegativeEntryAmount(c.StopRisk) || c.Notional > c.CapitalCapacity || c.StopRisk > c.RiskCapacity {
		return fmt.Errorf("entry exceeds current Kelly capital or nominal stop-risk cap")
	}
	c.Outcome = "allowed"
	return nil
}
