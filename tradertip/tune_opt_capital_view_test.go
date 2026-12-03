package main

import (
	"encoding/json"
	"math"
	"testing"

	"tradertip/internal/backtest"
)

func TestOptimizerCapitalComparisonUsesSeparateCashControls(t *testing.T) {
	research := &backtest.BasketResearchInfo{BindingsConsistent: true}
	folds := []wfFold{
		{"2025-04-16", "2025-05-29", "2025-05-30", "2025-06-09"},
		{"2025-04-16", "2025-05-29", "2025-06-10", "2025-06-19"},
		{"2025-04-16", "2025-05-29", "2025-06-20", "2025-06-30"},
	}
	best := &optRes{Valid: true, N: 85, DD: .00163, CapitalPnL: -1503.36,
		ValidationScope: "independent_flat_fold_sum_not_portfolio_return", TestPnL: -50000,
		Research: research, ResearchArtifact: []byte("{}"),
		Validation: []optFoldResult{
			{Window: folds[0], Status: "TESTED", Research: research, ResearchArtifact: []byte("{}"),
				Metrics: &optFoldMetrics{Initial: 1_000_000, Capital: 998826.37, EquityPnL: -1173.63, Drawdown: .002}},
			{Window: folds[1], Status: "TESTED", Research: research, ResearchArtifact: []byte("{}"),
				Metrics: &optFoldMetrics{Initial: 100_000, Capital: 99800, EquityPnL: -200}},
			{Window: folds[2], Status: "REJECTED", Reason: optUnplannedCarryReason, Research: research, ResearchArtifact: []byte("{}"),
				Metrics: &optFoldMetrics{Initial: 1_000_000, Capital: 980000, EquityPnL: -20000}},
		}}
	state := optState{Best: best, Folds: folds,
		Configuration: &optCfg{InitialCapital: 1_000_000, OptDays: 30, ValDays: 7}}
	report := optimizerCapitalComparison(state)
	if report == nil || len(report.Periods) != 4 || report.WorstValidation == nil {
		t.Fatalf("incomplete comparison %+v", report)
	}
	development := report.Periods[0]
	if m := development.Metrics; development.Scope != "development" || m == nil || m.Sessions != 0 ||
		m.Initial != 1_000_000 || m.NoTrades != 1_000_000 || math.Abs(m.Net+1503.36) > 1e-6 ||
		m.AnnualizedPct != nil {
		t.Fatalf("wrong development values %+v, %+v", development, m)
	}
	if p := report.Periods[3]; p.Status != "REJECTED" || p.Reason != optUnplannedCarryReason || p.Metrics == nil || p.Metrics.Net != -20000 {
		t.Fatalf("rejected result lost its financial observation %+v", p)
	}
	worst := report.WorstValidation
	if worst.From != folds[2].ValStart || worst.Status != "REJECTED" || worst.Metrics.Net != -20000 {
		t.Fatalf("worst measured loss disappeared after rejection: %+v", worst)
	}
	best.Validation[2].Status = "CANCELLED"
	worst = optimizerCapitalComparison(state).WorstValidation
	if worst == nil {
		t.Fatal("missing completed window results")
	}
	if worst.From != folds[1].ValStart || worst.Metrics.NoTrades != 100_000 ||
		worst.Metrics.Net != -200 || worst.Metrics.Sessions != 0 {
		t.Fatalf("worst result should use the separate window return: %+v", worst)
	}
}

