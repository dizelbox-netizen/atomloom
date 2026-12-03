package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestPositionObservationDoesNotAbsorbUnobservedFill(t *testing.T) {
	b := &cancelStateBroker{state: &broker.OrderState{Status: statusPartial, FilledShares: 4, Price: 100}}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, nil)
	addWorking(e, "entry", "A", true, 10, 100)
	e.refreshWorking(context.Background())
	// The broker position endpoint sees another 3 shares before OrderState does.
	e.reconcile([]broker.Position{{Ticker: "A", Qty: 7, AvgPrice: 100}})
	e.saveState()
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	b.state = &broker.OrderState{Status: statusPartial, FilledShares: 7, Price: 100}
	r.refreshWorking(context.Background())
	if r.ledger["A"].qty != 7 || r.pending[0].Filled != 7 {
		t.Fatalf("position snapshot counted the fill twice: qty=%d filled=%d", r.ledger["A"].qty, r.pending[0].Filled)
	}
	if r.checkAccountingOrder(Action{Ticker: "A", Shares: 7, Price: 100}) == nil {
		t.Fatal("unresolved snapshot permits reduction")
	}
}

func TestPositionObservationLaggingSnapshotDoesNotReopenSoldShares(t *testing.T) {
	b := &cancelStateBroker{state: &broker.OrderState{Status: statusPartial, FilledShares: 3, Price: 110}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	addWorking(e, "exit", "A", false, 10, 110)
	e.refreshWorking(context.Background())
	e.reconcile([]broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}) // stale pre-fill snapshot
	b.state = &broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 110}
	e.refreshWorking(context.Background())
	if e.ledger["A"].qty != 0 {
		t.Fatalf("stale snapshot resurrected sold shares: %d", e.ledger["A"].qty)
	}
}

func TestPositionObservationDisappearanceKeepsPendingExitBasis(t *testing.T) {
	b := &cancelStateBroker{state: &broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 110}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100, commission: 1}
	addWorking(e, "exit", "A", false, 10, 110)
	e.reconcile(nil) // position endpoint sees completion before OrderState
	if lp := e.ledger["A"]; lp == nil || lp.qty != 10 || lp.avg != 100 || lp.commission != 1 {
		t.Fatal("snapshot deleted execution basis before final fill")
	}
	e.refreshWorking(context.Background())
	if e.ledger["A"].qty != 0 {
		t.Fatal("final confirmed execution did not close the position")
	}
}

func TestPositionObservationNewPendingEntryNotAdoptedFromPosition(t *testing.T) {
	b := &cancelStateBroker{state: &broker.OrderState{Status: statusPartial, FilledShares: 5, Price: 100}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	addWorking(e, "entry", "A", true, 10, 100)
	e.reconcile([]broker.Position{{Ticker: "A", Qty: 5, AvgPrice: 100}})
	e.refreshWorking(context.Background())
	if e.ledger["A"].qty != 5 {
		t.Fatalf("unknown position plus pending entry doubled exposure: %d", e.ledger["A"].qty)
	}
}

func TestPositionObservationInvalidListCannotMutateLedger(t *testing.T) {
	for _, kind := range []string{"duplicate", "missing ticker", "nonfinite price"} {
		t.Run(kind, func(t *testing.T) {
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			ps := []broker.Position{{Ticker: "A", Qty: 11, AvgPrice: 100}, {Ticker: "B", Qty: 5, AvgPrice: 100}}
			switch kind {
			case "duplicate":
				ps[1].Ticker = "A"
			case "missing ticker":
				ps[1].Ticker = ""
			case "nonfinite price":
				ps[1].AvgPrice = math.NaN()
			}
			e.reconcile(ps)
			if len(e.ledger) != 1 || e.ledger["A"].qty != 10 {
				t.Fatal("malformed snapshot partially replaced ledger")
			}
			if e.checkAccountingOrder(Action{Ticker: "A", Shares: 10, Price: 100}) == nil {
				t.Fatal("malformed snapshot permits a reduction")
			}
			evidence, err := os.ReadFile(e.statePath + ".position-observations.jsonl")
			if err != nil || !json.Valid(evidence) {
				t.Fatalf("malformed numeric evidence lost: %s %v", evidence, err)
			}
			if kind == "nonfinite price" && !strings.Contains(string(evidence), `"average":"NaN"`) {
				t.Fatal("raw invalid price not retained")
			}
		})
	}
}

func TestPositionObservationClosedPositionCannotBeResurrected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.applyFill("A", true, 10, 100, 0, "entry", "", nil, time.Now(), true)
	e.applyFill("A", false, 10, 110, 0, "exit", "", nil, time.Now(), true)
	if err := e.reconcile(nil); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if err := r.reconcile([]broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}); err == nil {
		t.Fatal("stale closed holding reimported")
	}
	if lp := r.ledger["A"]; lp == nil || lp.qty != 0 {
		t.Fatal("closed-position watermark lost")
	}
}

