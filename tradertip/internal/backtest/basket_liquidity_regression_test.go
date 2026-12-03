package backtest

import (
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/moex"
)

// JSON deliberately allows these tests to execute on the frozen old public
// API: unknown declarations are ignored there, rather than failing compilation.
func liquidityRegressionParams(t *testing.T, delay int) BasketParams {
	t.Helper()
	p := exitCausalParams()
	p.Risk.MaxDailyLoss = .25
	raw, _ := json.Marshal(map[string]interface{}{"EntryJournal": true, "Liquidity": map[string]interface{}{
		"Participation": .1, "Availability": 1., "EntryPriceBoundPct": .01, "ExtraSignalDelayBars": delay}})
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func liquidityRegressionTape() []moex.Candle {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	return []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), 100, 100), entryCausalCandle(at.Add(3*time.Minute), 100, 100)}
}

func TestBasketLiquidityRegressionZeroVolumeEntry(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Volume = 0
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs[:2]}}, liquidityRegressionParams(t, 0))
	if r.Full.InputError != "" || len(r.Positions) != 0 || r.Cash != 10000 {
		t.Fatalf("zero-volume window fabricated entry: positions=%+v cash=%v error=%s", r.Positions, r.Cash, r.Full.InputError)
	}
}

func TestBasketLiquidityRegressionZeroVolumeExit(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[2].Volume = 0
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs[:3]}}, liquidityRegressionParams(t, 0))
	if r.Full.InputError != "" || len(r.Trades) != 0 || len(r.Positions) != 1 {
		t.Fatalf("zero-volume window erased exit remainder: trades=%+v positions=%+v error=%s", r.Trades, r.Positions, r.Full.InputError)
	}
}

func TestBasketLiquidityRegressionDeclaredDelayIsApplied(t *testing.T) {
	cs := liquidityRegressionTape()
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, liquidityRegressionParams(t, 1))
	if r.Full.InputError != "" || len(r.EntryEvents) != 1 || r.EntryEvents[0].ExecutionBar != 2 {
		t.Fatalf("declared extra signal delay ignored: %+v error=%s", r.EntryEvents, r.Full.InputError)
	}
}

func TestBasketLiquidityRegressionWindowUsesAdverseObservedPrice(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].High = 101
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs[:2]}}, liquidityRegressionParams(t, 0))
	if r.Full.InputError != "" || len(r.Positions) != 1 || r.Positions[0].EntryPrice != 101 {
		t.Fatalf("close-observed model used favourable open price: %+v error=%s", r.Positions, r.Full.InputError)
	}
}