func TestOptimizerCapitalUsesMeasuredSessionsAndWorstPeriods(t *testing.T) {
	const from, through = "2026-01-29", "2026-02-03"
	r := &backtest.BasketResult{
		Full: backtest.Report{Capital: 995},
		SessionEquity: []backtest.BasketSessionEquity{
			{Date: "2026-01-28", Open: 1000, Close: 1000},
			{Date: from, Open: 1000, Close: 1030}, {Date: "2026-01-30", Open: 1030, Close: 1010},
			{Date: "2026-02-02", Open: 1010, Close: 990}, {Date: through, Open: 990, Close: 995},
		},
	}
	horizon := optObservedCapitalHorizon(r, from, through, 1000)
	if horizon == nil || horizon.Sessions != 4 || horizon.WorstSession != (optCapitalChange{Period: "2026-01-30", Net: -20}) ||
		horizon.WorstMonth != (optCapitalChange{Period: "2026-02", Net: -15}) {
		t.Fatalf("unexpected session or month result: %+v", horizon)
	}
	research := &backtest.BasketResearchInfo{BindingsConsistent: true}
	fold := wfFold{"2026-01-01", "2026-01-28", from, through}
	st := optState{Configuration: &optCfg{InitialCapital: 1000, OptDays: 15, ValDays: 7}, Folds: []wfFold{fold},
		Best: &optRes{Valid: true, Validation: []optFoldResult{{Window: fold, Status: "TESTED", Research: research,
			ResearchArtifact: []byte("{}"), Metrics: &optFoldMetrics{Initial: 1000, Capital: 995, EquityPnL: -5, CapitalHorizon: horizon}}}}}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var restored optState
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	m := optimizerCapitalComparison(restored).Periods[1].Metrics
	want := 100 * (math.Pow(.995, 63) - 1)
	if m == nil || m.Sessions != 4 || m.AnnualizedPct == nil || math.Abs(*m.AnnualizedPct-want) > 1e-10 ||
		m.WorstSession == nil || *m.WorstSession != horizon.WorstSession || m.WorstMonth == nil || *m.WorstMonth != horizon.WorstMonth {
		t.Fatalf("restored report didn't use measured sessions: %+v", m)
	}
	r.SessionEquity[3].Open++
	if optObservedCapitalHorizon(r, from, through, 1000) != nil {
		t.Fatal("discontinuous account series produced an annualized return")
	}
}

func TestOptimizerCapitalComparisonOmitsUnprovenValues(t *testing.T) {
	w := wfFold{"2025-04-16", "2025-05-29", "2025-05-30", "2025-06-09"}
	research := &backtest.BasketResearchInfo{BindingsConsistent: true}
	st := optState{Configuration: &optCfg{InitialCapital: 1_000_000, OptDays: 30, ValDays: 7},
		Folds: []wfFold{w}, Best: &optRes{Valid: true, Validation: []optFoldResult{
			{Window: w, Status: "TESTED", Metrics: &optFoldMetrics{Initial: 1_000_000, Capital: 0}},
		}}}
	if report := optimizerCapitalComparison(st); report.Periods[0].Metrics != nil ||
		report.Periods[1].Metrics != nil || report.WorstValidation != nil {
		t.Fatalf("missing evidence turned into a number %+v", report)
	}
	st.Best.Research, st.Best.ResearchArtifact = research, []byte("{}")
	st.Best.Validation[0].Research, st.Best.Validation[0].ResearchArtifact = research, []byte("{}")
	st.Best.Validation[0].Metrics.Capital = 1_000_000
	report := optimizerCapitalComparison(st)
	for _, row := range report.Periods {
		if m := row.Metrics; m == nil || m.AnnualizedPct != nil || m.Sessions != 0 || m.Net != 0 {
			t.Fatalf("legacy report invented a horizon or lost observed zero: %+v, %+v", row, m)
		}
	}
	st.Best.Validation[0].Metrics.EquityPnL = 10
	if report := optimizerCapitalComparison(st); report.Periods[1].Status != "UNAVAILABLE" ||
		report.Periods[1].Metrics != nil || report.WorstValidation != nil {
		t.Fatalf("contradictory balances entered the comparison: %+v", report)
	}
}

