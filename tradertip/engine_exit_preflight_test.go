package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"tradertip/internal/broker"
)

type exitPreflightBroker struct {
	*snapshotBroker
	workingErr     error
	positionsErr   error
	workingReads   int
	positionReads  int
	onCancel       func(string)
	onWorkingRead  func()
	onPositionRead func()
	lastSellShares int
}

func (b *exitPreflightBroker) WorkingOrders() ([]broker.Order, error) {
	b.workingReads++
	if b.onWorkingRead != nil {
		b.onWorkingRead()
	}
	return b.working, b.workingErr
}
func (b *exitPreflightBroker) Positions() ([]broker.Position, error) {
	b.positionReads++
	if b.onPositionRead != nil {
		b.onPositionRead()
	}
	return b.positions, b.positionsErr
}
func (b *exitPreflightBroker) CancelOrder(id string) error {
	b.cancels++
	if b.onCancel != nil {
		b.onCancel(id)
	}
	for i, o := range b.working {
		if o.ID == id {
			b.working = append(b.working[:i], b.working[i+1:]...)
			break
		}
	}
	return nil
}

func (b *exitPreflightBroker) Sell(ticker string, shares int, price float64) (*broker.Order, error) {
	b.lastSellShares = shares
	return b.fakeBroker.Sell(ticker, shares, price)
}

func exitPreflightFixture(t *testing.T) (*Engine, *exitPreflightBroker, string) {
	t.Helper()
	b := &exitPreflightBroker{snapshotBroker: validSnapshotBroker()}
	b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.prevPrice["A"] = 100
	e.saveState()
	return e, b, path
}

func TestExitPreflightExternalOrderBlocksLimitAndMarketReduction(t *testing.T) {
	for _, price := range []float64{0, 100} {
		t.Run(map[bool]string{true: "market", false: "limit"}[price == 0], func(t *testing.T) {
			e, b, path := exitPreflightFixture(t)
			b.working = []broker.Order{{ID: "external", Ticker: "A", Shares: 10, Price: 110, Status: broker.StatusWorking}}
			if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: price}, nil); err == nil || b.sells != 0 {
				t.Fatal("duplicate exit sent despite external working sale")
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if r.checkAccountingOrder(Action{Ticker: "A", Shares: 10, Price: 100}) == nil {
				t.Fatal("restart forgot unresolved external order")
			}
		})
	}
}

func TestExitPreflightOrderOutageKeepsExistingProtection(t *testing.T) {
	e, b, path := exitPreflightFixture(t)
	b.workingErr = errors.New("orders offline")
	addWorking(e, "protect", "A", false, 10, 110)
	e.pending[0].Protect = true
	e.pending[0].ExecutionType = "limit"
	e.saveState()
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10}, nil); err == nil || b.sells != 0 || b.cancels != 0 {
		t.Fatalf("unverified order set canceled protection or sent another sale: %v sells=%d cancels=%d", err, b.sells, b.cancels)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if len(r.pending) != 1 || r.checkAccountingOrder(Action{Ticker: "A", Shares: 10, Price: 100}) == nil {
		t.Fatal("restart lost protection or uncertainty")
	}
}

func TestExitPreflightKnownOrdersReserveRemainingReduction(t *testing.T) {
	e, b, _ := exitPreflightFixture(t)
	addWorking(e, "existing", "A", false, 4, 110)
	e.pending[0].ExecutionType = "limit"
	b.working = []broker.Order{{ID: "bx-existing", Ticker: "A", Shares: 4, Price: 110, Status: broker.StatusWorking}}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 7, Price: 100}, nil); err == nil || b.sells != 0 {
		t.Fatal("7 new plus 4 working shares exceed position of 10")
	}
}

func TestExitPreflightRejectsDuplicatePositionRows(t *testing.T) {
	e, b, _ := exitPreflightFixture(t)
	b.positions = append(b.positions, b.positions[0])
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 100}, nil); err == nil || b.sells != 0 {
		t.Fatal("ambiguous position list allowed sale")
	}
}

func TestExitPreflightVerifiedExitSurvivesCashOutage(t *testing.T) {
	e, b, _ := exitPreflightFixture(t)
	b.snapshotErr = errors.New("cash offline")
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 100}, nil); err != nil || b.sells != 1 || b.workingReads != 2 {
		t.Fatalf("verified reduction blocked by cash outage: %v", err)
	}
}

func TestExitPreflightOtherInstrumentDoesNotReserveTargetPosition(t *testing.T) {
	e, b, _ := exitPreflightFixture(t)
	b.working = []broker.Order{{ID: "external-B", Ticker: "B", Shares: 10, Price: 100, Status: broker.StatusWorking}}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 100}, nil); err != nil || b.sells != 1 {
		t.Fatalf("unrelated valid order blocked verified reduction: %v", err)
	}
}

