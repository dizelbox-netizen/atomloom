package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type stateLifecycleBroker struct {
	identityBroker
	observation broker.OrderState
}

func (b *stateLifecycleBroker) SubmitOrder(request broker.OrderRequest) (*broker.Order, error) {
	order, err := b.identityBroker.SubmitOrder(request)
	if err != nil {
		return nil, err
	}
	if request.IsBuy {
		fee := 1.
		order.Status = broker.StatusPartial
		order.FilledShares = 4
		order.FilledPrice = 100
		order.Commission = &fee
	} else {
		fee := 1.1
		order.Status = broker.StatusFilled
		order.FilledShares = request.Shares
		order.FilledPrice = 110
		order.Commission = &fee
	}
	return order, nil
}

func (b *stateLifecycleBroker) OrderState(string) (*broker.OrderState, error) {
	cp := b.observation
	return &cp, nil
}

func lifecycleRestart(t *testing.T, source *Engine, b *stateLifecycleBroker, store *trades.Store) *Engine {
	t.Helper()
	r := recoveryEngine(t, source.statePath, b, store)
	if source.cfg.ProactiveCfg != nil {
		cfg := *source.cfg.ProactiveCfg
		r.cfg.ProactiveCfg = &cfg
		r.cfg.Proactive = proactive.NewIsolated(cfg)
	}
	r.RestoreState()
	if r.fillRecoveryBlocked() {
		t.Fatal("known lifecycle checkpoint cannot recover")
	}
	return r
}

