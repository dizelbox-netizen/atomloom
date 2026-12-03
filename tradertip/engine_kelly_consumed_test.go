package main

import (
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func TestKellyConsumedManualFractionAndOriginalReadSurvivesNewOutcomes(t *testing.T) {
	at := time.Now()
	rows := []trades.Trade{}
	for i := 0; i < 10; i++ {
		pnl := -10.0
		if i < 6 {
			pnl = 10
		}
		rows = append(rows, kellyFinancialTrade(fmt.Sprint("mixed-", i), pnl, at.Add(-time.Minute)))
	}
	store := kellyRawStore(t, rows)
	e := recoveryEngine(t, "", &fakeBroker{}, store)
	e.cfg.KellyCap = true
	rc := e.rk.Config()
	rc.PerTradeRisk = .1
	e.rk = risk.New(rc)
	start := time.Now()
	shares, r := e.applyKellySizeObserved(11, true)
	// p=.6, mean-win/mean-loss=1, Kelly=.2, quarter-Kelly=.05;
	// .05/.1=.5 and floor(11*.5)=5 shares.
	if shares != 5 || math.Abs(r.Factor-.5) > 1e-12 || r.Admission.Accepted != 10 {
		t.Fatal("manual quarter-Kelly differs", shares, r.Factor, r.Admission)
	}
	for i := 0; i < 20; i++ {
		if err := store.Add(kellyFinancialTrade(fmt.Sprint("later-", i), 20, r.At.Add(time.Nanosecond))); err != nil {
			t.Fatal(err)
		}
	}
	if current := e.kellySizeFactor(); current != 1 {
		t.Fatal("new-outcome positive control absent", current)
	}
	raw, _ := json.Marshal(r)
	var restored kellySizingRead
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if err := verifyKellySizingRead(&restored, start, time.Now(), true, .1); err != nil {
		t.Fatal("later history replaced original consumption", err)
	}
}

func TestKellyConsumedFutureConflictsAndBadEconomicsCannotChangePast(t *testing.T) {
	at := time.Now()
	past := kellyTenLosses(at)
	factor, report, issue := evaluateKellyHistory(past, at, .01)
	for i, tr := range past {
		future := tr
		future.ExitTime = at.Add(time.Hour).Format(time.RFC3339Nano)
		future.CommissionSource = "unknown"
		future.PnL = 999
		future.RMultiple = 100
		past = append(past, future)
		if i == 9 {
			break
		}
	}
	got, r, why := evaluateKellyHistory(past, at, .01)
	if issue != "" || why != "" || got != factor || r.DatasetSHA256 != report.DatasetSHA256 || r.Accepted != 10 || r.Excluded["outcome_not_available"] != 10 {
		t.Fatal("future contents or conflicting identities changed past Kelly", got, why, r)
	}
	poison := kellyFinancialTrade("unknown", -10, at.Add(-time.Minute))
	poison.CommissionSource = "estimated"
	if got, _, why := evaluateKellyHistory(append(kellyTenLosses(at), poison), at, .01); got != 0 || why != "history_quarantined" {
		t.Fatal("uncertain past outcome did not quarantine required cap")
	}
}

func TestKellyConsumedUnavailableDisabledAndEmptyHistoryRemainDistinct(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	start := time.Now()
	_, disabled := e.applyKellySizeObserved(11, true)
	if disabled.Mode != "DISABLED" || disabled.Factor != 1 || verifyKellySizingRead(disabled, start, time.Now(), false, .01) != nil {
		t.Fatal("disabled cap changed")
	}
	e.cfg.KellyCap = true
	start = time.Now()
	count, missing := e.applyKellySizeObserved(11, true)
	if count != 0 || missing.Mode != "UNAVAILABLE" || verifyKellySizingRead(missing, start, time.Now(), true, .01) != nil {
		t.Fatal("required missing source became disabled")
	}
	e.SetTrades(kellyRawStore(t, []trades.Trade{}))
	start = time.Now()
	count, empty := e.applyKellySizeObserved(11, true)
	raw, _ := json.Marshal(empty)
	var restored kellySizingRead
	_ = json.Unmarshal(raw, &restored)
	if count != 11 || empty.Mode != "CAPTURED" || empty.Admission.Accepted != 0 || verifyKellySizingRead(&restored, start, time.Now(), true, .01) != nil {
		t.Fatal("valid empty history was mistaken for missing source")
	}
	// Legacy no-history arithmetic is only non-interference, not evidence of edge.
}

func TestKellyConsumedRejectsChangedAdmissionNumbersStateAndClocks(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, kellyRawStore(t, kellyTenLosses(time.Now())))
	e.cfg.KellyCap = true
	start := time.Now()
	_, original := e.applyKellySizeObserved(11, true)
	for name, edit := range map[string]func(*kellySizingRead){
		"factor":  func(r *kellySizingRead) { r.Factor = 1 },
		"after":   func(r *kellySizingRead) { r.After = 11 },
		"risk":    func(r *kellySizingRead) { r.PerTradeRisk = .1 },
		"enabled": func(r *kellySizingRead) { r.Enabled = false },
		"source":  func(r *kellySizingRead) { r.Input[0].RMultiple = 2 },
		"count":   func(r *kellySizingRead) { r.Admission.Accepted++ },
		"dataset": func(r *kellySizingRead) { r.Admission.DatasetSHA256 = decisionParametersCode() },
		"clock":   func(r *kellySizingRead) { r.At = r.StartedAt.Add(-time.Second) },
		"mode":    func(r *kellySizingRead) { r.Mode = "DISABLED" },
	} {
		t.Run(name, func(t *testing.T) {
			raw, _ := json.Marshal(original)
			var r kellySizingRead
			_ = json.Unmarshal(raw, &r)
			edit(&r)
			if verifyKellySizingRead(&r, start, time.Now(), true, .01) == nil {
				t.Fatal("changed original Kelly read accepted")
			}
		})
	}
	var extreme []trades.Trade
	for i := 0; i < 6; i++ {
		extreme = append(extreme, trades.Trade{RMultiple: math.SmallestNonzeroFloat64})
	}
	for i := 0; i < 4; i++ {
		extreme = append(extreme, trades.Trade{RMultiple: -1e300})
	}
	if f := kellySizingFactor(extreme, .01); f != 0 {
		t.Fatal("underflowed payoff ratio became an optimistic fallback", f)
	}
}