func TestExitPreflightAllowsKnownUncommittedResidual(t *testing.T) {
	e, b, _ := exitPreflightFixture(t)
	addWorking(e, "existing", "A", false, 4, 110)
	e.pending[0].ExecutionType = "limit"
	b.working = []broker.Order{{ID: "bx-existing", Ticker: "A", Shares: 4, Price: 110, Status: broker.StatusWorking}}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 6, Price: 100}, nil); err != nil || b.sells != 1 || b.lastSellShares != 6 {
		t.Fatalf("verified residual rejected: %v", err)
	}
}

func TestExitPreflightShortCoverReservesExistingBuyRemainder(t *testing.T) {
	e, b, _ := exitPreflightFixture(t)
	e.ledger["A"] = &ledgerPos{qty: -10, opened: 10, avg: 100}
	b.positions[0].Qty = -10
	addWorking(e, "cover", "A", true, 4, 100)
	e.pending[0].ExecutionType = "limit"
	b.working = []broker.Order{{ID: "bx-cover", Ticker: "A", IsBuy: true, Shares: 4, Price: 100, Status: broker.StatusWorking}}
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Cover: true, Shares: 6, Price: 100}, nil); err != nil || b.buys != 1 {
		t.Fatalf("existing short cover rejected: %v", err)
	}
	if e.ledger["A"].qty != -4 {
		t.Fatal("cover changed into a new long")
	}
}

func TestExitPreflightRejectsMalformedWholeOrderList(t *testing.T) {
	for _, kind := range []string{"duplicate", "unknown status", "missing ID", "partial without fill"} {
		t.Run(kind, func(t *testing.T) {
			e, b, _ := exitPreflightFixture(t)
			o := broker.Order{ID: "other", Ticker: "B", Shares: 10, Price: 100, Status: broker.StatusWorking}
			b.working = []broker.Order{o}
			switch kind {
			case "duplicate":
				b.working = append(b.working, o)
			case "unknown status":
				b.working[0].Status = "future-status"
			case "missing ID":
				b.working[0].ID = ""
			case "partial without fill":
				b.working[0].Status = broker.StatusPartial
			}
			if err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 100}, nil); err == nil || b.sells+b.cancels != 0 {
				t.Fatal("invalid list admitted a new reduction")
			}
		})
	}
}

type detailedExitPreflightBroker struct {
	*exitPreflightBroker
	final    broker.OrderState
	finalErr error
}

func (b *detailedExitPreflightBroker) OrderState(string) (*broker.OrderState, error) {
	if b.finalErr != nil {
		return nil, b.finalErr
	}
	s := b.final
	return &s, nil
}

func TestExitPreflightCancelAccountsLateFillBeforeReplacement(t *testing.T) {
	e, base, _ := exitPreflightFixture(t)
	b := &detailedExitPreflightBroker{exitPreflightBroker: base, final: broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: 110}}
	e.br = b
	addWorking(e, "protect", "A", false, 10, 110)
	e.pending[0].Protect = true
	e.pending[0].ExecutionType = "limit"
	b.working = []broker.Order{{ID: "bx-protect", Ticker: "A", Shares: 10, FilledShares: 3, FilledPrice: 110, Price: 110, Status: broker.StatusPartial}}
	b.onCancel = func(string) { b.positions[0].Qty = 7 }
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10}, nil); err != nil {
		t.Fatal(err)
	}
	if b.sells != 1 || b.cancels != 1 || b.lastSellShares != 7 || e.ledger["A"].qty != 0 {
		t.Fatalf("late fill not deducted: sells=%d cancels=%d qty=%d", b.sells, b.cancels, b.lastSellShares)
	}
}

