package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/reconciliation"
	"tradertip/internal/trades"
)

func lifecycleCashExport(t *testing.T, path string, actions []Action, tr trades.Trade) {
	t.Helper()
	if root := os.Getenv("TRADERTIP_LIFECYCLE_CASH_EXPORT"); root != "" {
		folder := filepath.Join(root, t.Name())
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string]any{"trade.json": tr, "actions.json": actions} {
			raw, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		for name, source := range map[string]string{"fills.jsonl": path + ".fills.jsonl", "checkpoint.json": path} {
			raw, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestLifecycleCashNativeFeesReconcileAllFourExecutions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &initialRiskFeeBroker{initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}}
	e := fillStopEngine(t, path, b, false)
	s, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	actions := []Action{{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, {Ticker: "A", Shares: 4, Price: 101}, {Ticker: "A", IsBuy: true, Shares: 4, Price: 110, StopDist: 10.0 / 110}, {Ticker: "A", Shares: 10, Price: 100}}
	for _, a := range actions {
		if a.IsBuy {
			a = freshnessAction(t, a, time.Now())
		}
		if err := e.place(context.Background(), a, nil); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.All()
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	tr := rows[0]
	if tr.PnL != -44 || tr.Commission != 8 || math.Abs(tr.PnLPct-(-44.0/1440*100)) > 1e-12 || tr.CashFlow.NativeEvents != 4 || trades.VerifyLifecycleCash(tr, time.Now()) != nil {
		t.Fatal("entry/exit fees or partial execution economics differ", tr)
	}
	lifecycleCashExport(t, path, actions, tr)
}

func TestLifecycleCashMixedDecisionsReachAdaptiveSizingAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &initialRiskFeeBroker{initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}}
	s, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(admittedLearningTrade("first-confirmed-loss", -1, time.Now().Add(-time.Nanosecond))); err != nil {
		t.Fatal(err)
	}
	open := func() *Engine {
		t.Helper()
		e := fillStopEngine(t, path, b, false)
		e.SetTrades(s)
		e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
		return e
	}
	e := open()
	for _, a := range []Action{
		{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02},
		{Ticker: "A", Shares: 4, Price: 101},
		{Ticker: "A", IsBuy: true, Shares: 4, Price: 110, StopDist: 10.0 / 110},
	} {
		if a.IsBuy {
			a = freshnessAction(t, a, time.Now())
		}
		if err := e.place(context.Background(), a, nil); err != nil {
			t.Fatal(err)
		}
	}
	if st := e.adaptiveSource().status(); st.Admission.Accepted != 1 || st.Scale != 1 {
		t.Fatalf("partial exits changed the loss sequence: %+v", st)
	}
	r := open()
	r.RestoreState()
	if err := r.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	assertReduced := func(e *Engine) {
		t.Helper()
		if st := e.adaptiveSource().status(); st.NeedsRebuild || st.Admission.Accepted != 2 || st.Losses != 2 || st.LossStreak != 2 || st.Scale != .02 {
			t.Fatalf("confirmed mixed-decision loss did not reach adaptive sizing once: %+v", st)
		}
	}
	assertReduced(r)
	rows, err := s.All()
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	journal, err := os.ReadFile(path + ".fills.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range rows {
		if tr.ID == "first-confirmed-loss" {
			continue
		}
		if tr.PnL != -44 || tr.Commission != 8 || tr.CashFlow.NativeEvents != 4 || trades.LearningOutcomeExclusion(tr, time.Now()) != "" ||
			tr.EntryDecision != nil || tr.ContextSource != multipleConfirmedEntryDecisions || trades.ContextLearningExclusion(tr) == "" {
			t.Fatal("mixed closed position lost cash or was assigned to a single entry decision", tr)
		}
		audit, err := reconciliation.AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, journal, time.Now())
		if err != nil || audit.Eligible != 1 || audit.Evidence.FinancialAndDecisionEligible != 0 {
			t.Fatalf("could not reproduce the financial outcome independently of entry features: %+v %v", audit, err)
		}
	}
	again := open()
	again.RestoreState()
	assertReduced(again)
}

func TestLifecycleCashAgentOwnershipPreservesSealedEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &initialRiskFeeBroker{initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}}
	e := fillStopEngine(t, path, b, false)
	s, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02, Reason: "ИИ-агент: тестовый вход"}, time.Now())
	request := *a.EntryDecision
	request.Strategy = "api-request"
	a.EntryDecision, err = trades.SealEntryDecision(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.place(context.Background(), a, nil); err != nil || !e.IsAgentOwned("A") {
		t.Fatal("agent entry failed or lost ownership", err)
	}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.All()
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	closed := rows[0]
	if reason := trades.LearningOutcomeExclusion(closed, time.Now()); reason != "" {
		t.Fatalf("closed trade did not retain the original request strategy %q: %s", closed.Strategy, reason)
	}
	if status := e.adaptiveSource().status(); status.NeedsRebuild || status.Admission.Accepted != 1 || status.Losses != 1 {
		t.Fatalf("confirmed loss did not reach adaptive sizing once: %+v", status)
	}
}

