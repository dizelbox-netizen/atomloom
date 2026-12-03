package main

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
)

type priceBandTestBroker struct {
	fakeBroker
	prepared     float64
	bandErr      error
	bandCalls    int
	postedPrice  float64
	postedShares int
	beforeSell   func()
}

func (b *priceBandTestBroker) ProtectiveSellLimitContext(context.Context, string, float64) (float64, error) {
	b.bandCalls++
	return b.prepared, b.bandErr
}
func (b *priceBandTestBroker) Sell(ticker string, shares int, price float64) (*broker.Order, error) {
	if b.beforeSell != nil {
		b.beforeSell()
	}
	b.sells++
	b.postedPrice, b.postedShares = price, shares
	return &broker.Order{ID: "band-order", Ticker: ticker, Shares: shares, Price: price, Status: broker.StatusWorking}, nil
}

func bandTestEngine(b *priceBandTestBroker, scale float64) *Engine {
	e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: .018, ProtectScale: scale}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["LSRG"] = &ledgerPos{qty: 103, opened: 103, avg: 714.8}
	e.prevPrice["LSRG"] = 920
	return e
}

func TestProtectiveBandFinalPriceAndScaleReachPersistedOrder(t *testing.T) {
	b := &priceBandTestBroker{prepared: 772.6}
	e := bandTestEngine(b, .5)
	e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	e.RestoreState()
	b.beforeSell = func() {
		pending, err := readPendingSubmissions(e.statePath + ".submissions.jsonl")
		if err != nil || len(pending) != 1 || pending[0].Request == nil || pending[0].Request.Limit != 772.6 || pending[0].Request.Shares != 51 {
			t.Fatal("actual limit was not durable before broker effect", err, pending)
		}
	}
	e.placeProtect("LSRG", 714.8)
	if b.sells != 1 || b.postedPrice != 772.6 || b.postedShares != 51 {
		t.Fatal("wrong final intent", b.sells, b.postedPrice, b.postedShares)
	}
	orders := e.Orders()
	if len(orders) != 1 || orders[0].Price != 772.6 || orders[0].Shares != 51 || orders[0].Status != statusWorking {
		t.Fatal("display/persistence intent differs from sent price", orders)
	}
	e.maintainPositionProtects()
	if b.sells != 1 || b.cancels != 0 {
		t.Fatal("working scale-out was cancelled or duplicated")
	}
}

func TestProtectiveBandInvalidCannotPlaceOrEscalate(t *testing.T) {
	for _, tc := range []struct {
		value float64
		err   error
	}{{700, nil}, {math.NaN(), nil}, {math.Inf(1), nil}, {0, errors.New("book unavailable")}} {
		b := &priceBandTestBroker{prepared: tc.value, bandErr: tc.err}
		e := bandTestEngine(b, .5)
		e.placeProtect("LSRG", 714.8)
		if b.sells != 0 || len(e.Orders()) != 0 || e.protectStreakCount("LSRG") != 0 {
			t.Fatal("unavailable band caused order or market fallback")
		}
	}
}

func TestProtectiveBandMaintenanceKeepsEffectiveTargetAndUnknownCover(t *testing.T) {
	for _, failure := range []bool{false, true} {
		b := &priceBandTestBroker{prepared: 772.6}
		if failure {
			b.bandErr = errors.New("book unavailable")
		}
		e := bandTestEngine(b, 1)
		e.pending = append(e.pending, &PendingOrder{ID: "cover", Ticker: "LSRG", Shares: 103, Price: 772.6, Protect: true, Status: statusWorking, OrderID: "existing-cover", Created: time.Now(), Updated: time.Now()})
		e.maintainPositionProtects()
		if b.cancels != 0 || b.sells != 0 || len(e.Orders()) != 1 || e.Orders()[0].Status != statusWorking {
			t.Fatal("existing cover churned or disappeared", failure)
		}
	}
}

func TestProtectiveBandPartialScaleOutRemainderIsPreserved(t *testing.T) {
	b := &priceBandTestBroker{prepared: 772.6}
	e := bandTestEngine(b, .5)
	e.ledger["LSRG"].qty = 90
	e.protectScaled["LSRG"] = true
	e.pending = append(e.pending, &PendingOrder{ID: "partial-cover", Ticker: "LSRG", Shares: 51, Filled: 13, FilledNotional: 13 * 772.6, Price: 772.6, Protect: true, Status: statusPartial, OrderID: "partial-cover", Created: time.Now(), Updated: time.Now()})
	e.maintainPositionProtects()
	if b.cancels != 0 || b.sells != 0 {
		t.Fatal("partial-sized cover was removed after fill")
	}
	if orders := e.Orders(); len(orders) != 1 || orders[0].Status != statusPartial || orders[0].Filled != 13 {
		t.Fatal("partial cover was discarded instead of preserved")
	}
}