func TestPositionObservationDelayedExitPreservesNetResult(t *testing.T) {
	store, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	fee := 2.0
	b := &cancelStateBroker{state: &broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 110, Commission: &fee}}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, store)
	e.applyFill("A", true, 10, 100, 1, "entry", "", nil, time.Now(), true)
	addWorking(e, "exit", "A", false, 10, 110)
	if err := e.reconcile(nil); err == nil {
		t.Fatal("early empty snapshot accepted")
	}
	r := recoveryEngine(t, path, b, store)
	r.RestoreState()
	r.refreshWorking(context.Background())
	r.refreshWorking(context.Background())
	all, err := store.All()
	// 10 * (110 - 100) - 1 entry fee - 2 exit fee = 97 RUB.
	if err != nil || len(all) != 1 || all[0].PnL != 97 || all[0].Commission != 3 || all[0].EntryPrice != 100 {
		t.Fatalf("execution economics changed: %+v %v", all, err)
	}
	if all[0].AccountingIssue == "" {
		t.Fatal("unresolved snapshot omitted from trade reliability")
	}
	if err := r.reconcile(nil); err != nil {
		t.Fatal(err)
	}
	if r.checkAccountingOrder(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}) == nil {
		t.Fatal("matching observation cleared a durable hold")
	}
}

func TestPositionObservationImportHasUnknownCostsAndNoNewExposure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	if err := e.reconcile([]broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if lp := r.ledger["A"]; lp == nil || lp.qty != 10 || !lp.commissionEstimated || lp.entryCaptured {
		t.Fatal("import fabricated entry history")
	}
	if r.checkAccountingOrder(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}) == nil {
		t.Fatal("unverified imported history permits additions")
	}
	if err := r.checkAccountingOrder(Action{Ticker: "A", Shares: 10, Price: 100}); err != nil {
		t.Fatalf("known external holding cannot be reduced: %v", err)
	}
}

type positionSnapshotBroker struct {
	cancelStateBroker
	snapshot        broker.AccountSnapshot
	entered, resume chan struct{}
	reads           int
}

func (b *positionSnapshotBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.reads++
	if b.entered != nil {
		close(b.entered)
		<-b.resume
	}
	s := b.snapshot
	s.RetrievedAt = time.Now()
	s.Valuation = "broker_market"
	return s, nil
}

type sequencedPositionBroker struct {
	cancelStateBroker
	first, next broker.AccountSnapshot
	nextState   *broker.OrderState
	reads       int
}

func (b *sequencedPositionBroker) SelectedAccountID() string { return "selected" }

func (b *sequencedPositionBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	s := b.next
	if b.reads == 0 {
		s = b.first
	}
	b.reads++
	b.state = b.nextState
	s.RetrievedAt = time.Now()
	return s, nil
}

