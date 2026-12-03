package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/trades"
)

func recoveryEngine(t *testing.T, path string, b broker.Broker, s *trades.Store) *Engine {
	t.Helper()
	e := newExecutionTestEngine(EngineConfig{}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.SetStatePath(path)
	e.SetTrades(s)
	return e
}

func TestRecoveryOutboxPublishesExactlyOnce(t *testing.T) {
	dir := t.TempDir()
	store, err := trades.NewStore(filepath.Join(dir, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	tr := trades.Trade{ID: "close-stable", Ticker: "A", Qty: 10, EntryPrice: 100, ExitPrice: 99, PnL: -10, ExitTime: "2026-10-30T16:00:00+03:00"}
	st := engineStateJSON{ClosedOutbox: []trades.Trade{tr}, Ledger: map[string]ledgerPosJSON{"A": {Qty: 0}}}
	for _, published := range []bool{false, true} {
		// Each case starts from its own historical checkpoint. The first
		// recovery upgrades its file; a subsequent legacy write to that same
		// path would now be an intentionally forbidden native downgrade.
		path := filepath.Join(t.TempDir(), "engine.json")
		if published {
			if err := store.Add(tr); err != nil {
				t.Fatal(err)
			}
		}
		if err := SaveEngineState(path, st); err != nil {
			t.Fatal(err)
		}
		e := recoveryEngine(t, path, &fakeBroker{}, store)
		var callbacks int
		e.onClosed = func(trades.Trade) { callbacks++ }
		e.RestoreState()
		all, err := store.All()
		if err != nil || len(all) != 1 || all[0].ID != tr.ID {
			t.Fatalf("history replay: %v %v", all, err)
		}
		if callbacks != 0 {
			t.Fatal("recovery repeated learning/callbacks")
		}
		saved, err := LoadEngineState(path)
		if err != nil || len(saved.ClosedOutbox) != 0 {
			t.Fatal("outbox acknowledgement not checkpointed", err)
		}
	}
}

func TestRecoveryInterruptedSubmissionBlocksDuplicateReduction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.saveState()
	if _, err := e.beginSubmission(Action{Ticker: "A", Shares: 10}, 0); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	for _, a := range []Action{{Ticker: "A", Shares: 10}, {Ticker: "B", IsBuy: true, Shares: 1}} {
		if err := r.checkAccountingOrder(a); err == nil {
			t.Fatal("interrupted submission permits another order", a)
		}
	}
}

func TestRecoveryImmediatePartialAndFinalFillShareCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &partialThenFullBroker{}
	e := recoveryEngine(t, path, b, nil)
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	st, err := LoadEngineState(path)
	if err != nil || len(st.Pending) != 1 || st.Pending[0].Filled != 5 || st.Pending[0].FilledNotional != 500 || st.Ledger["SBER"].Qty != 5 {
		t.Fatalf("partial checkpoint: %+v %v", st, err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if r.accountingIssues["SBER"] == "" || r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("restart lost the missing-commission entry hold", r.accountingIssues)
	}
	r.refreshWorking(context.Background())
	r.refreshWorking(context.Background())
	if got := r.ledger["SBER"].qty; got != 10 {
		t.Fatalf("partial replay duplicated: %d", got)
	}
	saved, err := LoadEngineState(path)
	if err != nil || saved.Ledger["SBER"].Qty != 10 {
		t.Fatal("final fill missing from checkpoint", err)
	}
}

func TestRecoveryObservedCancellationWithoutNewFillReleasesReservation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	fee := .5
	b := &lifetimeEngineBroker{state: &broker.OrderState{Status: broker.StatusPartial, FilledShares: 5, Price: 100, Commission: &fee}}
	e := recoveryEngine(t, path, b, nil)
	addWorking(e, "buy", "A", true, 10, 100)
	p := e.pending[0]
	e.refreshWorking(context.Background())
	before, err := LoadEngineState(path)
	if err != nil || before == nil || len(before.Pending) != 1 || before.Pending[0].Filled != 5 || before.FillJournal == nil || before.FillJournal.Bytes == 0 || e.Reserved() != 500 {
		t.Fatal("partial entry was not checkpointed with a live reservation", before, err)
	}
	b.state.Status = statusCanceled
	e.refreshWorking(context.Background())
	if p.Status != statusCanceled || e.Reserved() != 0 {
		t.Fatal("verified cancellation did not release the reservation")
	}
	// Recreate the engine immediately after observing cancellation. No later
	// account snapshot or final cycle save is allowed to hide a stale checkpoint.
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	after, err := LoadEngineState(path)
	if err != nil || after == nil || len(r.pending) != 0 || r.Reserved() != 0 || len(after.Pending) != 0 {
		t.Fatal("confirmed cancellation resurrected a working order after restart", after, err)
	}
	reads := b.contextualState
	r.refreshWorking(context.Background())
	if b.contextualState != reads || b.buys+b.sells+b.contextualCancel+b.legacyCancel != 0 || r.fillRecoveryBlocked() || len(r.accountingIssues) != 0 {
		t.Fatal("already observed cancellation required further broker work or a hold")
	}
	if after.FillJournal == nil || *before.FillJournal != *after.FillJournal || r.ledger["A"].qty != 5 || r.ledger["A"].commission != fee || !r.lastTrade["A"].Equal(before.LastTrade["A"]) {
		t.Fatal("status-only observation changed financial evidence or cooldown")
	}
}

func TestRecoveryUnconfirmedCancellationCheckpointsObservedEntryCooldown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	fee := .2
	b := &lifetimeEngineBroker{state: &broker.OrderState{Status: broker.StatusPartial, FilledShares: 2, Price: 100, Commission: &fee}}
	e := recoveryEngine(t, path, b, nil)
	addWorking(e, "buy", "A", true, 10, 100)
	p := e.pending[0]
	if err := e.refreshFinalFill(p); err == nil || !e.uncertainTickers["A"] {
		t.Fatal("working remainder was treated as confirmed canceled")
	}
	stamp := e.lastTrade["A"]
	if stamp.IsZero() || e.ledger["A"].qty != 2 {
		t.Fatal("confirmed partial did not start the entry cooldown")
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if r.fillRecoveryBlocked() || !r.uncertainTickers["A"] || len(r.pending) != 1 || r.pending[0].Filled != 2 || r.ledger["A"].qty != 2 || !r.lastTrade["A"].Equal(stamp) {
		t.Fatal("restart lost the partial fill, its cooldown or the unresolved remainder")
	}
}

func TestRecoveryCancellationRacePersistsFilledCloseAndReportsIt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "engine.json")
	journalPath := filepath.Join(dir, "orders.jsonl")
	store, err := trades.NewStore(filepath.Join(dir, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	fee := .5
	b := &lifetimeEngineBroker{state: &broker.OrderState{Status: broker.StatusFilled, FilledShares: 5, Price: 100, Commission: &fee}}
	e := recoveryEngine(t, path, b, store)
	e.jn = broker.NewJournal(journalPath)
	addWorking(e, "buy", "A", true, 5, 100)
	e.refreshWorking(context.Background())
	addWorking(e, "exit", "A", false, 5, 105)
	e.saveState()
	b.state.Price = 105
	var callbacks int
	e.onClosed = func(trades.Trade) {
		callbacks++
		// This runs before the cancel path returns. The first committed
		// financial state must already exclude the broker's terminal order.
		st, loadErr := LoadEngineState(path)
		if loadErr != nil || st == nil || len(st.Pending) != 0 || st.Ledger["A"].Qty != 0 {
			t.Fatal("fill was committed before the order stopped being working", loadErr)
		}
	}
	if n, err := e.CancelTicker("A"); err != nil || n != 1 || callbacks != 1 || b.contextualCancel != 1 || b.contextualState != 2 {
		t.Fatal("cancellation race failed to settle once", n, err, callbacks)
	}
	history := e.jn.Snapshot()
	if len(history) != 1 || history[0].OrderID != "bx-exit" || history[0].Status != statusFilled || history[0].Shares != 5 || history[0].FillPrice != 105 || history[0].Commission != fee {
		t.Fatal("the order journal misreported a filled exit as canceled", history)
	}
	r := recoveryEngine(t, path, b, store)
	r.jn = broker.NewJournal(journalPath)
	r.onClosed = func(trades.Trade) { t.Fatal("closed position was processed again after restart") }
	r.RestoreState()
	r.refreshWorking(context.Background())
	all, err := store.All()
	if err != nil || r.fillRecoveryBlocked() || len(r.pending) != 0 || b.contextualState != 2 || len(all) != 1 || all[0].Qty != 5 || all[0].PnL != 24 || all[0].Commission != 1 {
		t.Fatal("restart changed the final cash result or retried the already filled close", all, err)
	}
	d := &dashboard{eng: r, br: b, jn: r.jn}
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var view ordersResp
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || w.Code != http.StatusOK || len(view.Recent) != 1 || view.Recent[0].Status != statusFilled || view.Recent[0].OrderID != "bx-exit" {
		t.Fatal("orders API lost the actual broker outcome after restart", w.Code, err, view.Recent)
	}
}

func TestRecoveryFailedHistoryWriteRetainsOutbox(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "engine.json")
	store, err := trades.NewStore(filepath.Join(dir, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	bad := filepath.Join(store.Dir(), "2026", "11", "02.json")
	if err := os.MkdirAll(filepath.Dir(bad), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("corrupt-history"), 0600); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, &fakeBroker{}, store)
	e.applyFill("A", true, 10, 100, 1, "test", "", nil, now, false)
	e.applyFill("A", false, 10, 99, 1, "test", "", nil, now.Add(time.Minute), true)
	st, err := LoadEngineState(path)
	if err != nil || len(st.ClosedOutbox) != 1 || st.Ledger["A"].Qty != 0 {
		t.Fatal("failed history lost execution", err)
	}
	if len(e.accountingIssues) == 0 {
		t.Fatal("history write failure must halt new exposure")
	}
	data, _ := os.ReadFile(bad)
	if string(data) != "corrupt-history" {
		t.Fatal("existing history overwritten")
	}
}

func TestRecoveryConcurrentCheckpointNeverSplitsFill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 15; i++ {
			e.applyFill("A", true, 1, 100, 0, "test", "", nil, time.Now(), false)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 15; i++ {
			e.saveState()
		}
	}()
	wg.Wait()
	st, err := LoadEngineState(path)
	if err != nil || st.Ledger["A"].Qty != 15 {
		t.Fatal("concurrent checkpoint lost fills", err)
	}
}

func TestRecoveryCorruptStateBlocksEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	if err := e.checkAccountingOrder(Action{Ticker: "A", IsBuy: true, Shares: 1}); err == nil {
		t.Fatal("corrupt state silently ignored")
	}
}

func TestResearchOnlyNoBuyDoesNotChangeTradingPolicy(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.ai2Store = &AI2{data: &ai2File{Tickers: map[string]AI2Rec{"A": {SchemaVersion: "causal-v2", NoBuy: true, ExecutionApproval: "research_only"}}}}
	if err := e.checkHistoricalRegime(Action{Ticker: "A", IsBuy: true, Shares: 1}, time.Now()); err != nil {
		t.Fatal("unapproved research changed execution policy", err)
	}
}

type cumulativeFeeBroker struct{ fakeBroker }

func (*cumulativeFeeBroker) Buy(ticker string, shares int, price float64) (*broker.Order, error) {
	fee := 5.
	return &broker.Order{ID: "cumulative-fee", Ticker: ticker, IsBuy: true, Shares: shares, FilledShares: 2, Price: 100, Status: broker.StatusPartial, Commission: &fee}, nil
}
func (*cumulativeFeeBroker) OrderState(string) (*broker.OrderState, error) {
	fee := 7.
	return &broker.OrderState{Status: broker.StatusFilled, FilledShares: 10, Price: 110, Commission: &fee}, nil
}

