package main

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"time"

	"tradertip/internal/researchstore"
	"tradertip/internal/trades"
)

const legacyKellySizingSchema = "native-kelly-sizing-v1"
const legacyVersionedKellySizingSchema = "native-kelly-sizing-v2-store-generation"
const legacyRiskKellySizingSchema = "native-kelly-sizing-v3-initial-risk"
const kellySizingSchema = "native-kelly-sizing-v4-lifecycle-cash"
const adaptiveKellySizingSchema = "native-adaptive-sizing-v2-kelly"
const maxKellySnapshotRecords = 10000 // evidence budget, not a research window

type kellySizingRead struct {
	SourceGeneration, OutcomeEpoch uint64 `json:",omitempty"`
	ControlID                      string `json:",omitempty"`
	Schema                         string
	StartedAt, At, CompletedAt     time.Time
	Enabled                        bool
	Mode, Issue, CaptureIssue      string `json:",omitempty"`
	PerTradeRisk, Factor           float64
	Before, After                  int
	Input                          []trades.Trade
	Admission                      trades.LearningAdmission
}

// Only financially admitted, causally available and identity-deduplicated
// outcomes reach Kelly. R must have the sign of net P&L. A positive initial
// risk denominator is not reconstructed for legacy records: its provenance
// remains a separate release gap, even when an R value passes these checks.
func prepareKellyHistory(rows []trades.Trade, at time.Time) ([]trades.Trade, trades.LearningAdmission) {
	return prepareKellyHistoryVersion(rows, at, true)
}

func prepareKellyHistoryVersion(rows []trades.Trade, at time.Time, requireInitialRisk bool) ([]trades.Trade, trades.LearningAdmission) {
	return prepareKellyHistoryPolicy(rows, at, requireInitialRisk, trades.LearningPolicyVersion)
}

func prepareKellyHistoryPolicy(rows []trades.Trade, at time.Time, requireInitialRisk bool, policy int) ([]trades.Trade, trades.LearningAdmission) {
	// Remove the future before inspecting economics or identity conflicts: a
	// future duplicate with different content cannot quarantine a past trade.
	causal := make([]trades.Trade, 0, len(rows))
	future := 0
	for _, row := range rows {
		exit, err := time.Parse(time.RFC3339Nano, row.ExitTime)
		if err == nil && !at.IsZero() && exit.After(at) {
			future++
			continue
		}
		causal = append(causal, row)
	}
	accepted, report := trades.PrepareLearningOutcomesVersion(causal, at, policy)
	report.InputRecords = len(rows)
	if future > 0 {
		report.Excluded["outcome_not_available"] += future
	}
	selected := make([]trades.Trade, 0, len(accepted))
	for _, row := range accepted {
		reason := ""
		// A recorded positive denominator disambiguates a genuine net zero
		// from legacy R=0 meaning "unknown". The existing Kelly math ignores
		// zero returns in its informative win/loss count.
		if requireInitialRisk && row.RMultiple == 0 && row.PnL == 0 && trades.VerifyInitialRisk(row, at) == nil {
			selected = append(selected, row)
			continue
		}
		if row.RMultiple == 0 {
			reason = "r_unavailable"
		} else if row.PnL == 0 || math.Signbit(row.RMultiple) != math.Signbit(row.PnL) {
			reason = "r_net_pnl_sign_mismatch"
		} else if requireInitialRisk && trades.VerifyInitialRisk(row, at) != nil {
			reason = "original_initial_risk_unavailable_or_invalid"
		}
		if reason != "" {
			report.Excluded[reason]++
			continue
		}
		selected = append(selected, row)
	}
	raw, _ := json.Marshal(selected)
	report.Accepted, report.DatasetSHA256 = len(selected), researchstore.Hash(raw)
	return selected, report
}

func evaluateKellyHistory(rows []trades.Trade, at time.Time, risk float64) (float64, trades.LearningAdmission, string) {
	return evaluateKellyHistoryVersion(rows, at, risk, true)
}

func evaluateKellyHistoryVersion(rows []trades.Trade, at time.Time, risk float64, requireInitialRisk bool) (float64, trades.LearningAdmission, string) {
	return evaluateKellyHistoryPolicy(rows, at, risk, requireInitialRisk, trades.LearningPolicyVersion)
}

func evaluateKellyHistoryPolicy(rows []trades.Trade, at time.Time, risk float64, requireInitialRisk bool, policy int) (float64, trades.LearningAdmission, string) {
	accepted, report := prepareKellyHistoryPolicy(rows, at, requireInitialRisk, policy)
	for reason, count := range report.Excluded {
		if count > 0 && reason != "duplicate" && reason != "outcome_not_available" {
			return 0, report, "history_quarantined"
		}
	}
	factor := kellySizingFactor(accepted, risk)
	if factor == 0 {
		return 0, report, "math_invalid"
	}
	return factor, report, ""
}