func TestExitPreflightPortfolioLagAfterCancellationFill(t *testing.T) {
	for _, tc := range []struct {
		name         string
		firstQty     int
		firstAvg     float64
		secondQty    int
		secondAvg    float64
		external     bool
		wantReads    int
		wantComplete bool
	}{
		{name: "one stale snapshot", firstQty: 10, firstAvg: 100, secondQty: 7, secondAvg: 100, wantReads: 2, wantComplete: true},
		{name: "persistent lag", firstQty: 10, firstAvg: 100, secondQty: 10, secondAvg: 100, wantReads: 2},
		{name: "unexplained quantity", firstQty: 8, firstAvg: 100, wantReads: 1},
		{name: "unexplained average", firstQty: 10, firstAvg: 101, wantReads: 1},
		{name: "second read contradicts ledger average", firstQty: 10, firstAvg: 100, secondQty: 7, secondAvg: 101, wantReads: 2},
		{name: "external order during retry", firstQty: 10, firstAvg: 100, secondQty: 7, secondAvg: 100, external: true, wantReads: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, base, path := exitPreflightFixture(t)
			fee := .5
			b := &detailedExitPreflightBroker{exitPreflightBroker: base, final: broker.OrderState{
				Status: statusCanceled, FilledShares: 3, Price: 110, Commission: &fee,
			}}
			b.reportedCommission = &fee
			e.br = b
			addWorking(e, "protect", "A", false, 10, 110)
			e.pending[0].Protect, e.pending[0].ExecutionType = true, "limit"
			b.working = []broker.Order{{ID: "bx-protect", Ticker: "A", Shares: 10, Price: 110, Status: broker.StatusWorking}}
			b.onPositionRead = func() {
				p := broker.Position{Ticker: "A", Qty: tc.firstQty, AvgPrice: tc.firstAvg}
				if b.positionReads > 1 {
					p.Qty, p.AvgPrice = tc.secondQty, tc.secondAvg
					if tc.external {
						b.working = []broker.Order{{ID: "external", Ticker: "A", Shares: 7, Price: 111, Status: broker.StatusWorking}}
					}
				}
				b.positions = []broker.Position{p}
			}
			ctx := context.Background()
			err := e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10, Reason: "stop"})
			if b.positionReads != tc.wantReads || b.cancels != 1 {
				t.Fatalf("reads=%d cancellations=%d sells=%d: %v", b.positionReads, b.cancels, b.sells, err)
			}
			if !tc.wantComplete {
				if err == nil || b.sells != 0 || e.heldShares("A") != 7 || !e.requiresReconciliation() {
					t.Fatalf("a contradictory position must block a replacement: held=%d sells=%d err=%v", e.heldShares("A"), b.sells, err)
				}
				return
			}
			if err != nil || b.sells != 1 || b.lastSellShares != 7 || e.heldShares("A") != 0 || e.requiresReconciliation() {
				t.Fatalf("replacement should close just the proven remainder: held=%d sells=%d last=%d err=%v", e.heldShares("A"), b.sells, b.lastSellShares, err)
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if r.heldShares("A") != 0 || len(r.ExitContinuations()) != 0 || r.requiresReconciliation() {
				t.Fatal("restart restored a completed exit as active or unverified")
			}
			j, err := readOrderFillJournal(ctx, path+".fills.jsonl")
			protect, residual := j.Orders["bx-protect"], j.Orders["s1"]
			if err != nil || len(j.Orders) != 2 || protect.CumulativeShares != 3 || residual.CumulativeShares != 7 ||
				protect.RecordedDeltas != 1 || residual.RecordedDeltas != 1 || !protect.FeesConfirmed || !residual.FeesConfirmed ||
				protect.CumulativeCommission != fee || residual.CumulativeCommission != fee {
				t.Fatalf("fill accounting differed after restart: %+v, %v", j.Orders, err)
			}
		})
	}
}

func TestExitPreflightAccountsForUnlistedTerminalProtection(t *testing.T) {
	e, base, path := exitPreflightFixture(t)
	fee := 0.5
	b := &detailedExitPreflightBroker{exitPreflightBroker: base, final: broker.OrderState{
		Status: statusCanceled, FilledShares: 3, Price: 110, Commission: &fee,
	}}
	b.reportedCommission = &fee
	e.br = b
	addWorking(e, "protect", "A", false, 10, 110)
	e.pending[0].Protect = true
	e.pending[0].ExecutionType = "limit"
	b.positions[0].Qty = 7
	ctx := context.Background()
	err := e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10, Reason: "stop"})
	if !errors.Is(err, errReductionOrderSettled) || cycleExecutionFailure(err, "") != "reduce_order_settled" {
		t.Fatalf("the exit should be recalculated from the updated order and position: %v", err)
	}
	exits := e.ExitContinuations()
	if e.requiresReconciliation() || len(exits) != 1 || exits[0].Remaining != 7 || exits[0].Suspended ||
		e.heldShares("A") != 7 || b.sells != 0 || b.cancels != 0 {
		t.Fatalf("broker-confirmed protection was not reconciled before the next sale: %+v, held=%d", exits, e.heldShares("A"))
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	actions := r.exitContinuationActions(nil, map[string]int{"A": 7})
	if len(actions) != 1 || actions[0].ExitIntentID != exits[0].ID || actions[0].Shares != 7 {
		t.Fatalf("restart did not restore the exact residual exit: %+v", actions)
	}
	r.prevPrice["A"] = 100
	if err := r.placeAutomatic(ctx, actions[0]); err != nil {
		t.Fatal(err)
	}
	if b.sells != 1 || b.lastSellShares != 7 || b.cancels != 0 || r.heldShares("A") != 0 || len(r.ExitContinuations()) != 0 {
		t.Fatal("automatic exit failed to close the exact remainder once")
	}
	journal, err := readOrderFillJournal(ctx, path+".fills.jsonl")
	protect, residual := journal.Orders["bx-protect"], journal.Orders["s1"]
	if err != nil || len(journal.Orders) != 2 || protect.CumulativeShares != 3 || residual.CumulativeShares != 7 ||
		protect.RecordedDeltas != 1 || residual.RecordedDeltas != 1 || !protect.FeesConfirmed || !residual.FeesConfirmed ||
		protect.CumulativeCommission != fee || residual.CumulativeCommission != fee {
		t.Fatalf("saved fills or commissions differ after restart: %+v, %v", journal.Orders, err)
	}
}