func TestRecoveryBrokerFeesReachClosedTrade(t *testing.T) {
	dir := t.TempDir()
	store, err := trades.NewStore(filepath.Join(dir, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "engine.json")
	e := recoveryEngine(t, path, &cumulativeFeeBroker{}, store)
	// 2 shares at 100, then 8 at 112.50 give the reported average of 110.
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 112.5, Reason: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &cumulativeFeeBroker{}, store)
	r.RestoreState()
	r.refreshWorking(context.Background())
	if p := r.ledger["A"]; p.qty != 10 || p.avg != 110 || p.commission != 7 {
		t.Fatalf("actual cumulative values lost: %+v", p)
	}
	r.fillMu.Lock()
	r.applyFillSerial("A", false, 10, 120, 11, "test", "", nil, time.Now(), true, "broker")
	r.fillMu.Unlock()
	all, err := store.All()
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	if all[0].PnL != 82 || all[0].Commission != 18 || all[0].CommissionSource != "broker" {
		t.Fatalf("actual fee/net mismatch: %+v", all[0])
	}
}

func TestRecoveryLossCountAndPriceSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.dayLosers = 3
	e.dayLosersDay = "2026-11-02"
	e.lastLossPrice["A"] = 100
	e.saveState()
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if r.dayLosers != 3 || r.dayLosersDay != "2026-11-02" || r.lastLossPrice["A"] != 100 {
		t.Fatal("restart reset risk counters")
	}
}

func TestReconciliationPreservesEvidenceAndBlocksNewExposure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.applyFill("A", true, 10, 100, 1, "test", "", nil, time.Now(), false)
	e.reconcile(nil) // broker position disappeared without an observed execution
	if err := e.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}); err == nil {
		t.Fatal("unexplained disappearance permits new exposure")
	}
	if data, err := os.ReadFile(path + ".reconciliation.jsonl"); err != nil || len(data) == 0 {
		t.Fatal("old accounting evidence lost", err)
	}
}