func TestOptimizerEntryDecisionsSurviveReportRoundTrip(t *testing.T) {
	research := &backtest.BasketResearchInfo{BindingsConsistent: true}
	const entryScope = "next_observed_open_entries_only_diagnostic"
	r := &backtest.BasketResult{
		Full: backtest.Report{Capital: 1000, Research: research, ResearchArtifact: []byte("{}")},
		Admission: &backtest.BasketAdmissionAudit{Schema: "basket-entry-admission-v1", Evaluated: 6, Scheduled: 2,
			Rejected: map[string]int{"sideways": 4}},
		EntryExecution: backtest.BasketEntryAudit{Scope: entryScope, Candidates: 2, Filled: 1,
			Rejected: map[string]int{"order_turnover_share": 1}},
		Trades: []backtest.Trade{{}},
	}
	best := fitToOptRes(r, 1000, nil, "", defaultFitCfg())
	f := wfFold{"2026-01-12", "2026-01-12", "2026-01-13", "2026-01-13"}
	best.Validation = []optFoldResult{{Window: f, Status: "REJECTED", Research: research, ResearchArtifact: []byte("{}"),
		Metrics: &optFoldMetrics{Initial: 1000, Capital: 1000, Trades: 1, EntryDecisions: best.EntryDecisions}}}
	st := optState{Best: &best, Folds: []wfFold{f}, Configuration: &optCfg{InitialCapital: 1000}}
	raw, err := json.Marshal(st)
	var restored optState
	if err != nil || json.Unmarshal(raw, &restored) != nil {
		t.Fatal("could not reload optimizer report", err)
	}
	for _, p := range optimizerCapitalComparison(restored).Periods {
		d := p.Metrics.EntryDecisions
		if d == nil || d.Evaluated != 6 || d.Scheduled != 2 || d.Opened != 1 || p.Metrics.Trades != 1 ||
			d.AdmissionRefused["sideways"] != 4 || d.ExecutionRefused["order_turnover_share"] != 1 {
			t.Fatalf("entry decisions did not reconcile for %s: %+v", p.Scope, d)
		}
	}
	restored.Best.EntryDecisions = nil
	restored.Best.Validation[0].Status = "CANCELLED"
	for _, p := range optimizerCapitalComparison(restored).Periods {
		if p.Metrics.EntryDecisions != nil {
			t.Fatalf("unavailable entry decisions became counts for %s", p.Scope)
		}
	}
	r.EntryExecution.Rejected["order_turnover_share"]++
	if optObservedEntryDecisions(r) != nil {
		t.Fatal("inconsistent counts were accepted")
	}
	r.EntryExecution.Rejected["order_turnover_share"]--
	r.EntryExecution.Scope = "closed_window_capacity_entries_diagnostic"
	if optObservedEntryDecisions(r) == nil {
		t.Fatal("single-window liquidity outcomes are missing")
	}
	r.Clock = &backtest.BasketClockAudit{}
	if optObservedEntryDecisions(r) != nil {
		t.Fatal("attempt counters were interpreted as unique candidates")
	}
}

func TestOptimizerCapitalBreakdownReconcilesAndSurvivesReportRoundTrip(t *testing.T) {
	research := &backtest.BasketResearchInfo{BindingsConsistent: true}
	r := &backtest.BasketResult{
		Full:   backtest.Report{Capital: 1015, Research: research, ResearchArtifact: []byte("{}")},
		Trades: []backtest.Trade{{Financials: &backtest.TradeFinancials{EntryNotional: 100}}},
		Accounting: backtest.BasketAccounting{Scope: "float64_mark_reconciliation_only", Completed: 1,
			Turnover: 216, ClosedGrossPnL: 16, ClosedNetPnL: 15, PaidCommission: 1, ClosedCommission: 1},
		PriceExecution: backtest.BasketPriceAudit{RecordedTurnover: 216, PriceAdjustment: 4},
	}
	m := optExecutionTotals(r, 15)
	want := optCapitalExecution{EntryNotional: 100, Turnover: 216, PriceMove: 20, Adjustment: 4, Commission: 1}
	if m == nil || *m != want {
		t.Fatalf("wrong economic breakdown: %+v", m)
	}
	fold := wfFold{"2025-04-16", "2025-05-29", "2025-05-30", "2025-06-09"}
	st := optState{Configuration: &optCfg{InitialCapital: 1000}, Folds: []wfFold{fold}, Best: &optRes{
		Valid: true, CapitalPnL: 15, Research: research, ResearchArtifact: []byte("{}"), Execution: m,
		Validation: []optFoldResult{{Window: fold, Status: "TESTED", Research: research, ResearchArtifact: []byte("{}"),
			Metrics: &optFoldMetrics{Initial: 1000, Capital: 1015, EquityPnL: 15, Execution: m}}},
	}}
	raw, err := json.Marshal(st)
	var restored optState
	if err != nil || json.Unmarshal(raw, &restored) != nil {
		t.Fatal("could not reload optimizer report", err)
	}
	view := optimizerCapitalComparison(restored)
	for _, row := range view.Periods {
		if e := row.Metrics.Execution; e == nil || *e != want {
			t.Fatalf("saved report lost priced fills: %+v", row)
		}
	}
	restored.Best.Validation[0].Metrics.Execution.Commission = 2
	if v := optimizerCapitalComparison(restored).Periods[1].Metrics; v.Execution != nil || v.Net != 15 {
		t.Fatalf("unreconciled costs entered the report: %+v", v)
	}
	r.PriceExecution.RecordedTurnover = 116
	if got := optExecutionTotals(r, 15); got != nil {
		t.Fatalf("partial fill ledger entered the report: %+v", got)
	}
	r.PriceExecution.RecordedTurnover = 216
	r.Positions = []backtest.BasketPosition{{Ticker: "SBER", Shares: 1}}
	if got := optExecutionTotals(r, 15); got != nil {
		t.Fatalf("open inventory entered the closed execution totals: %+v", got)
	}
}