func TestExitPreflightReconcilesListedPartialBeforeRetry(t *testing.T) {
	e, base, path := exitPreflightFixture(t)
	fee := 0.5
	b := &detailedExitPreflightBroker{exitPreflightBroker: base, final: broker.OrderState{
		Status: statusPartial, FilledShares: 3, Price: 105, Commission: &fee,
	}}
	b.reportedCommission = &fee
	e.br = b
	addWorking(e, "working-exit", "A", false, 4, 100)
	e.pending[0].ExecutionType = "market"
	b.working = []broker.Order{{ID: "bx-working-exit", Ticker: "A", Shares: 4, Status: broker.StatusWorking}}
	b.onWorkingRead = func() {
		if b.workingReads == 2 {
			b.working[0].Status, b.working[0].FilledShares, b.working[0].FilledPrice = broker.StatusPartial, 3, 105
			b.positions[0].Qty = 7
		}
	}
	ctx := context.Background()
	err := e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10, Reason: "stop"})
	if !errors.Is(err, errReductionOrderSettled) || e.requiresReconciliation() || e.heldShares("A") != 7 ||
		b.sells != 0 || b.cancels != 0 || len(e.pending) != 1 || e.pending[0].Filled != 3 || e.pending[0].Status != statusPartial {
		t.Fatalf("verified partial fill was not reconciled before the new request: %v, held=%d, pending=%+v, sells=%d",
			err, e.heldShares("A"), e.pending, b.sells)
	}
	intent := e.ExitContinuations()
	if len(intent) != 1 || intent[0].Suspended || intent[0].Remaining != 7 {
		t.Fatalf("partial fill changed the exit obligation incorrectly: %+v", intent)
	}

	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	actions := r.exitContinuationActions(nil, map[string]int{"A": 7})
	if len(actions) != 1 || actions[0].ExitIntentID != intent[0].ID || actions[0].Shares != 7 || r.requiresReconciliation() {
		t.Fatalf("restart lost the original exit obligation: %+v", actions)
	}
	b.onWorkingRead = nil
	b.working, b.final.Status = nil, statusCanceled
	if err := r.placeAutomatic(ctx, actions[0]); !errors.Is(err, errReductionOrderSettled) ||
		r.heldShares("A") != 7 || b.sells != 0 || b.cancels != 0 {
		t.Fatalf("cancellation caused an extra fill or request: %v", err)
	}
	r.prevPrice["A"] = 100
	if err := r.placeAutomatic(ctx, actions[0]); err != nil {
		t.Fatal(err)
	}
	if b.sells != 1 || b.lastSellShares != 7 || r.heldShares("A") != 0 || len(r.ExitContinuations()) != 0 {
		t.Fatal("automatic exit did not close the exact remaining quantity")
	}
	journal, err := readOrderFillJournal(ctx, path+".fills.jsonl")
	partial, residual := journal.Orders["bx-working-exit"], journal.Orders["s1"]
	if err != nil || len(journal.Orders) != 2 || partial.CumulativeShares != 3 || residual.CumulativeShares != 7 ||
		partial.RecordedDeltas != 1 || residual.RecordedDeltas != 1 || !partial.FeesConfirmed || !residual.FeesConfirmed ||
		partial.CumulativeCommission != fee || residual.CumulativeCommission != fee {
		t.Fatalf("fill or fee was missed or duplicated: %+v, %v", journal.Orders, err)
	}
}

func TestExitPreflightRequiresAddressedEvidenceForListedProgress(t *testing.T) {
	for _, tc := range []struct {
		name       string
		readErr    error
		restricted bool
	}{
		{name: "addressed fill behind the active list", restricted: true},
		{name: "temporary lookup failure", readErr: status.Error(codes.Unavailable, "lookup unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, base, path := exitPreflightFixture(t)
			b := &detailedExitPreflightBroker{exitPreflightBroker: base,
				final: broker.OrderState{Status: statusPartial, FilledShares: 2, Price: 105}, finalErr: tc.readErr}
			e.br = b
			addWorking(e, "working-exit", "A", false, 4, 100)
			e.pending[0].ExecutionType = "market"
			b.working = []broker.Order{{ID: "bx-working-exit", Ticker: "A", Shares: 4,
				Status: broker.StatusPartial, FilledShares: 3, FilledPrice: 105}}
			ctx := context.Background()
			err := e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10, Reason: "stop"})
			if err == nil || errors.Is(err, errReductionReadUnavailable) != (tc.readErr != nil) ||
				e.heldShares("A") != 10 || e.pending[0].Filled != 0 || b.sells != 0 || b.cancels != 0 {
				t.Fatalf("unconfirmed partial execution was acted upon: %v, held=%d, sells=%d", err, e.heldShares("A"), b.sells)
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			intents := r.ExitContinuations()
			if len(intents) != 1 || intents[0].Suspended != tc.restricted || r.requiresReconciliation() != tc.restricted {
				t.Fatalf("restart lost the appropriate reconciliation state: %+v", intents)
			}
		})
	}
}