func lifecycleExport(t *testing.T, scenario, name string, raw []byte) {
	t.Helper()
	root := os.Getenv("SC1_EXPORT")
	if root == "" {
		return
	}
	dir := filepath.Join(root, scenario)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func lifecycleCheckpoint(t *testing.T, e *Engine, scenario, name string) {
	t.Helper()
	raw, err := os.ReadFile(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	lifecycleExport(t, scenario, name, raw)
}

func lifecycleArtifacts(t *testing.T, e *Engine, store *trades.Store, scenario string) {
	t.Helper()
	for _, suffix := range []string{".submissions.jsonl", ".fills.jsonl", ".fee-observations.jsonl", ".holds.jsonl"} {
		raw, err := os.ReadFile(e.statePath + suffix)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		lifecycleExport(t, scenario, strings.TrimPrefix(suffix, "."), raw)
	}
	all, err := store.All()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	lifecycleExport(t, scenario, "trades.json", raw)
}

type automaticLifecycleBroker struct {
	identityBroker
	state broker.OrderState
}

func (*automaticLifecycleBroker) Live() bool { return false }

func (*automaticLifecycleBroker) CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool) {
	return broker.InstrumentMetadata{Lot: 1, Tick: .01, KnownAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Source: "synthetic"}, true
}

func (b *automaticLifecycleBroker) Quote(string) (broker.Quote, error) {
	return broker.Quote{At: time.Now(), Bid: 100, Ask: 100}, nil
}

func (b *automaticLifecycleBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	snapshot := broker.AccountSnapshot{
		AccountID: "fixture", RetrievedAt: time.Now(), Valuation: "broker_market",
		Cash: b.balance, AvailableCash: b.balance, Equity: b.balance, Positions: b.positions,
	}
	if len(b.positions) != 0 {
		snapshot.MarketPricesRUB = map[string]float64{"SBER": 100}
		snapshot.Equity += float64(b.positions[0].Qty) * 100
	}
	return snapshot, nil
}

func (b *automaticLifecycleBroker) SubmitOrder(request broker.OrderRequest) (*broker.Order, error) {
	order, err := b.identityBroker.SubmitOrder(request)
	if err != nil {
		return nil, err
	}
	if request.IsBuy {
		if len(b.requests) != 1 || request.Shares <= 6 || request.Limit != 100 {
			b.t.Fatalf("unexpected entry: %+v", request)
		}
		fee := 1.0
		order.Status, order.FilledShares, order.FilledPrice, order.Commission = broker.StatusPartial, 4, 100, &fee
		b.state = broker.OrderState{Status: order.Status, FilledShares: 4, Price: 100, Commission: &fee}
		b.working = []broker.Order{*order}
		b.positions = []broker.Position{{Ticker: request.Ticker, Qty: 4, AvgPrice: 100}}
		b.balance -= 401
	} else {
		if len(b.requests) != 2 || request.Shares != 6 || request.Limit != 0 || len(b.working) != 0 {
			b.t.Fatalf("unexpected exit: %+v", request)
		}
		fee := 1.1
		order.Status, order.FilledShares, order.FilledPrice, order.Commission = broker.StatusFilled, 6, 99, &fee
		b.positions = nil
		b.balance += 6*99 - fee
	}
	return order, nil
}

func (b *automaticLifecycleBroker) OrderState(id string) (*broker.OrderState, error) {
	if len(b.requests) == 0 || id != "exchange-"+b.requests[0].RequestID {
		return nil, fmt.Errorf("unknown fixture order %s", id)
	}
	state := b.state
	return &state, nil
}

func (b *automaticLifecycleBroker) CancelOrder(id string) error {
	if len(b.working) != 1 || id != b.working[0].ID {
		return fmt.Errorf("unexpected fixture cancellation %s", id)
	}
	b.cancels++
	fee := 1.5
	b.state = broker.OrderState{Status: statusCanceled, FilledShares: 6, Price: 100, Commission: &fee}
	b.working = nil
	b.positions[0].Qty = 6
	b.balance -= 200.5
	return nil
}

func TestStateLifecycleAutomaticCycleCancelsRemainderAndClosesAfterRestart(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	path := filepath.Join(root, "engine.json")
	store, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	const initialCash = 40000
	b := &automaticLifecycleBroker{identityBroker: identityBroker{t: t, path: path, fakeBroker: fakeBroker{balance: initialCash}}}
	newEngine := func() *Engine {
		e := dailyRiskBudgetEngine(t, path, b)
		cfg := proactive.DefaultCfg()
		cfg.MCSim = 128
		cfg.Forbidden = nil
		cfg.SoftMode = false
		e.cfg.Proactive, e.cfg.ProactiveCfg = proactive.NewIsolated(cfg), &cfg
		e.SetTrades(store)
		e.cfg.MaxShare = .1
		e.cfg.TimeStop = time.Minute
		return e
	}
	stocks := []Stock{{Ticker: "SBER"}}
	e := newEngine()
	e.cfg.Proactive = proactiveRuntimeController(t, time.Now().In(risk.MSK))
	if err := configureDecisionAudit(e, filepath.Join(root, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(ctx, mcExecutionSource{}, mandatoryChoiceIndicator{strategy.Buy}, stocks, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	if len(b.requests) != 1 || len(e.pending) != 1 || e.pending[0].Filled != 4 || e.pending[0].Status != statusPartial {
		t.Fatalf("automatic entry did not produce a partial fill: requests=%+v outcome=%+v refusals=%+v", b.requests, e.CycleObservation(), e.Rejections())
	}
	entry := e.pending[0]
	if entry.Shares != 10 || entry.ProactBranch != "SBER|breakoutHigh|prevHigh|100" || entry.ProactMCID == "" ||
		entry.ProactExit == nil || entry.CycleID == "" || entry.DecisionActionID == "" || entry.EntryDecision == nil {
		t.Fatal("entry missed its original plan, risk witness or trade decision", entry)
	}
	lifecycleCheckpoint(t, e, "automatic", "01-partial.json")

	r := newEngine()
	r.RestoreState()
	if len(r.pending) != 1 || r.pending[0].OrderID != entry.OrderID || r.pending[0].Filled != 4 ||
		r.pending[0].ProactBranch != entry.ProactBranch || r.pending[0].ProactMCID != entry.ProactMCID {
		t.Fatal("restart changed the pending entry or its original plan", r.pending)
	}
	// Advance the planning clock past the signal and holding deadlines. The
	// order, account and fee observations still use the broker's current clock.
	afterExpiry := time.Now().Add(trades.EntrySignalTTL + time.Second)
	r.cycleWithDecisionClock(ctx, workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, stocks, 1, 2, 0, 0,
		func() time.Time { return afterExpiry })
	if position := r.ledger["SBER"]; b.cancels != 1 || len(b.requests) != 2 || r.requiresReconciliation() || position != nil && position.qty != 0 {
		t.Fatalf("cancellation and automatic exit did not settle: cancellations=%d requests=%+v outcome=%+v holds=%+v", b.cancels, b.requests, r.CycleObservation(), r.accountingIssues)
	}
	lifecycleCheckpoint(t, r, "automatic", "02-closed.json")

	last := newEngine()
	last.RestoreState()
	last.Cycle(ctx, workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, stocks, 1, 2, 0, 0)
	fills, err := readOrderFillJournal(ctx, path+".fills.jsonl")
	entryFills := fills.Orders[entry.OrderID]
	if err != nil || len(fills.Orders) != 2 || entryFills.RecordedDeltas != 2 || !entryFills.FeesConfirmed ||
		entryFills.CumulativeShares != 6 || !sameFillAmount(entryFills.CumulativeCommission, 1.5) ||
		entryFills.ProactBranch != entry.ProactBranch || entryFills.ProactMCID != entry.ProactMCID {
		t.Fatalf("late fill was not reconciled against the original entry: %+v %v", fills, err)
	}
	closed, err := store.All()
	const net = -8.6 // six shares lose one ruble each, plus 2.60 in fees
	budget, _ := last.cfg.Proactive.BudgetStatus()
	if err != nil || len(closed) != 1 || closed[0].Qty != 6 || math.Abs(closed[0].PnL-net) > 1e-9 ||
		math.Abs(closed[0].Commission-2.6) > 1e-9 || closed[0].CommissionSource != "broker" ||
		closed[0].EntryDecision == nil || closed[0].EntryDecision.ID != entry.EntryDecision.ID ||
		math.Abs(b.balance-(initialCash+net)) > 1e-9 || budget.Entries != 1 || math.Abs(budget.PnL-net) > 1e-9 ||
		len(last.PendingOrders()) != 0 || len(last.ExitContinuations()) != 0 || len(b.positions) != 0 ||
		len(b.requests) != 2 || b.cancels != 1 || b.buys+b.sells != 0 || last.requiresReconciliation() {
		t.Fatalf("settlement after restart differs from broker cash: closed=%+v err=%v budget=%+v cash=%.2f", closed, err, budget, b.balance)
	}
	lifecycleCheckpoint(t, last, "automatic", "03-restarted.json")
	lifecycleArtifacts(t, last, store, "automatic")
}

func TestStateLifecycleProposalPartialFeesCancelRestartAndClose(t *testing.T) {
	b := &stateLifecycleBroker{}
	e, a, report := mcExecutionFixture(t, b)
	b.t = t
	b.path = e.statePath
	store, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(store)
	a.Shares = 10
	id, err := e.bindProactiveMC(a, report, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.ProactMCID = id
	cycle := "11111111-1111-4111-8111-111111111111/1"
	origin := decisionCorrelation{cycle, cycle + "/execution/1"}
	ctx := context.WithValue(context.Background(), decisionCorrelationKey{}, origin)
	if err := e.proposeContext(ctx, a); err != nil {
		t.Fatal(err)
	}
	e.saveState()
	orders := e.PendingOrders()
	if len(orders) != 1 {
		t.Fatal("proposal not available")
	}
	lifecycleCheckpoint(t, e, "settled", "01-proposal.json")
	if err := e.Confirm(context.Background(), orders[0].ID, orders[0].Revision); err != nil {
		t.Fatal(err)
	}
	if len(b.requests) != 1 || e.ledger[a.Ticker].qty != 4 || e.ledger[a.Ticker].commission != 1 {
		t.Fatal("initial partial fill incorrect")
	}
	lifecycleCheckpoint(t, e, "settled", "02-partial.json")
	r := lifecycleRestart(t, e, b, store)
	if len(r.pending) != 1 || r.pending[0].ProactMCID != id || r.pending[0].CycleID != origin.CycleID || r.pending[0].DecisionActionID != origin.ActionID {
		t.Fatal("entry origins lost on restart")
	}
	fee := 1.5
	// The buy limit is 100. After four shares at 100, two fill at 97
	// and the last share at 92, giving cumulative averages of 99 and 98.
	b.observation = broker.OrderState{Status: broker.StatusPartial, FilledShares: 6, Price: 99, Commission: &fee}
	r.refreshWorking(context.Background())
	r.refreshWorking(context.Background())
	if r.ledger[a.Ticker].qty != 6 || r.ledger[a.Ticker].avg != 99 || r.ledger[a.Ticker].commission != 1.5 {
		t.Fatal("cumulative price/fee delta incorrect")
	}
	lifecycleCheckpoint(t, r, "settled", "03-next-fill.json")
	fee = 1.8
	b.observation = broker.OrderState{Status: statusCanceled, FilledShares: 7, Price: 98, Commission: &fee}
	if n, err := r.CancelTicker(a.Ticker); err != nil || n != 1 {
		t.Fatal("final cancellation not confirmed", n, err)
	}
	if r.ledger[a.Ticker].qty != 7 || r.ledger[a.Ticker].avg != 98 || r.ledger[a.Ticker].commission != 1.8 {
		t.Fatal("last fill at cancellation lost")
	}
	lifecycleCheckpoint(t, r, "settled", "04-canceled.json")
	final := lifecycleRestart(t, r, b, store)
	if len(final.pending) != 0 || final.ledger[a.Ticker].qty != 7 {
		t.Fatal("canceled order resurrected")
	}
	if err := final.place(context.Background(), Action{Ticker: a.Ticker, Shares: 7, Price: 110, Reason: "fixture close"}, nil); err != nil {
		t.Fatal(err)
	}
	all, err := store.All()
	if err != nil || len(all) != 1 {
		t.Fatal("closed trade missing or duplicated", err)
	}
	if math.Abs(all[0].PnL-81.1) > 1e-9 || math.Abs(all[0].Commission-2.9) > 1e-9 || all[0].CommissionSource != "broker" {
		t.Fatalf("hand-computed net mismatch: %+v", all[0])
	}
	lifecycleCheckpoint(t, final, "settled", "05-closed.json")
	last := lifecycleRestart(t, final, b, store)
	last.RestoreState()
	last.saveState()
	all, err = store.All()
	if err != nil || len(all) != 1 || last.ledger[a.Ticker].qty != 0 || len(b.requests) != 2 || b.buys+b.sells != 0 {
		t.Fatal("restart duplicated request, trade or position")
	}
	lifecycleCheckpoint(t, last, "settled", "06-restarted.json")
	lifecycleArtifacts(t, last, store, "settled")
}

func TestStateLifecycleCommissionOnlyRevisionRemainsUnsettledAcrossRestart(t *testing.T) {
	b := &stateLifecycleBroker{}
	path := filepath.Join(t.TempDir(), "engine.json")
	b.t = t
	b.path = path
	store, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, b, store)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	lifecycleCheckpoint(t, e, "fee-revision", "01-partial.json")
	r := lifecycleRestart(t, e, b, store)
	fee := 1.2
	b.observation = broker.OrderState{Status: broker.StatusPartial, FilledShares: 4, Price: 100, Commission: &fee}
	r.refreshWorking(context.Background())
	r.refreshWorking(context.Background())
	if r.ledger["A"].qty != 4 || r.ledger["A"].commission != 1 || len(r.accountingIssues) == 0 {
		t.Fatal("ambiguous fee revision silently assigned to earlier fills")
	}
	b.observation.Status = statusCanceled
	if n, err := r.CancelTicker("A"); err != nil || n != 1 {
		t.Fatal("risk-reducing cancellation failed", n, err)
	}
	lifecycleCheckpoint(t, r, "fee-revision", "02-canceled-held.json")
	last := lifecycleRestart(t, r, b, store)
	if last.ledger["A"].qty != 4 || last.ledger["A"].commission != 1 || len(last.accountingIssues) == 0 {
		t.Fatal("restart lost original fee or unresolved hold")
	}
	if err := last.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}); err == nil {
		t.Fatal("unsettled account allows new risk")
	}
	all, err := store.All()
	if err != nil || len(all) != 0 || len(b.requests) != 1 {
		t.Fatal("fee revision fabricated close/request")
	}
	lifecycleCheckpoint(t, last, "fee-revision", "03-restarted-held.json")
	lifecycleArtifacts(t, last, store, "fee-revision")
}
