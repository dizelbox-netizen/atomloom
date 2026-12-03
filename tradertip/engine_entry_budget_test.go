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
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func TestEntryBudgetManualCashCostsLotsAndMinimum(t *testing.T) {
	cost := execution.CostModel{CommissionPct: .001, SpreadPct: .002, SlippagePct: .003}
	a := Action{Ticker: "A", IsBuy: true, Price: 100, Shares: 20}
	// 100 × 1.005 × 1.001 = 100.6005 RUB/share; 1000 buys 9 shares,
	// and lot=2 leaves eight. The reservation is 804.804 RUB.
	got, reserve := calculateEntryCashBudget(a, cost, 800, 1000, 1, 2)
	if got.Shares != 8 || math.Abs(reserve-804.804) > 1e-9 || reserve > 1000 {
		t.Fatal("manual cash arithmetic differs", got.Shares, reserve)
	}
	if got, reserved := calculateEntryCashBudget(a, cost, 801, 1000, 1, 2); got.Shares != 0 || reserved != 0 {
		t.Fatal("cost-adjusted lot rounding bypassed minimum", got.Shares, reserved)
	}
}

func TestEntryBudgetManualRiskExistingHoldingAndOrderLimit(t *testing.T) {
	a := Action{Ticker: "A", IsBuy: true, Price: 100, Shares: 100, StopDist: .05}
	rc := risk.DefaultConfig()
	rc.MaxPosShare, rc.PerTradeRisk = .2, .01
	// Equity 10k × min(20%,10%) = 1000; five held shares consume 500.
	// Lot=2 permits four new shares. No new limit is supplied by the code.
	got := calculateEntryRiskBudget(a, rc, .1, 400, 10000, 5, 2, 1)
	if got.Shares != 4 || got.Price != 100 || got.StopDist != .05 {
		t.Fatal("risk/concentration/lot arithmetic differs", got)
	}
	if got := calculateEntryRiskBudget(a, rc, .1, 401, 10000, 5, 2, 1); got.Shares != 0 {
		t.Fatal("risk cap bypassed configured minimum")
	}
	if got := calculateEntryRiskBudget(a, rc, .1, 0, 10000, 11, 1, 1); got.Shares != 0 {
		t.Fatal("held position above cap allowed an addition")
	}
	// The existing position consumes the ordinary concentration budget. The
	// reduced limit of 1000 × 0.2 applies to the new order alone.
	if got := calculateEntryRiskBudget(a, rc, .1, 0, 10000, 5, 1, .2); got.Shares != 2 {
		t.Fatalf("wrong reduced order size with a holding: %d", got.Shares)
	}
	if got := calculateEntryRiskBudget(a, rc, .1, 0, 10000, 9, 1, .2); got.Shares != 1 {
		t.Fatalf("reduced order exceeded the remaining concentration budget: %d", got.Shares)
	}
}

func TestEntryBudgetRoundingCannotExceedTheCap(t *testing.T) {
	price := .57
	budget := math.Nextafter(3*price, 0)
	if got := constrainEntryQuantity(5, budget, price); got != 2 {
		t.Fatalf("budget %.17f cannot buy %d shares at %.17f", budget, got, price)
	}
}

func TestEntryBudgetUnavailableLotAndNonfiniteInputsDeny(t *testing.T) {
	base := Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .05}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1} {
		if got, reserve := calculateEntryCashBudget(base, execution.CostModel{}, 0, bad, 1, 1); got.Shares != 0 || reserve != 0 {
			t.Fatal("invalid cash accepted", bad)
		}
		if got, reserve := calculateEntryCashBudget(base, execution.CostModel{CommissionPct: bad}, 0, 1000, 1, 1); got.Shares != 0 || reserve != 0 {
			t.Fatal("invalid costs accepted", bad)
		}
		if got := calculateEntryRiskBudget(base, risk.DefaultConfig(), .1, 0, bad, 0, 1, 1); got.Shares != 0 {
			t.Fatal("invalid equity accepted", bad)
		}
	}
	for _, lot := range []int{0, -1} {
		if got, reserve := calculateEntryCashBudget(base, execution.CostModel{}, 0, 1000, 1, lot); got.Shares != 0 || reserve != 0 {
			t.Fatal("missing lot became lot one")
		}
		if got := calculateEntryRiskBudget(base, risk.DefaultConfig(), .1, 0, 10000, 0, lot, 1); got.Shares != 0 {
			t.Fatal("risk sizing invented a lot")
		}
	}
	if got, reserve := calculateEntryCashBudget(Action{Price: math.MaxFloat64, Shares: 2}, execution.CostModel{}, 0, math.MaxFloat64, 1, 1); got.Shares != 1 || reserve != math.MaxFloat64 {
		t.Fatal("finite one-share overflow control failed", got.Shares, reserve)
	}
}