type parallelExitSnapshotBroker struct {
	fakeBroker
	orders         map[string]broker.OrderState
	afterFirstRead map[string]broker.OrderState
	snapshot       broker.AccountSnapshot
	reads          int
}

func (b *parallelExitSnapshotBroker) OrderState(id string) (*broker.OrderState, error) {
	row, ok := b.orders[id]
	if !ok {
		return nil, errors.New("unknown fixture order")
	}
	return &row, nil
}

func (b *parallelExitSnapshotBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	if b.reads == 0 {
		b.orders = b.afterFirstRead
	}
	b.reads++
	snapshot := b.snapshot
	snapshot.RetrievedAt = time.Now()
	return snapshot, nil
}

func TestPositionObservationReconcilesParallelReductionsAcrossRestart(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name         string
		reportedQty  int
		reportedAvg  float64
		wantDisputed bool
	}{
		{name: "matches both fills", reportedQty: 3, reportedAvg: 100},
		{name: "quantity differs from both fills", reportedQty: 2, reportedAvg: 100, wantDisputed: true},
		{name: "average price differs", reportedQty: 3, reportedAvg: 101, wantDisputed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "engine.json")
			store, err := trades.NewStore(filepath.Join(dir, "trades"))
			if err != nil {
				t.Fatal(err)
			}
			entryFee, firstFee, secondFee := 1.0, .5, .75
			b := &parallelExitSnapshotBroker{
				orders: map[string]broker.OrderState{
					"bx-entry":  {Status: statusFilled, FilledShares: 10, Price: 100, Commission: &entryFee},
					"bx-first":  {Status: statusWorking},
					"bx-second": {Status: statusWorking},
				},
				afterFirstRead: map[string]broker.OrderState{
					"bx-first":  {Status: statusFilled, FilledShares: 4, Price: 110, Commission: &firstFee},
					"bx-second": {Status: statusPartial, FilledShares: 3, Price: 114, Commission: &secondFee},
				},
				snapshot: broker.AccountSnapshot{
					Valuation: "broker_market", Cash: 9779.75, AvailableCash: 9779.75, Equity: 10079.75,
					Positions: []broker.Position{{Ticker: "A", Qty: tc.reportedQty, AvgPrice: tc.reportedAvg}},
				},
			}
			e := recoveryEngine(t, path, b, store)
			addWorking(e, "entry", "A", true, 10, 100)
			e.refreshWorking(ctx)
			addWorking(e, "first", "A", false, 4, 110)
			addWorking(e, "second", "A", false, 6, 114)

			snapshot, err := e.readReconciledAccount(ctx)
			if (err != nil) != tc.wantDisputed || e.uncertainTickers["A"] != tc.wantDisputed || e.ledger["A"].qty != 3 {
				t.Fatalf("reconciliation after order/portfolio race: err=%v holds=%v position=%+v",
					err, e.accountingIssues, e.ledger["A"])
			}
			if tc.wantDisputed {
				return
			}
			if b.reads != 2 || snapshot.Cash != 9779.75 ||
				e.pending[1].Filled != 4 || e.pending[2].Filled != 3 || e.pending[2].FilledCommission != secondFee {
				t.Fatalf("did not retain both verified executions: reads=%d, account=%+v, first=%+v second=%+v",
					b.reads, snapshot, e.pending[1], e.pending[2])
			}

			reopened := recoveryEngine(t, path, b, store)
			reopened.RestoreState()
			if reopened.ledger["A"].qty != 3 || reopened.uncertainTickers["A"] {
				t.Fatal("reopening lost the reconciliation")
			}
			finalFee := 1.5
			b.orders["bx-second"] = broker.OrderState{Status: statusFilled, FilledShares: 6, Price: 114, Commission: &finalFee}
			b.snapshot = broker.AccountSnapshot{Valuation: "broker_market", Cash: 10121, AvailableCash: 10121, Equity: 10121}
			snapshot, err = reopened.readReconciledAccount(ctx)
			if err != nil || snapshot.Cash != 10121 || reopened.ledger["A"].qty != 0 {
				t.Fatalf("account did not reconcile after the last exit: account=%+v err=%v", snapshot, err)
			}
			reopened = recoveryEngine(t, path, b, store)
			reopened.RestoreState()
			if _, err := reopened.readReconciledAccount(ctx); err != nil || reopened.ledger["A"].qty != 0 ||
				b.buys+b.sells != 0 {
				t.Fatalf("second reopening changed execution: %v", err)
			}
			closed, err := store.All()
			if err != nil || len(closed) != 1 || math.Abs(closed[0].PnL-(snapshot.Cash-10000)) > 1e-9 ||
				closed[0].Commission != 3 || closed[0].AccountingIssue != "" {
				t.Fatalf("wrong realized result or duplicate close: %+v, %v", closed, err)
			}
		})
	}
}

