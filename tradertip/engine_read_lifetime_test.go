package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type readLifetimeEngineBroker struct {
	*snapshotBroker
	blocked      string
	nativeReads  int
	blockedReads int
}

func (b *readLifetimeEngineBroker) block(ctx context.Context, phase string) error {
	b.nativeReads++
	if b.blocked == phase {
		b.blockedReads++
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}
func (b *readLifetimeEngineBroker) AccountSnapshotContext(ctx context.Context) (broker.AccountSnapshot, error) {
	if err := b.block(ctx, "snapshot"); err != nil {
		return broker.AccountSnapshot{}, err
	}
	return b.snapshotBroker.AccountSnapshot()
}
func (b *readLifetimeEngineBroker) PositionsContext(ctx context.Context) ([]broker.Position, error) {
	if err := b.block(ctx, "positions"); err != nil {
		return nil, err
	}
	return b.snapshotBroker.Positions()
}
func (b *readLifetimeEngineBroker) WorkingOrdersContext(ctx context.Context) ([]broker.Order, error) {
	if err := b.block(ctx, "orders"); err != nil {
		return nil, err
	}
	return b.snapshotBroker.WorkingOrders()
}
func (b *readLifetimeEngineBroker) QuoteContext(ctx context.Context, ticker string) (broker.Quote, error) {
	if err := b.block(ctx, "quote"); err != nil {
		return broker.Quote{}, err
	}
	return b.snapshotBroker.Quote(ticker)
}

func TestSDKReadLifetimeEngineEntryPreflightUsesCallerContext(t *testing.T) {
	for _, phase := range []string{"snapshot", "orders", "quote"} {
		t.Run(phase, func(t *testing.T) {
			b := &readLifetimeEngineBroker{snapshotBroker: validSnapshotBroker(), blocked: phase}
			e := recoveryEngine(t, "", b, nil)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
			defer cancel()
			started := time.Now()
			_, err := e.checkBrokerAccountEvidenceContext(ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, false, positionObservationBasis{})
			if err == nil || b.blockedReads != 1 || time.Since(started) > time.Second || b.buys+b.sells != 0 {
				t.Fatal("preflight bypassed native cancellation", err)
			}
		})
	}
}

func TestSDKReadLifetimeEngineReconciliationAndReductionUseCallerContext(t *testing.T) {
	for _, phase := range []string{"reconcile", "exit-orders", "exit-positions", "sync"} {
		t.Run(phase, func(t *testing.T) {
			b := &readLifetimeEngineBroker{snapshotBroker: validSnapshotBroker()}
			e := recoveryEngine(t, "", b, nil)
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
			defer cancel()
			var err error
			switch phase {
			case "reconcile":
				b.blocked = "snapshot"
				_, err = e.readReconciledAccount(ctx)
			case "exit-orders":
				b.blocked = "orders"
				err = e.checkBrokerReductionContext(ctx, Action{Ticker: "A", Shares: 1}, 10, positionObservationBasis{})
			case "exit-positions":
				b.blocked = "positions"
				err = e.checkBrokerReductionContext(ctx, Action{Ticker: "A", Shares: 1}, 10, positionObservationBasis{})
			case "sync":
				b.blocked = "orders"
				err = e.SyncWorking(ctx)
			}
			if err == nil || b.nativeReads == 0 || b.buys+b.sells+b.cancels != 0 || e.ledger["A"].qty != 10 {
				t.Fatal("read cancellation changed holdings or reached mutation", err)
			}
		})
	}
}

func TestSDKReadLifetimeWebAccountReadsUseRequestContext(t *testing.T) {
	for _, route := range []string{"broker", "portfolio", "market"} {
		t.Run(route, func(t *testing.T) {
			b := &readLifetimeEngineBroker{snapshotBroker: validSnapshotBroker(), blocked: "snapshot"}
			d := &dashboard{br: b}
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
			defer cancel()
			r := httptest.NewRequest(http.MethodGet, "/api/"+route, nil).WithContext(ctx)
			w := httptest.NewRecorder()
			started := time.Now()
			switch route {
			case "broker":
				d.apiBrokerStatusHandler(w, r)
			case "portfolio":
				d.apiPortfolioHandler(w, r)
			case "market":
				d.apiMarketHandler(w, r)
			}
			if b.nativeReads != 1 || time.Since(started) > time.Second || b.buys+b.sells != 0 {
				t.Fatal("HTTP request lost native read context")
			}
			if route != "market" && w.Code != 503 {
				t.Fatal("cancelled account observation published as success", w.Code)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := &readLifetimeEngineBroker{snapshotBroker: validSnapshotBroker()}
	if _, err := broker.ReadAccountSnapshotContext(ctx, b); !errors.Is(err, context.Canceled) || b.nativeReads != 0 {
		t.Fatal("pre-cancelled observation reached broker")
	}
}