func TestExitPreflightDistinguishesUnlistedOrderEvidence(t *testing.T) {
	zero := 0.0
	for _, tc := range []struct {
		name       string
		final      broker.OrderState
		readErr    error
		wantErr    error
		held       int
		restricted bool
	}{
		{name: "full execution", final: broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 110, Commission: &zero},
			wantErr: errReductionOrderSettled, held: 0},
		{name: "full execution with fee outstanding", final: broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 110},
			wantErr: errReductionOrderSettled, held: 0, restricted: true},
		{name: "temporary read failure", readErr: status.Error(codes.Unavailable, "temporarily unavailable"),
			wantErr: errReductionReadUnavailable, held: 10},
		{name: "missing by ID", readErr: status.Error(codes.NotFound, "order not found"),
			held: 10, restricted: true},
		{name: "contradictory active status", final: broker.OrderState{Status: statusWorking},
			held: 10, restricted: true},
		{name: "invalid limit execution", final: broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 109},
			held: 10, restricted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, base, _ := exitPreflightFixture(t)
			e.br = &detailedExitPreflightBroker{exitPreflightBroker: base, final: tc.final, finalErr: tc.readErr}
			addWorking(e, "protect", "A", false, 10, 110)
			e.pending[0].Protect = true
			e.pending[0].ExecutionType = "limit"
			err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10, Reason: "stop"})
			if err == nil || tc.wantErr != nil && !errors.Is(err, tc.wantErr) ||
				e.requiresReconciliation() != tc.restricted || e.heldShares("A") != tc.held || base.sells != 0 || base.cancels != 0 {
				t.Fatalf("unexpected preflight result: %v, hold=%v, held=%d, sells=%d, cancels=%d",
					err, e.requiresReconciliation(), e.heldShares("A"), base.sells, base.cancels)
			}
			exits := e.ExitContinuations()
			if tc.held == 0 && len(exits) != 0 || tc.held != 0 && (len(exits) != 1 || exits[0].Suspended != tc.restricted) {
				t.Fatalf("unexpected automatic exit after reconciliation: %+v", exits)
			}
		})
	}
}

type environmentExitPreflightBroker struct {
	*detailedExitPreflightBroker
	live bool
}

func (b *environmentExitPreflightBroker) Live() bool { return b.live }

