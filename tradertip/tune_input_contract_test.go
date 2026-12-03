package main

import (
	"strings"
	"testing"

	"tradertip/internal/backtest"
)

func TestFitnessPreservesRejectedInputInsteadOfCallingItNoTrades(t *testing.T) {
	r := backtest.RunBasket(nil, []backtest.BasketStock{{Ticker: "A", Lot: 0}}, backtest.BasketParams{Initial: 10000})
	f := fitnessOf(r, 10000, nil, "", FitCfg{})
	if f.Valid || f.Fitness != FitInvalid || !strings.Contains(f.Reason, "missing_or_invalid_lot") || strings.Contains(f.Reason, "0 сделок") {
		t.Fatalf("input defect was classified as a strategy without trades: %+v", f)
	}
}