type delayedOrderStatusBroker struct {
	*recoveringSubmissionBroker
	portfolioQuantities []int
}

func (b *delayedOrderStatusBroker) Quote(string) (broker.Quote, error) {
	return broker.Quote{At: time.Now(), Bid: 99.99, Ask: 100}, nil
}

func (b *delayedOrderStatusBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	qty := b.portfolioQuantities[0]
	if len(b.portfolioQuantities) > 1 {
		b.portfolioQuantities = b.portfolioQuantities[1:]
	}
	cash := 10000 - float64(qty)*99.1
	snapshot := broker.AccountSnapshot{
		AccountID: b.account, Valuation: "broker_market", RetrievedAt: time.Now(), Cash: cash, AvailableCash: cash,
		Equity: cash + float64(qty)*99,
	}
	if qty > 0 {
		snapshot.Positions = []broker.Position{{Ticker: "A", Qty: qty, AvgPrice: 99}}
	}
	return snapshot, nil
}

func TestPositionObservationWaitsForWorkingOrderStatus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readings []int
		disputed bool
	}{
		{"confirmed execution", []int{4}, false},
		{"portfolio behind confirmed execution", []int{2, 4}, false},
		{"portfolio still disagrees after execution", []int{5}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &delayedOrderStatusBroker{
				recoveringSubmissionBroker: &recoveringSubmissionBroker{
					identityBroker: identityBroker{t: t, path: path},
					account:        "selected", status: statusPartial, filled: 2,
				},
				portfolioQuantities: []int{0},
			}
			e := recoveryEngine(t, path, b, nil)
			if err := e.place(ctx, freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100}, time.Now()), nil); err != nil {
				t.Fatal(err)
			}
			b.stateErr = context.DeadlineExceeded
			b.portfolioQuantities = []int{4}
			if _, err := e.readReconciledAccount(ctx); !errors.Is(err, errPositionAwaitingOrderStatus) ||
				e.ledger["A"].qty != 2 || len(e.accountingIssues) != 0 {
				t.Fatalf("portfolio advance became a fill or a permanent incident: %v, holds=%v", err, e.accountingIssues)
			}
			e = recoveryEngine(t, path, b, nil)
			e.RestoreState()
			b.stateErr = nil
			fee := .4
			b.order.Status, b.order.FilledShares, b.order.Commission = statusCanceled, 4, &fee
			b.portfolioQuantities = tc.readings
			snapshot, err := e.readReconciledAccount(ctx)
			if (err != nil) != tc.disputed || e.requiresReconciliation() != tc.disputed ||
				e.ledger["A"].qty != 4 || e.ledger["A"].commission != fee || e.Reserved() != 0 || len(b.requests) != 1 {
				t.Fatalf("wrong result after exact state became available: err=%v snapshot=%+v holds=%v", err, snapshot, e.accountingIssues)
			}
			if !tc.disputed && snapshot.Positions[0].Qty != 4 {
				t.Fatalf("returned a stale account snapshot: %+v", snapshot)
			}
		})
	}
}