func TestExitContinuationRecoversTemporaryBrokerPreflightAfterRestart(t *testing.T) {
	for _, tc := range []struct {
		name         string
		wantCanceled int
		unavailable  func(*exitPreflightBroker)
	}{
		{"initial working orders", 0, func(b *exitPreflightBroker) {
			b.workingErr = status.Error(codes.Unavailable, "order read interrupted")
		}},
		{"working orders after acknowledged cancellation", 1, func(b *exitPreflightBroker) {
			b.onWorkingRead = func() {
				if b.workingReads == 2 {
					b.workingErr = status.Error(codes.Unavailable, "order read interrupted")
				}
			}
		}},
		{"Sandbox 70001 before cancellation", 0, func(b *exitPreflightBroker) {
			b.workingErr = status.Error(codes.Internal, "70001")
		}},
		{"Sandbox 70001 after acknowledged cancellation", 1, func(b *exitPreflightBroker) {
			b.onWorkingRead = func() {
				if b.workingReads == 2 {
					b.workingErr = status.Error(codes.Internal, "70001")
				}
			}
		}},
		{"positions after acknowledged cancellation", 1, func(b *exitPreflightBroker) {
			b.positionsErr = status.Error(codes.DeadlineExceeded, "position read timed out")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, base, path := exitPreflightFixture(t)
			b := &detailedExitPreflightBroker{exitPreflightBroker: base, final: broker.OrderState{Status: statusCanceled}}
			adapter := &environmentExitPreflightBroker{detailedExitPreflightBroker: b}
			e.br = adapter
			addWorking(e, "protect", "A", false, 10, 110)
			e.pending[0].Protect = true
			e.pending[0].ExecutionType = "limit"
			b.working = []broker.Order{{ID: "bx-protect", Ticker: "A", Shares: 10, Price: 110, Status: broker.StatusWorking}}
			fee := 1.0
			b.reportedCommission = &fee
			tc.unavailable(base)
			ctx := context.Background()
			if err := e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10, Reason: "stop"}); !errors.Is(err, errReductionReadUnavailable) {
				t.Fatalf("incomplete broker preflight was not deferred: %v", err)
			}
			if b.sells != 0 || b.cancels != tc.wantCanceled || len(b.working) != 1-tc.wantCanceled {
				t.Fatalf("unexpected broker mutations during failed read: sells=%d cancels=%d working=%v", b.sells, b.cancels, b.working)
			}
			before := e.ExitContinuations()
			if len(before) != 1 || before[0].Suspended || e.requiresReconciliation() {
				t.Fatalf("temporary read suspended a verified position: %+v", before)
			}
			r := recoveryEngine(t, path, adapter, nil)
			r.RestoreState()
			actions := r.exitContinuationActions(nil, map[string]int{"A": 10})
			if len(actions) != 1 || actions[0].ExitIntentID != before[0].ID || r.requiresReconciliation() {
				t.Fatalf("restart did not restore the original automatic exit: %+v", actions)
			}
			b.workingErr, b.positionsErr, b.onWorkingRead = nil, nil, nil
			r.prevPrice["A"] = 100 // The legacy fixture uses the cycle's price to report its immediate fill.
			if err := r.placeAutomatic(ctx, actions[0]); err != nil {
				t.Fatal(err)
			}
			if b.sells != 1 || b.cancels != 1 || b.lastSellShares != 10 || r.ledger["A"].qty != 0 || len(r.ExitContinuations()) != 0 {
				t.Fatal("automatic exit did not finish exactly once after the broker recovered")
			}
			journal, err := readOrderFillJournal(ctx, path+".fills.jsonl")
			sale := journal.Orders["s1"]
			if err != nil || len(journal.Orders) != 1 || sale.CumulativeShares != 10 ||
				sale.RecordedDeltas != 1 || !sale.FeesConfirmed || sale.CumulativeCommission != fee {
				t.Fatalf("restored exit accounting differs: %+v, %v", journal.Orders, err)
			}
		})
	}
}

func TestExitContinuationRejectsUnverifiedBrokerReadAfterRestart(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		live bool
	}{
		{name: "permission failure", err: status.Error(codes.PermissionDenied, "account cannot be verified")},
		{name: "different Sandbox internal error", err: status.Error(codes.Internal, "different error")},
		{name: "live 70001", err: status.Error(codes.Internal, "70001"), live: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, b, path := exitPreflightFixture(t)
			adapter := &environmentExitPreflightBroker{
				detailedExitPreflightBroker: &detailedExitPreflightBroker{exitPreflightBroker: b},
				live:                        tc.live,
			}
			e.br = adapter
			b.workingErr = tc.err
			ctx := context.Background()
			if err := e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10}); err == nil || errors.Is(err, errReductionReadUnavailable) {
				t.Fatalf("unverified order list did not restrict the exit: %v", err)
			}
			r := recoveryEngine(t, path, adapter, nil)
			r.RestoreState()
			if exits := r.ExitContinuations(); len(exits) != 1 || !exits[0].Suspended || !r.requiresReconciliation() {
				t.Fatalf("restart lost the reconciliation requirement: %+v", exits)
			}
			b.workingErr = nil
			if err := r.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10}); err == nil || b.sells+b.cancels != 0 {
				t.Fatal("restart bypassed explicit reconciliation")
			}
		})
	}
}

