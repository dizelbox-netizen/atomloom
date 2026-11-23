package backtest

import (
	"testing"
	"time"
	"tradertip/internal/moex"
)

func TestLegacyCrossRejectsApparentlyProfitableTape(t *testing.T) {
	stocks := []BasketStock{{Ticker: "A", Lot: 1}, {Ticker: "B", Lot: 1}}
	for i := 0; i < 30; i++ {
		at := time.Date(2026, 1, 12, 10, i, 0, 0, time.UTC)
		for k := range stocks {
			price := 100 + float64(i*(1-k))
			stocks[k].Candles = append(stocks[k].Candles, moex.Candle{Begin: at, Open: price, High: price, Low: price, Close: price})
		}
	}
	r := RunCrossSectional(stocks, CSCfg{Initial: 10000, Lookback: 2, Rebalance: 5, TopK: 1, LongW: 1})
	if r.Full.InputError != LegacyCrossSectionalError || r.OOS.InputError != LegacyCrossSectionalError || r.Full.Capital != 10000 || r.Full.TotalRetPct != 0 || r.Full.Trades != 0 || len(r.Trades) != 0 || len(r.OOSTrades) != 0 {
		t.Fatalf("unbound momentum produced financial evidence: %+v", r)
	}
	if r.Full.Research == nil || r.Full.Research.EconomicsValidated || r.Full.Research.ExecutionAuthorized || r.Full.Research.LiveAuthorized {
		t.Fatal("retired model acquired authority")
	}
}

func TestLegacyCrossCannotEnableShortsThroughConfiguration(t *testing.T) {
	r := RunCrossSectional(nil, CSCfg{Initial: 10000, BottomK: 5, ShortW: 1})
	if r.Full.InputError == "" || r.Full.Trades != 0 || len(r.Trades) != 0 || r.Full.Research == nil || r.Full.Research.ExecutionAuthorized {
		t.Fatal("retired short configuration was admitted")
	}
}