func TestPositionObservationCanConfirmExecutionBetweenOrderAndPortfolioReads(t *testing.T) {
	one := .4
	account := func(qty int, average float64) broker.AccountSnapshot {
		cash := 10000 - float64(qty)*(average+.1)
		return broker.AccountSnapshot{AccountID: "selected", Valuation: "broker_market",
			Equity: cash + float64(qty)*average, Cash: cash, AvailableCash: cash,
			Positions: []broker.Position{{Ticker: "A", Qty: qty, AvgPrice: average}}}
	}
	for _, tc := range []struct {
		name                        string
		firstPosition, nextPosition int
		brokerFilled, wantReads     int
		wantHold                    bool
	}{
		{"confirmed partial", 7, 7, 7, 2, false},
		{"another execution before repeat", 7, 8, 8, 2, false},
		{"no order proof", 7, 4, 4, 1, true},
		{"more shares than submitted", 11, 7, 7, 1, true},
		{"second portfolio still differs", 7, 8, 7, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			two := float64(tc.brokerFilled) / 10
			b := &sequencedPositionBroker{cancelStateBroker: cancelStateBroker{state: &broker.OrderState{
				Status: statusPartial, FilledShares: 4, Price: 100, Commission: &one}},
				first: account(tc.firstPosition, 100), next: account(tc.nextPosition, 100),
				nextState: &broker.OrderState{Status: statusPartial, FilledShares: tc.brokerFilled, Price: 100, Commission: &two}}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, b, nil)
			addWorking(e, "entry", "A", true, 10, 100)
			snapshot, err := e.readReconciledAccount(context.Background())
			if (err != nil) != tc.wantHold || b.reads != tc.wantReads || e.uncertainTickers["A"] != tc.wantHold {
				t.Fatalf("snapshot did not resolve consistently: err=%v reads=%d uncertain=%v", err, b.reads, e.uncertainTickers["A"])
			}
			if tc.wantHold {
				return
			}
			if got := e.ledger["A"]; got.qty != tc.brokerFilled || math.Abs(got.commission-two) > 1e-9 || snapshot.Positions[0].Qty != tc.brokerFilled {
				t.Fatalf("wrong attributed fill or account: %+v %+v", got, snapshot)
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if _, err := r.readReconciledAccount(context.Background()); err != nil || r.ledger["A"].qty != tc.brokerFilled || r.uncertainTickers["A"] {
				t.Fatalf("repeat after restart did not preserve the confirmed quantity: %v", err)
			}
		})
	}
}

func TestPositionObservationRetriesSnapshotBehindConfirmedPartialBuy(t *testing.T) {
	account := func(quantity int, average float64) broker.AccountSnapshot {
		cash := 10000 - float64(quantity)*(average+.1)
		return broker.AccountSnapshot{AccountID: "selected", Valuation: "broker_market", Cash: cash,
			AvailableCash: cash, Equity: cash + float64(quantity)*average,
			Positions: []broker.Position{{Ticker: "A", Qty: quantity, AvgPrice: average}}}
	}
	for _, tc := range []struct {
		name               string
		firstAvg           float64
		nextQty, wantReads int
		wantHold           bool
	}{
		{"portfolio catches up", 100, 7, 2, false},
		{"portfolio still lagging", 100, 4, 2, true},
		{"unexplained basis", 101, 7, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initialFee, partialFee := .4, .7
			previous := &broker.OrderState{Status: statusPartial, FilledShares: 4, Price: 100, Commission: &initialFee}
			latest := &broker.OrderState{Status: statusPartial, FilledShares: 7, Price: 100, Commission: &partialFee}
			b := &sequencedPositionBroker{cancelStateBroker: cancelStateBroker{state: previous},
				first: account(4, tc.firstAvg), next: account(tc.nextQty, 100), nextState: latest}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, b, nil)
			addWorking(e, "entry", "A", true, 10, 100)
			ctx := context.Background()
			e.refreshWorking(ctx)
			b.state = latest
			snapshot, err := e.readReconciledAccount(ctx)
			if (err != nil) != tc.wantHold || b.reads != tc.wantReads || e.uncertainTickers["A"] != tc.wantHold {
				t.Fatalf("unexpected hold with a lagging portfolio: err=%v reads=%d hold=%t", err, b.reads, e.uncertainTickers["A"])
			}
			if got := e.ledger["A"]; got.qty != 7 || math.Abs(got.commission-partialFee) > 1e-9 || e.pending[0].Filled != 7 {
				t.Fatalf("account read changed or double-counted the partial fill: %+v", got)
			}
			if !tc.wantHold && snapshot.Positions[0].Qty != 7 {
				t.Fatalf("used stale account after the retry: %+v", snapshot)
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if r.ledger["A"].qty != 7 || r.uncertainTickers["A"] != tc.wantHold {
				t.Fatal("restart changed the confirmed fill or the durable hold")
			}
		})
	}
}