func TestLifecycleCashRestartPreservesPartialExitsAndRemainingAverage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}
	e := fillStopEngine(t, path, b, false)
	s, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	for _, a := range []Action{{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, {Ticker: "A", Shares: 4, Price: 101}, {Ticker: "A", IsBuy: true, Shares: 4, Price: 110, StopDist: 10.0 / 110}} {
		if a.IsBuy {
			a = freshnessAction(t, a, time.Now())
		}
		if err := e.place(context.Background(), a, nil); err != nil {
			t.Fatal(err)
		}
	}
	// The stop and unrealized P/L still use the remaining 10 shares at 104.
	if lp := e.ledger["A"]; lp.qty != 10 || lp.avg != 104 || lp.realized != 4 {
		t.Fatal("remaining-position basis changed", lp)
	}
	r := fillStopEngine(t, path, b, false)
	r.SetTrades(s)
	r.RestoreState()
	if r.accountingIssues["A"] != "" || r.ledger["A"].cashFlow.EntryNotionalRub != 1440 {
		t.Fatal("cash evidence lost after restart", r.accountingIssues)
	}
	if err := r.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.All()
	if err != nil || len(rows) != 1 || math.Abs(rows[0].PnLPct+2.5) > 1e-12 || trades.VerifyLifecycleCash(rows[0], time.Now()) != nil {
		t.Fatal("restart altered closed cash return", rows, err)
	}
}

func TestLifecycleCashRestartDeduplicatesPartialBrokerExecution(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: 3, fill: 100}}
	e := fillStopEngine(t, path, b, false)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 102, StopDist: 4.0 / 102}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	zero := 0.0
	b.state = broker.OrderState{FilledShares: 7, Price: 100, Status: statusCanceled, Commission: &zero}
	r := fillStopEngine(t, path, b, false)
	r.RestoreState()
	p := r.pending[0]
	for i := 0; i < 2; i++ {
		if err := r.refreshFinalFill(p); err != nil {
			t.Fatal(err)
		}
	}
	c := r.ledger["A"].cashFlow
	if c.EntryShares != 7 || c.EntryNotionalRub != 700 || c.Events != 2 || c.NativeEvents != 2 || c.Position("A", false, 7, 7, 100, 0, 0, time.Now()) != nil {
		t.Fatal("replayed cumulative fill double-counted cash", c)
	}
}

func TestLifecycleCashCorruptCheckpointPreservesHoldingsAndBlocksEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := fillStopEngine(t, path, &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}, false)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	st["ledger"].(map[string]any)["A"].(map[string]any)["cashFlow"].(map[string]any)["EntryNotionalRub"] = 1.0
	raw, _ = json.Marshal(st)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r := fillStopEngine(t, path, &fakeBroker{}, false)
	r.RestoreState()
	if r.ledger["A"].qty != 10 || r.accountingIssues["A"] == "" {
		t.Fatal("corrupt cash erased holdings or permitted entries")
	}
	if err := r.checkAccountingOrder(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}); err == nil {
		t.Fatal("corrupt cash allowed added risk")
	}
	if err := r.checkAccountingOrder(Action{Ticker: "A", Shares: 5, Price: 100}); err != nil {
		t.Fatal("known reduction blocked", err)
	}
}

func TestLifecycleCashReversalAllocatesFeesAndResetsSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	s, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, &fakeBroker{}, s)
	at := time.Now()
	// Recorded legacy broker facts only; no short order is submitted or enabled.
	e.applyFill("A", true, 10, 100, 1, "entry", "", nil, at, false)
	e.applyFill("A", false, 15, 110, 1.5, "reversal", "", nil, at, false)
	e.applyFill("A", true, 5, 100, .5, "cover", "", nil, at, false)
	rows, err := s.All()
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, tr := range rows {
		want, fees := 98.0, 2.0
		if tr.IsShort {
			want, fees = 49, 1
		}
		if tr.PnL != want || tr.Commission != fees || trades.VerifyLifecycleCash(tr, at) != nil || tr.CashFlow.UnconfirmedFees != true {
			t.Fatal("reversal mixed cash or provenance", tr)
		}
	}
	if e.ledger["A"].cashFlow != nil {
		t.Fatal("closed lifecycle leaked into next position")
	}
}

func TestLifecycleCashLegacySavedPrefixDoesNotInventAverages(t *testing.T) {
	s, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, s)
	e.ledger["A"] = &ledgerPos{qty: 6, opened: 10, avg: 100, realized: 4, commission: 1.4}
	e.applyFill("A", false, 6, 101, .6, "legacy close", "", nil, time.Now(), true)
	rows, err := s.All()
	if err != nil || len(rows) != 1 || rows[0].PnL != 8 || rows[0].PnLPctBasis != trades.LegacyUnverifiedReturn || rows[0].CashFlow.Issue != "prior_lifecycle_cash_unavailable" || rows[0].AccountingIssue != "" {
		t.Fatal("legacy missing cash was erased, manufactured, or treated as corrupt", rows, err)
	}
	if trades.VerifyLifecycleCash(rows[0], time.Now()) == nil {
		t.Fatal("incomplete legacy prefix became verified")
	}
}