func TestEntryBudgetMinimumNeverBlocksVerifiedReductions(t *testing.T) {
	for _, cover := range []bool{false, true} {
		b := &fakeBroker{}
		e := recoveryEngine(t, "", b, nil)
		e.cfg.MinPositionValue = 5000
		qty := 1
		if cover {
			qty = -1
		}
		e.ledger["A"] = &ledgerPos{qty: qty, avg: 100}
		a := Action{Ticker: "A", Shares: 1, Price: 100, IsBuy: cover, Cover: cover}
		if err := e.place(context.Background(), a, nil); err != nil || b.buys+b.sells != 1 {
			t.Fatal("entry minimum blocked a verified reduction", cover, err)
		}
	}
}

type entryBudgetAvailableBroker struct {
	*executionOriginBroker
	available float64
}

func (b *entryBudgetAvailableBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	s, err := b.executionOriginBroker.AccountSnapshot()
	s.AvailableCash = b.available
	return s, err
}

func entryBudgetCycle(t *testing.T, available float64) runtimeChainInputs {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "engine.json")
	base := &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}
	b := &entryBudgetAvailableBroker{executionOriginBroker: base, available: available}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxShare, e.cfg.MinPositionValue = .2, 500
	e.RestoreState()
	if err := configureDecisionAudit(e, filepath.Join(root, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	read := func(name string, optional bool) []byte {
		raw, err := os.ReadFile(name)
		if optional && os.IsNotExist(err) {
			return []byte{}
		}
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	return runtimeChainInputs{Events: read(filepath.Join(root, "audit/events.jsonl"), false), Profiles: read(filepath.Join(root, "audit/parameter-profiles.jsonl"), false), Preflights: read(path+".entry-preflights.jsonl", true), Submissions: read(path+".submissions.jsonl", true), Fills: read(path+".fills.jsonl", true), Checkpoint: read(path, false), CodeID: decisionParametersCode()}
}

func TestEntryBudgetActualCycleRefusesTinyOrderAndKeepsValidControl(t *testing.T) {
	for name, available := range map[string]float64{"cash-below-minimum": 150, "cash-at-minimum": 550} {
		in := entryBudgetCycle(t, available)
		result, err := verifyRuntimeChain(in)
		if err != nil || result.ExecutionAuthorized || result.FullProfileReady {
			t.Fatal("native budget cycle invalid", name, err)
		}
		if available == 150 && (result.Requests != 0 || result.OrderFills != 0) {
			t.Fatal("tiny cash order reached broker", result.Requests, result.OrderFills)
		}
		if available == 550 && (result.Requests != 1 || result.OrderFills != 1 || result.Cycles[0].Actions[0].FilledShares != 5) {
			t.Fatal("five-share positive Cycle control failed", result.Requests, result.OrderFills)
		}
		exportRuntimeChain(t, in, result, name)
	}
}

func TestEntryBudgetAdapterRechecksMinimumAfterItsWait(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &preflightContextBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MinPositionValue = 400
	b.beforeGuard = func() { e.cfg.MinPositionValue = 600 }
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 100}, time.Now()), nil)
	if err == nil || len(b.requests) != 0 {
		t.Fatal("late configured minimum change reached broker", err, len(b.requests))
	}
	rows := readSubmissionEvents(t, path)
	if len(rows) != 2 || !rows[1].Done || rows[1].BrokerOrderID != "" {
		t.Fatal("late refusal did not finish as unsent intent")
	}
	if root := os.Getenv("TRADERTIP_ENTRY_BUDGET_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(map[string]any{"status": "EXPECTED_UNSENT", "minimum_initial": 400, "minimum_after_wait": 600, "shares": 5, "price": 100, "external_broker_requests": 0, "live_approved": false})
		if err := os.WriteFile(filepath.Join(root, "late-minimum.json"), append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