func TestPositionObservationCanConfirmFinalSaleBetweenReads(t *testing.T) {
	store, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	entryFee, partialFee, exitFee := 1.0, .6, 2.0
	b := &sequencedPositionBroker{cancelStateBroker: cancelStateBroker{state: &broker.OrderState{
		Status: statusFilled, FilledShares: 10, Price: 100, Commission: &entryFee}}}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, store)
	ctx := context.Background()
	addWorking(e, "entry", "A", true, 10, 100)
	e.refreshWorking(ctx)
	b.state = &broker.OrderState{Status: statusPartial, FilledShares: 3, Price: 110, Commission: &partialFee}
	b.nextState = &broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 110, Commission: &exitFee}
	b.first = broker.AccountSnapshot{AccountID: "selected", Valuation: "broker_market",
		Equity: 10097, Cash: 10097, AvailableCash: 10097}
	b.next = b.first
	addWorking(e, "exit", "A", false, 10, 110)
	snapshot, err := e.readReconciledAccount(ctx)
	if err != nil || b.reads != 2 || snapshot.Cash != 10097 || len(snapshot.Positions) != 0 ||
		e.ledger["A"].qty != 0 || e.uncertainTickers["A"] {
		t.Fatalf("closing portfolio did not reconcile: %+v %v", snapshot, err)
	}
	r := recoveryEngine(t, path, b, store)
	r.RestoreState()
	if _, err := r.readReconciledAccount(ctx); err != nil || r.ledger["A"].qty != 0 {
		t.Fatalf("closing accounting did not survive restart: %v", err)
	}
	closed, err := store.All()
	if err != nil || len(closed) != 1 || closed[0].PnL != 97 || closed[0].Commission != 3 || closed[0].AccountingIssue != "" {
		t.Fatalf("closing accounting duplicated executions or lost fees: %+v %v", closed, err)
	}
}

func TestPositionObservationRetriesSnapshotBehindConfirmedFinalSale(t *testing.T) {
	store, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	entryFee, exitFee := 1.0, 2.0
	entry := &broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 100, Commission: &entryFee}
	exit := &broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 110, Commission: &exitFee}
	b := &sequencedPositionBroker{cancelStateBroker: cancelStateBroker{state: entry}, nextState: exit,
		first: broker.AccountSnapshot{AccountID: "selected", Valuation: "broker_market", Equity: 9999,
			Cash: 8999, AvailableCash: 8999, Positions: []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}},
		next: broker.AccountSnapshot{AccountID: "selected", Valuation: "broker_market", Equity: 10097, Cash: 10097, AvailableCash: 10097}}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, store)
	ctx := context.Background()
	addWorking(e, "entry", "A", true, 10, 100)
	e.refreshWorking(ctx)
	b.state = exit
	addWorking(e, "exit", "A", false, 10, 110)
	snapshot, err := e.readReconciledAccount(ctx)
	if err != nil || b.reads != 2 || snapshot.Cash != 10097 || e.ledger["A"].qty != 0 || e.uncertainTickers["A"] {
		t.Fatalf("confirmed sale blocked by the previous portfolio: %+v %v", snapshot, err)
	}
	r := recoveryEngine(t, path, b, store)
	r.RestoreState()
	if _, err := r.readReconciledAccount(ctx); err != nil || r.ledger["A"].qty != 0 {
		t.Fatalf("closed position returned after restart: %v", err)
	}
	closed, err := store.All()
	if err != nil || len(closed) != 1 || closed[0].PnL != 97 || closed[0].Commission != 3 || closed[0].AccountingIssue != "" {
		t.Fatalf("closing economics did not reconcile: %+v %v", closed, err)
	}
}

