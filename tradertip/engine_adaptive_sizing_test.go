package main

import (
	"bytes"
	"encoding/json"
	"math"
	"sync"
	"testing"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/risk"
)

func sizingRule(t *testing.T, r *adaptiveSizingRead) string {
	t.Helper()
	if r.Mode == "DISABLED" {
		return ""
	}
	s, err := adaptation.Parse([]byte(r.State))
	if err != nil {
		t.Fatal(err)
	}
	rule, err := s.RuleDefinition()
	if err != nil {
		t.Fatal(err)
	}
	return rule.ID()
}

func TestAdaptiveSizingNativeReadMatchesManualMultiplicationAndLaterReset(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	a := adaptiveLosses(1)
	e.SetAdaptive(a)
	before := time.Now()
	got, sizing := e.adaptiveSizeObserved(11, true)
	r := sizing.read
	if got != 5 || r.Before != 11 || r.After != 5 || r.Scale != .5 || r.Mode != "CAPTURED" {
		t.Fatal("manual 11 × 0.5 truncation differs", got, r)
	}
	rule := sizingRule(t, r)
	a.onDayStart(time.Now().AddDate(0, 0, 1))
	if a.scale() != 1 || verifyAdaptiveSizingRead(r, before, time.Now(), true, true, rule) != nil {
		t.Fatal("later controller reset replaced original sizing")
	}
}

func TestAdaptiveSizingActualLongAndLegacyShortKeepExistingSize(t *testing.T) {
	// The existing short path is checked for compatibility, not activated.
	for _, buy := range []bool{true, false} {
		e := recoveryEngine(t, "", validSnapshotBroker(), nil)
		rc := e.rk.Config()
		rc.MaxPosShare, rc.MaxShortShare, rc.ShortLeverage, rc.PerTradeRisk, rc.StopPct = .1, .1, 1, .01, .05
		e.rk = risk.New(rc)
		e.SetAdaptive(adaptiveLosses(1))
		q := Quote{Ticker: "SBER", Price: 100, StopLoss: 95, ShortStop: 105, BuyLimit: 100, SellLimit: 100}
		a := Action{Ticker: "SBER", IsBuy: buy, Short: !buy, Price: 100}
		var actual, ordinary Action
		var sizing adaptiveSizingResult
		if buy {
			actual, sizing, _ = applyRiskToBuyObserved(e, a, []Quote{q}, 10000, 10000, true)
			ordinary = applyRiskToBuy(e, a, []Quote{q}, 10000, 10000)
		} else {
			actual, sizing, _ = applyRiskToShortObserved(e, a, []Quote{q}, 10000, 10000, true)
			ordinary = applyRiskToShort(e, a, []Quote{q}, 10000, 10000)
		}
		r := sizing.read
		if actual.Shares != ordinary.Shares || actual.Price != ordinary.Price || r == nil || r.Before != 10 || r.After != 5 || actual.Shares != 5 {
			t.Fatal("capture changed existing allocation", buy, actual.Shares, ordinary.Shares, r)
		}
	}
}

func TestAdaptiveSizingDisabledQuarantineMissingAndInvalidRemainDistinct(t *testing.T) {
	for _, mode := range []string{"absent", "disabled-quarantine", "required-missing", "invalid"} {
		e := recoveryEngine(t, "", validSnapshotBroker(), nil)
		switch mode {
		case "disabled-quarantine":
			a := NewAdaptive(adaptiveConfig{Scale: .5})
			a.needsRebuild = true
			e.SetAdaptive(a)
		case "required-missing":
			e.adaptiveRequired = true
		case "invalid":
			e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 1, Scale: math.NaN()}))
		}
		before := time.Now()
		got, sizing := e.adaptiveSizeObserved(11, true)
		r := sizing.read
		ordinary, _ := e.adaptiveSizeObserved(11, false)
		if ordinary != got {
			t.Fatal("capture changed native invalid/disabled result", mode)
		}
		if mode == "required-missing" {
			if r.Mode != "UNAVAILABLE" || r.Issue == "" || verifyAdaptiveSizingRead(r, before, time.Now(), false, true, "") == nil {
				t.Fatal("missing required source became disabled")
			}
			continue
		}
		if mode != "invalid" && got != 11 || mode == "invalid" && got != 0 {
			t.Fatal("native scale changed", mode, got)
		}
		if err := verifyAdaptiveSizingRead(r, before, time.Now(), mode != "absent", mode == "invalid", sizingRule(t, r)); err != nil {
			t.Fatal(mode, err)
		}
	}
}

