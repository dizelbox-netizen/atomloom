package backtest

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func TestBasketRepeatablePortfolioValuation(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	marks := []float64{99, 99.33, 99.66, 99.99, 99.32}
	stocks := make([]BasketStock, len(marks))
	for i, mark := range marks {
		stocks[i] = BasketStock{
			Ticker:          string(rune('A' + i)),
			Lot:             1,
			IntervalMinutes: 1,
			Candles: []moex.Candle{
				entryCausalCandle(at, 100, 100),
				entryCausalCandle(at.Add(time.Minute), 100, mark),
			},
		}
	}
	p := entryCausalParams()
	p.EntryJournal = true
	p.MaxPositions = len(stocks)
	p.Risk.MaxPosShare = .095
	p.Cost.CommissionPct = .001
	// Buy 9 shares of each instrument at 100, with 0.9 commission per order.
	// Cash 5495.50, value of the 45 retained shares 4475.70, equity 9971.20.
	wantCash, wantEquity := 5495.50, 9971.20
	p.Risk.MaxDrawdown = (p.Initial - wantEquity) / p.Initial
	var first []byte
	for i := 0; i < 128; i++ {
		shift := i % len(stocks)
		order := append(append([]BasketStock(nil), stocks[shift:]...), stocks[:shift]...)
		r := RunBasket(entryOnceCausal{}, order, p)
		if r.Full.InputError != "" || len(r.Positions) != len(stocks) || len(r.Trades) != 0 ||
			math.Abs(r.Cash-wantCash) > 1e-8 || math.Abs(r.Full.Capital-wantEquity) > 1e-8 ||
			math.Abs(r.Accounting.PaidCommission-4.5) > 1e-8 || math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
			t.Fatalf("synthetic portfolio does not match the hand calculation: cash=%.17g equity=%.17g audit=%+v", r.Cash, r.Full.Capital, r.Accounting)
		}
		if i == 0 {
			t.Logf("equity=%.17g drawdown=%.17g halted=%t", r.Full.Capital, r.Full.MaxDrawdown, r.RiskExecution.DrawdownHalted)
		}
		// Compare money, risk state and the decisions that led to it. An
		// input diagnostic can preserve the original declaration order.
		snapshot, err := json.Marshal(struct {
			Capital float64
			DD      float64
			Risk    BasketRiskAudit
			Account BasketAccounting
			Entries []BasketEntryEvent
		}{r.Full.Capital, r.Full.MaxDrawdown, r.RiskExecution, r.Accounting, r.EntryEvents})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = snapshot
		} else if !bytes.Equal(first, snapshot) {
			t.Fatalf("same observations produced different financial results in run %d: equity=%.17g drawdown=%.17g halted=%t markedPnL=%.17g residual=%.17g", i, r.Full.Capital, r.Full.MaxDrawdown, r.RiskExecution.DrawdownHalted, r.Accounting.OpenMarkedNetPnL, r.Accounting.ReconciliationResidual)
		}
	}
}