func TestKellyConsumedActualCycleKeepsLossReductionAndUnknownSourceRefusal(t *testing.T) {
	for _, mode := range []string{"kelly-losses", "kelly-unavailable"} {
		in := runtimeChainFixture(t, true, mode)
		r, err := verifyRuntimeChain(in)
		if err != nil || !r.Cycles[0].Actions[0].KellySizingVerified || r.FullProfileReady || r.ExecutionAuthorized || r.Cycles[0].Actions[0].FullSizingVerified {
			t.Fatal("native Kelly sizing unbound or overclaimed", mode, err)
		}
		if mode == "kelly-losses" && (r.OrderFills != 1 || r.Cycles[0].Actions[0].FilledShares != 1) {
			t.Fatal("quarter-size loss control failed")
		}
		if mode == "kelly-unavailable" && (r.OrderFills != 0 || r.Requests != 0 || r.Cycles[0].Actions[0].Outcome != "risk_size_zero") {
			t.Fatal("missing required source reached broker")
		}
		exportRuntimeChain(t, in, r, mode)
	}
}

func TestKellyConsumedCommonChainRejectsMissingAndAlteredModelLink(t *testing.T) {
	in := runtimeChainFixture(t, true, "kelly-losses")
	for _, kind := range []string{"missing", "before", "after", "factor", "source", "clock", "unversioned"} {
		t.Run(kind, func(t *testing.T) {
			changed := in
			changed.Events = runtimeRechain(t, in.Events, func(rows []decisionAuditRecord) []decisionAuditRecord {
				for i := range rows {
					r := rows[i].AdaptiveSizing
					if r == nil {
						continue
					}
					switch kind {
					case "missing":
						r.Kelly = nil
					case "before":
						r.Kelly.Before = 100
						r.Kelly.After = 20
					case "after":
						r.Kelly.After++
					case "factor":
						r.Kelly.Factor = 1
					case "source":
						r.Kelly.Input[0].RMultiple = 2
					case "clock":
						r.Kelly.CompletedAt = rows[i].At.Add(time.Hour)
					case "unversioned":
						r.Schema = "native-adaptive-sizing-v1"
					}
				}
				return rows
			})
			if _, err := verifyRuntimeChain(changed); err == nil {
				t.Fatal("resealed Kelly change accepted", kind)
			}
		})
	}
	legacy := in
	legacy.Events = runtimeRechain(t, in.Events, func(rows []decisionAuditRecord) []decisionAuditRecord {
		for i := range rows {
			if r := rows[i].AdaptiveSizing; r != nil {
				r.Schema = "native-adaptive-sizing-v1"
				r.Kelly = nil
			}
		}
		return rows
	})
	r, err := verifyRuntimeChain(legacy)
	if err != nil || r.Cycles[0].Actions[0].KellySizingVerified || r.FullProfileReady {
		t.Fatal("legacy record acquired new Kelly coverage", err)
	}
}

func TestKellyConsumedConcurrentStoreWritesKeepReadSelfContained(t *testing.T) {
	store := kellyRawStore(t, kellyTenLosses(time.Now()))
	e := recoveryEngine(t, "", &fakeBroker{}, store)
	e.cfg.KellyCap = true
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 12; i++ {
			if err := store.Add(kellyFinancialTrade(fmt.Sprint("concurrent-", i), -10, time.Now().Add(-time.Second))); err != nil {
				t.Error(err)
			}
		}
	}()
	for i := 0; i < 12; i++ {
		start := time.Now()
		_, r := e.applyKellySizeObserved(11, true)
		raw, _ := json.Marshal(r)
		var owned kellySizingRead
		_ = json.Unmarshal(raw, &owned)
		if err := verifyKellySizingRead(&owned, start, time.Now(), true, .01); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}

func TestKellyConsumedCapturedReadCannotBecomeMissingWithInventedRisk(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, kellyRawStore(t, kellyTenLosses(time.Now())))
	e.cfg.KellyCap = true
	start := time.Now()
	_, r := e.applyKellySizeObserved(11, true)
	r.Mode, r.Input, r.Admission, r.Issue, r.Factor, r.After = "UNAVAILABLE", nil, trades.LearningAdmission{}, "source_missing", 0, 0
	if err := verifyKellySizingRead(r, start, time.Now(), true, .01); err == nil {
		t.Fatal("captured risk value was reclassified as a source missing before risk read")
	}
}