func TestPositionObservationReadSerializesWithOrderSubmission(t *testing.T) {
	b := &positionSnapshotBroker{entered: make(chan struct{}), resume: make(chan struct{}), snapshot: broker.AccountSnapshot{Positions: []broker.Position{{Ticker: "A", Qty: 12, AvgPrice: 100}}}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var once sync.Once
	release := func() { once.Do(func() { close(b.resume) }) }
	defer release()
	done := make(chan error, 1)
	go func() { _, err := e.readReconciledAccount(ctx); done <- err }()
	select {
	case <-b.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("snapshot read not reached")
	}
	if e.orderMu.TryLock() {
		e.orderMu.Unlock()
		t.Fatal("local order can race account observation")
	}
	cancel()
	release()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("snapshot read did not finish")
	}
	if e.ledger["A"].qty != 10 {
		t.Fatal("canceled observation modified ledger")
	}
}

func TestPositionObservationCycleStopsOnUnmatchedRemoteFill(t *testing.T) {
	b := &positionSnapshotBroker{cancelStateBroker: cancelStateBroker{state: &broker.OrderState{Status: statusPartial, FilledShares: 4, Price: 100}}, snapshot: broker.AccountSnapshot{Equity: 10000, Cash: 9300, AvailableCash: 9300, Positions: []broker.Position{{Ticker: "A", Qty: 7, AvgPrice: 100}}}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	addWorking(e, "entry", "A", true, 10, 100)
	e.pending[0].EntryDecision = freshnessAction(t, Action{Ticker: "A", IsBuy: true}, time.Now()).EntryDecision
	e.Cycle(context.Background(), &exitContinuationSource{price: 100}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if e.ledger["A"].qty != 4 || !e.uncertainTickers["A"] || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("cycle acted on unmatched position state")
	}
}

func TestPositionObservationWholeSnapshotDoesNotImportAroundMismatch(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	if err := e.reconcile([]broker.Position{{Ticker: "B", Qty: 5, AvgPrice: 200}, {Ticker: "A", Qty: 11, AvgPrice: 100}}); err == nil {
		t.Fatal("mismatched snapshot accepted")
	}
	if len(e.ledger) != 1 || e.ledger["A"].qty != 10 {
		t.Fatal("partial import changed the ledger")
	}
}

func TestPositionObservationImportRequiresDurableEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	// A directory at the journal path makes the append fail without chmod or
	// dependence on whether the test process has elevated filesystem privileges.
	if err := os.Mkdir(path+".position-observations.jsonl", 0700); err != nil {
		t.Fatal(err)
	}
	if err := e.reconcile([]broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}, {Ticker: "B", Qty: 5, AvgPrice: 200}}); err == nil {
		t.Fatal("external holdings imported without durable observation")
	}
	if len(e.ledger) != 0 || !e.uncertainTickers["*"] {
		t.Fatal("failed evidence write permitted partial import")
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if !r.uncertainTickers["*"] || len(r.ledger) != 0 {
		t.Fatal("restart forgot incomplete import")
	}
}
