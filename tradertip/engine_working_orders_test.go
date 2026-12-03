package main

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

type workingSnapshotBroker struct {
	*snapshotBroker
	workingErr   error
	workingReads int
}

func (b *workingSnapshotBroker) WorkingOrders() ([]broker.Order, error) {
	b.workingReads++
	return b.working, b.workingErr
}

func matchedWorkingEngine(t *testing.T) (*Engine, *workingSnapshotBroker) {
	t.Helper()
	b := &workingSnapshotBroker{snapshotBroker: validSnapshotBroker()}
	e := recoveryEngine(t, "", b, nil)
	addWorking(e, "existing", "C", true, 10, 100)
	b.working = []broker.Order{{ID: "bx-existing", Ticker: "C", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking}}
	return e, b
}

func TestEntryRejectsUnreconciledWorkingOrders(t *testing.T) {
	for _, kind := range []string{"read failure", "external", "missing", "duplicate broker", "duplicate local", "nil local", "empty ID", "ticker", "direction", "quantity", "new fills", "no price", "unpriced market sell", "NaN price", "completed", "overfilled"} {
		t.Run(kind, func(t *testing.T) {
			e, b := matchedWorkingEngine(t)
			switch kind {
			case "read failure":
				b.workingErr = errors.New("offline")
			case "external":
				b.working[0].ID = "external"
			case "missing":
				b.working = nil
			case "duplicate broker":
				b.working = append(b.working, b.working[0])
			case "duplicate local":
				e.pending = append(e.pending, e.pending[0])
			case "nil local":
				e.pending = append(e.pending, nil)
			case "empty ID":
				b.working[0].ID = ""
			case "ticker":
				b.working[0].Ticker = "X"
			case "direction":
				b.working[0].IsBuy = false
			case "quantity":
				b.working[0].Shares = 11
			case "new fills":
				b.working[0].FilledShares = 1
				b.working[0].Status = broker.StatusPartial
			case "no price":
				b.working[0].Price = 0
			case "unpriced market sell":
				e.pending[0].IsBuy, e.pending[0].ExecutionType = false, "market"
				b.working[0].IsBuy, b.working[0].Price = false, 0
			case "NaN price":
				b.working[0].Price = math.NaN()
			case "completed":
				b.working[0].Status = broker.StatusFilled
			case "overfilled":
				b.working[0].FilledShares = 11
			}
			// Directly exercise this gate; nil local state is rejected here before
			// other legacy engine paths may inspect the pending list.
			if _, err := e.checkBrokerWorkingOrders(); err == nil {
				t.Fatal("unverified order set accepted")
			}
			if kind != "nil local" {
				if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now()), nil); err == nil || b.buys+b.sells != 0 {
					t.Fatalf("unverified entry reached broker: %v", err)
				}
			}
		})
	}
}

func TestWorkingReserveUsesAcceptedPriceRemainingSharesAndCosts(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		buy, short              bool
		price, commission, want float64
	}{
		{"higher accepted price", true, false, 200, 0, 1002},
		{"tick rounding", true, false, 100.01, 0, 501.0501},
		{"fee above floor", true, false, 200, .005, 1005},
		{"protective exit", false, false, 200, 0, 0},
		{"short entry", false, true, 200, 0, 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, b := matchedWorkingEngine(t)
			cfg := e.rk.Config()
			cfg.ShortLeverage = 2
			e.rk = risk.New(cfg)
			e.cost.CommissionPct = tc.commission
			p := e.pending[0]
			p.IsBuy = tc.buy
			p.Short = tc.short
			p.Filled = 5
			p.Status = statusPartial
			o := &b.working[0]
			o.IsBuy = tc.buy
			o.FilledShares = 5
			o.Status = broker.StatusPartial
			o.Price = tc.price
			got, err := e.checkBrokerWorkingOrders()
			if err != nil || math.Abs(got-tc.want) > 1e-6 {
				t.Fatalf("reserve=%v want=%v error=%v", got, tc.want, err)
			}
		})
	}
}

func TestEntryCashIncludesBrokerAcceptedWorkingPrice(t *testing.T) {
	for _, cash := range []float64{1000, 1105} {
		e, b := matchedWorkingEngine(t)
		e.pending[0].Shares = 5
		b.working[0].Shares = 5
		b.working[0].Price = 200
		b.snapshot.Cash = cash
		b.snapshot.AvailableCash = cash
		err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now()), nil)
		if cash == 1000 {
			if err == nil || b.buys != 0 {
				t.Fatalf("spent cash reserved at amended broker price: %v", err)
			}
		} else if err != nil || b.buys != 1 {
			t.Fatalf("verified affordable entry rejected: %v", err)
		}
	}
}

func TestUnverifiedReductionStopsOnWorkingOrderReadOutage(t *testing.T) {
	b := &workingSnapshotBroker{snapshotBroker: validSnapshotBroker(), workingErr: errors.New("orders offline")}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, avg: 100}
	b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	b.snapshotErr = errors.New("cash offline")
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 100}, nil); err == nil || b.sells != 0 || b.workingReads != 1 {
		t.Fatalf("unverified reduction reached broker: %v; sells=%d reads=%d", err, b.sells, b.workingReads)
	}
}
