package main

import (
	"testing"
	"time"
	"tradertip/internal/trades"
)

func TestOutcomePolicyKellyRejectsLegacyFinancialLabels(t *testing.T) {
	at := time.Now()
	rows := kellyTenLosses(at)
	for i := range rows {
		rows[i].CashFlow, rows[i].PnLPctBasis = nil, ""
	}
	factor, report, issue := evaluateKellyHistory(rows, at, .01)
	if factor != 0 || report.Accepted != 0 || issue != "history_quarantined" {
		t.Fatal("legacy labels without lifecycle executions entered current sizing", factor, report, issue)
	}
}

func TestOutcomePolicyLegacyKellyReadIsReplayOnly(t *testing.T) {
	at := time.Now()
	rows := kellyTenLosses(at)
	for i := range rows {
		rows[i].CashFlow, rows[i].PnLPctBasis = nil, ""
	}
	factor, report, issue := evaluateKellyHistoryPolicy(rows, at, .01, true, trades.LegacyLearningPolicyVersion)
	if factor != .2 || issue != "" {
		t.Fatal("legacy positive control unavailable", issue)
	}
	r := &kellySizingRead{Schema: legacyRiskKellySizingSchema, StartedAt: at, At: at, CompletedAt: time.Now(), Enabled: true, Mode: "CAPTURED", PerTradeRisk: .01, Factor: factor, Before: 5, After: 1, Input: rows, Admission: report, SourceGeneration: 1}
	if err := verifyKellySizingRead(r, at, time.Now(), true, .01); err != nil {
		t.Fatal("historical v3 source lost reproducibility", err)
	}
	r.Schema = kellySizingSchema
	if err := verifyKellySizingRead(r, at, time.Now(), true, .01); err == nil {
		t.Fatal("legacy label was promoted to new current control")
	}
}

func TestOutcomePolicyAdaptiveExecutionReuseCannotResetProtection(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5})
	tr := admittedLearningTrade("loss", -10, time.Now().Add(-time.Minute))
	a.account(tr)
	tr.ID = "copied-source"
	a.account(tr)
	if !a.needsRebuild || a.scale() != 0 || a.losses != 1 {
		t.Fatal("duplicate execution removed risk protection")
	}
}

func TestOutcomePolicyUnattributedPartialProfitCannotFundRisk(t *testing.T) {
	e := proactiveBudgetFixture(t, "")
	at := time.Now().Add(-time.Minute)
	d := e.fixtureEntryDecision("SBER", true, 100, "fixture", nil, at)
	e.fillMu.Lock()
	e.applyFillRecordedSerial("SBER", true, 10, 100, 1, "fixture", "fixture", nil, at, false, "broker", nil, d)
	e.applyFillSerial("SBER", false, 5, 110, .55, "fixture", "", nil, at.Add(time.Second), false, "broker")
	e.fillMu.Unlock()
	if got := e.cfg.Proactive.Stats().DayPnL; got != (-1.55) {
		t.Fatal("unattributed partial gain replenished the risk budget", got)
	}
}