func TestExitContinuationUnavailableSubmissionReplyStillRequiresReconciliation(t *testing.T) {
	attempts := 0
	b := &exitContinuationBroker{onSell: func() { attempts++ }, submitErr: &broker.UncertainExecutionError{
		RequestID: "unconfirmed-exit", Cause: status.Error(codes.Unavailable, "response lost after sending")}}
	e, path := continuationFixture(t, b)
	a := Action{Ticker: "A", Shares: 10}
	ctx := context.Background()
	var uncertain *broker.UncertainExecutionError
	if err := e.placeAutomatic(ctx, a); !errors.As(err, &uncertain) || attempts != 1 {
		t.Fatal("mutating failure treated as a retryable read", err, attempts)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if exits := r.ExitContinuations(); len(exits) != 1 || !exits[0].Suspended || !r.requiresReconciliation() {
		t.Fatalf("restart lost the unresolved submission: %+v", exits)
	}
	b.submitErr = nil
	if err := r.placeAutomatic(ctx, a); err == nil || attempts != 1 {
		t.Fatal("exit was sent again before its outcome was confirmed")
	}
}

type exitUnsentSubmissionBroker struct {
	*exitPreflightBroker
	refusal  error
	requests []broker.OrderRequest
	posted   int
}

func (b *exitUnsentSubmissionBroker) SelectedAccountID() string  { return b.snapshot.AccountID }
func (b *exitUnsentSubmissionBroker) MarketOrderSupported() bool { return true }

func (b *exitUnsentSubmissionBroker) SubmitOrder(request broker.OrderRequest) (*broker.Order, error) {
	return b.SubmitOrderContext(context.Background(), request)
}

func (b *exitUnsentSubmissionBroker) SubmitOrderContext(_ context.Context, request broker.OrderRequest) (*broker.Order, error) {
	b.requests = append(b.requests, request)
	if b.refusal != nil {
		return nil, b.refusal
	}
	b.posted++
	b.positions = nil
	fee := 1.0
	return &broker.Order{ID: "exit-filled", Ticker: request.Ticker, IsBuy: request.IsBuy,
		Shares: request.Shares, Price: request.Limit, FilledShares: request.Shares, FilledPrice: 99,
		Commission: &fee, Status: broker.StatusFilled}, nil
}

func TestExitContinuationResumesAfterProvenUnsentSubmission(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause error
		retry bool
	}{
		{"local deadline before PostOrder", context.DeadlineExceeded, true},
		{"instrument read unavailable before PostOrder", status.Error(codes.Unavailable, "instrument read timed out"), true},
		{"broker permission denied before PostOrder", status.Error(codes.PermissionDenied, "permission denied"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, base, path := exitPreflightFixture(t)
			b := &exitUnsentSubmissionBroker{exitPreflightBroker: base, refusal: &broker.UnsentSubmissionError{Cause: tc.cause}}
			e.br = b
			ctx := context.Background()
			err := e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10, Reason: "stop"})
			if err == nil || b.posted != 0 || len(b.requests) != 1 {
				t.Fatalf("expected one pre-dispatch refusal: %v, posted %d, requests %d", err, b.posted, len(b.requests))
			}
			if errors.Is(err, errReductionNotSent) != tc.retry || tc.retry &&
				(cycleExecutionFailure(err, "") != "reduce_not_sent" || executionFailureFrom(err).Code != "reduce_not_sent") {
				t.Fatalf("unexpected failure classification: %v", err)
			}
			exits := e.ExitContinuations()
			if len(exits) != 1 || exits[0].Suspended == tc.retry || e.requiresReconciliation() {
				t.Fatalf("the exit was incorrectly stopped or allowed after an unsent request: %+v", exits)
			}
			pending, err := readPendingSubmissions(path + ".submissions.jsonl")
			if err != nil || len(pending) != 0 {
				t.Fatalf("known-unsent request was left pending: %+v, %v", pending, err)
			}

			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			actions := r.exitContinuationActions(nil, map[string]int{"A": 10})
			if !tc.retry {
				if len(actions) != 0 {
					t.Fatalf("permanent refusal unexpectedly became actionable: %+v", actions)
				}
				return
			}
			if len(actions) != 1 || actions[0].ExitIntentID != exits[0].ID {
				t.Fatalf("restart did not restore the same exit: %+v", actions)
			}
			b.refusal = nil
			r.prevPrice["A"] = 100
			if err := r.placeAutomatic(ctx, actions[0]); err != nil {
				t.Fatal(err)
			}
			if b.posted != 1 || len(b.requests) != 2 || b.requests[1].RequestID == b.requests[0].RequestID ||
				r.heldShares("A") != 0 || len(r.ExitContinuations()) != 0 {
				t.Fatal("automatic exit did not finish exactly once with a fresh request")
			}
			journal, err := readOrderFillJournal(ctx, path+".fills.jsonl")
			sale := journal.Orders["exit-filled"]
			if err != nil || len(journal.Orders) != 1 || sale.RecordedDeltas != 1 ||
				sale.CumulativeShares != 10 || sale.CumulativeCommission != 1 || !sale.FeesConfirmed {
				t.Fatalf("sale or fee was lost or duplicated: %+v, %v", journal.Orders, err)
			}
		})
	}
}

