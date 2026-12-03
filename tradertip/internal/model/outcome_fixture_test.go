package model

import (
	"time"
	"tradertip/internal/trades"
)

// This test-only builder records explicitly declared synthetic executions.
// It must never be applied to imported or real historical observations.
func syntheticOutcomeCash(tr trades.Trade) trades.Trade {
	entry, e1 := time.Parse(time.RFC3339Nano, tr.EntryTime)
	exit, e2 := time.Parse(time.RFC3339Nano, tr.ExitTime)
	if e1 != nil || e2 != nil {
		panic("synthetic execution clock unavailable")
	}
	tr.CashFlow = trades.NewLifecycleCash(tr.Ticker, tr.IsShort, 0, 0)
	source := "estimated"
	if tr.CommissionSource == "broker" {
		source = "broker"
	}
	for i, leg := range []struct {
		price, fee float64
		at         time.Time
	}{{tr.EntryPrice, tr.Commission / 2, entry}, {tr.ExitPrice, tr.Commission - tr.Commission/2, exit}} {
		event := trades.LifecycleCashEvent{Entry: i == 0, Shares: tr.Qty, OriginalShares: tr.Qty, Price: leg.price, Fee: leg.fee, OriginalFee: leg.fee, FeeSource: source, At: leg.at.Format(time.RFC3339Nano), OrderID: tr.ID + []string{"-entry", "-exit"}[i], RequestedShares: tr.Qty, CumulativeShares: tr.Qty, CumulativeNotional: leg.price * float64(tr.Qty)}
		if err := tr.CashFlow.Record(event); err != nil {
			panic(err)
		}
	}
	tr.PnLPctBasis = trades.LifecycleNotionalReturn
	return tr
}