func (e *Engine) kellySizeFactorObserved(capture bool) (factor float64, read *kellySizingRead) {
	r := &kellySizingRead{Schema: kellySizingSchema, StartedAt: time.Now(), Mode: "UNAVAILABLE"}
	var store *trades.Store
	defer func() {
		r.Factor, r.CompletedAt = factor, time.Now()
		if e != nil && store != nil && r.Enabled {
			e.publishKellyControl(store, r)
		}
	}()
	read = r
	if e == nil {
		r.At, r.Issue = time.Now(), "engine_missing"
		return 0, r
	}
	e.mu.Lock()
	r.Enabled = e.cfg.KellyCap
	store = e.trades
	riskEngine := e.rk
	r.OutcomeEpoch = e.kellyOutcomeEpoch
	if r.Enabled {
		e.kellyControl = nil
	}
	e.mu.Unlock()
	if !r.Enabled {
		r.At, r.Mode = time.Now(), "DISABLED"
		return 1, r
	}
	if store == nil || riskEngine == nil {
		r.At, r.Issue = time.Now(), "source_missing"
		return 0, r
	}
	r.PerTradeRisk = riskEngine.Config().PerTradeRisk
	if !validFractionFlag(r.PerTradeRisk, false) {
		r.At, r.Issue = time.Now(), "risk_invalid"
		return 0, r
	}
	rows, generation, err := store.Snapshot()
	r.SourceGeneration = generation
	r.At = time.Now()
	if err != nil {
		r.Issue = "history_read_failed" // never expose paths or raw source errors
		return 0, r
	}
	r.Mode = "CAPTURED"
	factor, r.Admission, r.Issue = evaluateKellyHistory(rows, r.At, r.PerTradeRisk)
	// The private final control also needs a bounded, complete source when the
	// caller does not write an audit. It is never accepted from JSON or restored.
	if r.Enabled {
		if len(rows) > maxKellySnapshotRecords {
			r.CaptureIssue = "source_over_budget"
		} else {
			r.Input = make([]trades.Trade, len(rows))
			for i, row := range rows {
				r.Input[i] = trades.CopyTrade(row)
			}
			raw, err := json.Marshal(r.Input)
			if err != nil || len(raw) > decisionAuditMaxRecord/2 {
				r.Input, r.CaptureIssue = nil, "source_encoding_or_budget"
			}
		}
	}
	return factor, r
}

func (e *Engine) applyKellySizeObserved(shares int, capture bool) (int, *kellySizingRead) {
	factor, read := e.kellySizeFactorObserved(capture)
	read.Before = shares
	if factor < 1 {
		shares = int(float64(shares) * factor)
	}
	read.After = shares
	read.CompletedAt = time.Now()
	return shares, read
}

func verifyKellySizingRead(r *kellySizingRead, start, end time.Time, enabled bool, risk float64) error {
	if r == nil || r.Schema != kellySizingSchema && r.Schema != legacyRiskKellySizingSchema && r.Schema != legacyVersionedKellySizingSchema && r.Schema != legacyKellySizingSchema || r.Enabled != enabled || r.CaptureIssue != "" || r.Before < 0 || r.After < 0 ||
		r.StartedAt.Before(start) || r.StartedAt.IsZero() || r.At.Before(r.StartedAt) || r.CompletedAt.Before(r.At) || r.CompletedAt.After(end) {
		return fmt.Errorf("original Kelly sizing source or clocks unavailable")
	}
	if r.Schema == legacyKellySizingSchema && (r.SourceGeneration != 0 || r.OutcomeEpoch != 0 || r.ControlID != "") {
		return fmt.Errorf("legacy Kelly schema supplied unversioned control data")
	}
	if r.Schema != legacyKellySizingSchema && r.Mode == "CAPTURED" && r.SourceGeneration == 0 {
		return fmt.Errorf("original Kelly source generation missing")
	}
	factor, issue := 0.0, ""
	switch r.Mode {
	case "DISABLED":
		if enabled || r.PerTradeRisk != 0 || len(r.Input) != 0 || !reflect.DeepEqual(r.Admission, trades.LearningAdmission{}) {
			return fmt.Errorf("required Kelly sizing declared disabled")
		}
		factor = 1
	case "UNAVAILABLE":
		if !enabled || len(r.Input) != 0 || !reflect.DeepEqual(r.Admission, trades.LearningAdmission{}) || r.Issue != "source_missing" && r.Issue != "risk_invalid" && r.Issue != "history_read_failed" {
			return fmt.Errorf("Kelly unavailable-source declaration invalid")
		}
		if r.Issue == "history_read_failed" && r.PerTradeRisk != risk || r.Issue == "risk_invalid" && validFractionFlag(r.PerTradeRisk, false) {
			return fmt.Errorf("Kelly failure changed configured risk")
		}
		if r.Issue == "source_missing" && r.PerTradeRisk != 0 {
			return fmt.Errorf("missing Kelly source invented a risk configuration read")
		}
		issue = r.Issue
	case "CAPTURED":
		if !enabled || r.Input == nil || len(r.Input) > maxKellySnapshotRecords || r.PerTradeRisk != risk || !validFractionFlag(r.PerTradeRisk, false) {
			return fmt.Errorf("Kelly source or configured risk differs")
		}
		if r.Schema != kellySizingSchema && r.Schema != legacyRiskKellySizingSchema {
			for _, row := range r.Input {
				if row.InitialRisk != nil {
					return fmt.Errorf("legacy Kelly read supplied unversioned initial-risk data")
				}
			}
		}
		var admission trades.LearningAdmission
		policy := trades.LegacyLearningPolicyVersion
		if r.Schema == kellySizingSchema {
			policy = trades.LearningPolicyVersion
		}
		factor, admission, issue = evaluateKellyHistoryPolicy(r.Input, r.At, r.PerTradeRisk, r.Schema == kellySizingSchema || r.Schema == legacyRiskKellySizingSchema, policy)
		if !reflect.DeepEqual(admission, r.Admission) {
			return fmt.Errorf("Kelly admission differs from original source")
		}
	default:
		return fmt.Errorf("unknown Kelly sizing mode")
	}
	after := r.Before
	if factor < 1 {
		after = int(float64(after) * factor)
	}
	if r.Issue != issue || r.Factor != factor || r.After != after {
		return fmt.Errorf("Kelly sizing differs from original financial outcomes")
	}
	if r.ControlID != "" && (r.Mode != "CAPTURED" || r.Issue != "" || r.SourceGeneration == 0 || r.ControlID != kellyControlForRead(r).ID) {
		return fmt.Errorf("original Kelly control identity differs")
	}
	return nil
}