func TestAdaptiveSizingRejectsRepinnedStateArithmeticAndClocks(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	e.SetAdaptive(adaptiveLosses(1))
	before := time.Now()
	_, sizing := e.adaptiveSizeObserved(11, true)
	original := sizing.read
	rule := sizingRule(t, original)
	for name, edit := range map[string]func(*adaptiveSizingRead){
		"scale":      func(r *adaptiveSizingRead) { r.Scale = 1 },
		"after":      func(r *adaptiveSizingRead) { r.After = 11 },
		"before":     func(r *adaptiveSizingRead) { r.Before = 20 },
		"state":      func(r *adaptiveSizingRead) { r.State = "{}" },
		"mode":       func(r *adaptiveSizingRead) { r.Mode = "DISABLED" },
		"required":   func(r *adaptiveSizingRead) { r.Required = false },
		"clock":      func(r *adaptiveSizingRead) { r.CapturedAt = before.Add(-time.Second) },
		"completion": func(r *adaptiveSizingRead) { r.CompletedAt = time.Now().Add(time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			r := *original
			edit(&r)
			if verifyAdaptiveSizingRead(&r, before, time.Now(), true, true, rule) == nil {
				t.Fatal("changed sizing evidence accepted")
			}
		})
	}
}

func TestAdaptiveSizingActualCycleRetainsDifferentSizingAndLateCapitalReads(t *testing.T) {
	for _, mode := range []string{"adaptive-capital", "adaptive-late-capital"} {
		in := runtimeChainFixture(t, true, mode)
		result, err := verifyRuntimeChain(in)
		if err != nil || !result.Cycles[0].Actions[0].AdaptiveSizingVerified || result.Cycles[0].Actions[0].FullSizingVerified || result.FullProfileReady || result.ExecutionAuthorized {
			t.Fatal("actual Cycle sizing linkage missing or overstated", mode, err)
		}
		rows, _ := readDecisionAudit(bytes.NewReader(in.Events), runtimeChainMaxBytes)
		var read *adaptiveSizingRead
		for _, row := range rows {
			if row.Stage == "adaptive_sizing" {
				read = row.AdaptiveSizing
				break
			}
		}
		if read == nil {
			t.Fatal("native sizing event absent")
		}
		if mode == "adaptive-late-capital" && (read.Scale != 1 || result.OrderFills != 0) {
			t.Fatal("late capital state replaced earlier sizing read")
		}
		exportRuntimeChain(t, in, result, "sizing-"+mode)
	}
}

func TestAdaptiveSizingCommonChainRejectsMissingRepeatedAndChangedEvents(t *testing.T) {
	in := runtimeChainFixture(t, true, "adaptive-capital")
	for _, mode := range []string{"missing", "repeat", "scale", "after", "before", "origin", "index", "trial", "clock", "rule"} {
		t.Run(mode, func(t *testing.T) {
			changed := in
			changed.Events = runtimeRechain(t, in.Events, func(rows []decisionAuditRecord) []decisionAuditRecord {
				out := []decisionAuditRecord{}
				for _, row := range rows {
					if row.Stage == "adaptive_sizing" {
						switch mode {
						case "missing":
							continue
						case "repeat":
							out = append(out, row)
						case "scale":
							row.AdaptiveSizing.Scale = 1
						case "after":
							row.AdaptiveSizing.After++
						case "before":
							row.AdaptiveSizing.Before += 100
						case "origin":
							row.Actions[0].Ticker = "OTHER"
						case "index":
							row.ActionIndex++
						case "trial":
							row.Actions[0].Trial = !row.Actions[0].Trial
						case "clock":
							row.AdaptiveSizing.CompletedAt = row.At.Add(time.Hour)
						case "rule":
							var state map[string]json.RawMessage
							_ = json.Unmarshal([]byte(row.AdaptiveSizing.State), &state)
							var cfg adaptation.Config
							_ = json.Unmarshal(state["config"], &cfg)
							cfg.MinTrades++
							state["config"], _ = json.Marshal(cfg)
							raw, _ := json.Marshal(state)
							row.AdaptiveSizing.State = string(raw)
						}
					}
					out = append(out, row)
				}
				return out
			})
			if _, err := verifyRuntimeChain(changed); err == nil {
				t.Fatal("rehashed changed sizing accepted", mode)
			}
		})
	}
}

func TestAdaptiveSizingLegacyAuditNeverAcquiresNewCoverage(t *testing.T) {
	in := runtimeChainFixture(t, true, "adaptive-capital")
	in.Events = runtimeRechain(t, in.Events, func(rows []decisionAuditRecord) []decisionAuditRecord {
		out := []decisionAuditRecord{}
		for _, row := range rows {
			if row.Stage == "adaptive_sizing" {
				continue
			}
			row.AdaptiveSizingVersion = 0
			out = append(out, row)
		}
		return out
	})
	result, err := verifyRuntimeChain(in)
	if err != nil || result.Cycles[0].Actions[0].AdaptiveSizingVerified || result.Cycles[0].Actions[0].FullSizingVerified || result.FullProfileReady {
		t.Fatal("legacy audit gained sizing coverage", err)
	}
}

func TestAdaptiveSizingConcurrentOutcomesCannotChangeRetainedReads(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	e.SetAdaptive(adaptiveLosses(1))
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 16; i++ {
			e.accountAdaptiveOutcome(admittedLearningTrade(time.Now().Format(time.RFC3339Nano), -1, time.Now().Add(-time.Second)))
		}
	}()
	for i := 0; i < 16; i++ {
		before := time.Now()
		_, sizing := e.adaptiveSizeObserved(11, true)
		r := sizing.read
		if err := verifyAdaptiveSizingRead(r, before, time.Now(), true, true, sizingRule(t, r)); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}