func TestExitPreflightCanceledReadCannotRemoveProtection(t *testing.T) {
	e, b, _ := exitPreflightFixture(t)
	addWorking(e, "protect", "A", false, 10, 110)
	e.pending[0].Protect = true
	e.pending[0].ExecutionType = "limit"
	b.working = []broker.Order{{ID: "bx-protect", Ticker: "A", Shares: 10, Price: 110, Status: broker.StatusWorking}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.onWorkingRead = cancel
	err := e.place(ctx, Action{Ticker: "A", Shares: 10, Price: 100}, nil)
	if !errors.Is(err, context.Canceled) || b.cancels != 0 || b.sells != 0 {
		t.Fatalf("canceled preflight modified protection: %v cancels=%d sells=%d", err, b.cancels, b.sells)
	}
}

type marketExitPreflightBroker struct{ *exitPreflightBroker }

func (b *marketExitPreflightBroker) MarketOrderSupported() bool { return true }
func (b *marketExitPreflightBroker) Sell(ticker string, shares int, price float64) (*broker.Order, error) {
	b.sells++
	b.lastSellShares = shares
	if price != 0 {
		return nil, errors.New("expected actual market order")
	}
	return &broker.Order{ID: "new-market", Ticker: ticker, Shares: shares, Status: broker.StatusWorking}, nil
}

func TestExitAfterRestartPreservesBrokerMarketOrder(t *testing.T) {
	for _, tc := range []struct {
		name   string
		price  float64
		legacy bool
	}{
		{name: "new unpriced order"},
		{name: "indicative price equals take profit", price: 110},
		{name: "legacy checkpoint without order type", price: 110, legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, base, path := exitPreflightFixture(t)
			b := &marketExitPreflightBroker{base}
			b.working = []broker.Order{{
				ID: "bx-market", Ticker: "A", Shares: 4, Price: tc.price,
				Status: broker.StatusWorking, ExecutionType: broker.OrderTypeMarket,
			}}
			e.br = b
			if tc.legacy {
				addWorking(e, "market", "A", false, 4, tc.price)
				e.pending[0].Protect = true
				e.pending[0].Reason = "защитный тейк-профит (восстановлено после рестарта)"
				e.saveState()
			}
			ctx := context.Background()
			r := recoveryEngine(t, path, b, nil)
			r.cfg.ProtectTake, r.cfg.ProtectPct = true, 0.10
			r.RestoreState()
			if err := r.SyncWorking(ctx); err != nil {
				t.Fatal(err)
			}
			after := recoveryEngine(t, path, b, nil)
			after.RestoreState()
			orders := after.Orders()
			if len(orders) != 1 || orders[0].OrderID != "bx-market" ||
				orders[0].ExecutionType != broker.OrderTypeMarket || orders[0].Protect {
				t.Fatalf("working market order was not restored as such: %+v", orders)
			}
			after.prevPrice["A"] = 100
			if err := after.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10, Reason: "stop"}); err != nil {
				t.Fatal(err)
			}
			if b.cancels != 0 || b.sells != 1 || b.lastSellShares != 6 || after.heldShares("A") != 10 {
				t.Fatalf("wanted no cancellations and one sale of the six unreserved shares; got %d cancellations, %d sales of %d, holding %d",
					b.cancels, b.sells, b.lastSellShares, after.heldShares("A"))
			}
		})
	}
}

func TestConflictingBrokerWorkingOrderTypeRequiresReconciliation(t *testing.T) {
	for _, syncAtStartup := range []bool{true, false} {
		name := "before automatic exit"
		if syncAtStartup {
			name = "during startup sync"
		}
		t.Run(name, func(t *testing.T) {
			e, b, path := exitPreflightFixture(t)
			addWorking(e, "market", "A", false, 4, 100)
			e.pending[0].ExecutionType = broker.OrderTypeMarket
			e.saveState()
			b.working = []broker.Order{{
				ID: "bx-market", Ticker: "A", Shares: 4, Price: 100,
				Status: broker.StatusWorking, ExecutionType: broker.OrderTypeLimit,
			}}
			ctx := context.Background()
			var err error
			if syncAtStartup {
				err = e.SyncWorking(ctx)
			} else {
				err = e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 10, Reason: "stop"})
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if err == nil || !r.requiresReconciliation() || b.cancels != 0 || b.sells != 0 ||
				len(r.pending) != 1 || r.pending[0].ExecutionType != broker.OrderTypeMarket {
				t.Fatalf("contradictory order type changed the restored order or reached the broker: %v", err)
			}
		})
	}
}

func TestExitPreflightExistingMarketReservesResidualWithoutCancellation(t *testing.T) {
	e, base, _ := exitPreflightFixture(t)
	b := &marketExitPreflightBroker{base}
	e.br = b
	addWorking(e, "market", "A", false, 4, 100)
	e.pending[0].ExecutionType = "market"
	b.working = []broker.Order{{ID: "bx-market", Ticker: "A", Shares: 4, Price: 0, Status: broker.StatusWorking}}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10}, nil); err != nil {
		t.Fatal(err)
	}
	if b.sells != 1 || b.lastSellShares != 6 || b.cancels != 0 || e.ledger["A"].qty != 10 {
		t.Fatal("market residual canceled, duplicated or treated as already filled")
	}
	last := e.pending[len(e.pending)-1]
	if last.ExecutionType != "market" || last.Status != statusWorking || last.Shares != 6 {
		t.Fatalf("wrong residual market order: %+v", last)
	}
}
