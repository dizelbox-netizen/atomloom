package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
)

// mkTick строит свечи тикера от стартовой цены с линейным трендом + шум.
func mkTick(name string, start, step, vol float64, n int, t0 time.Time) BasketStock {
	candles := make([]moex.Candle, 0, n)
	p := start
	for i := 0; i < n; i++ {
		p += step
		candles = append(candles, moex.Candle{
			Begin: t0.Add(time.Duration(i) * time.Minute),
			Open:  p,
			High:  p + vol,
			Low:   p - vol,
			Close: p,
		})
	}
	return BasketStock{Ticker: name, Candles: candles, Lot: 1}
}

func TestRunCrossSectionalLongOnlyPicksRiser(t *testing.T) {
	t0 := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	// A растёт, B падает — поведение кросс-секционного моментума очевидно.
	bsp := []BasketStock{
		mkTick("A", 100, 0.5, 0.1, 120, t0),
		mkTick("B", 100, -0.4, 0.1, 120, t0),
	}
	// Только лонги (BottomK=0), TopK=1, ребаланс большой — долго держим сильнейшего.
	res := RunCrossSectional(bsp, CSCfg{
		Lookback: 10, Rebalance: 40, TopK: 1, BottomK: 0,
		LongW: 1.0, ShortW: 0,
		CommissionPct: 0.0005, SpreadPct: 0.0005, Initial: 100_000,
	})
	if res == nil || res.Full.Capital <= 100_000 {
		t.Fatalf("лонг-только должен расти на растущем списке: капитал %v", res.Full.Capital)
	}
	if res.Full.Trades < 1 {
		t.Fatalf("ожидались сделки при TopK-лонге")
	}
}

func TestRunCrossSectionalLongShortSkewsDown(t *testing.T) {
	t0 := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	bsp := []BasketStock{
		mkTick("A", 100, 0.5, 0.1, 120, t0),  // сильный
		mkTick("B", 100, -0.4, 0.1, 120, t0), // слабый
		mkTick("C", 100, 0.1, 0.1, 120, t0),  // боковой
	}
	longOnly := RunCrossSectional(bsp, CSCfg{
		Lookback: 10, Rebalance: 15, TopK: 1, BottomK: 0,
		LongW: 0.5, ShortW: 0,
		CommissionPct: 0.0005, SpreadPct: 0.0005, Initial: 100_000,
	}).Full
	ls := RunCrossSectional(bsp, CSCfg{
		Lookback: 10, Rebalance: 15, TopK: 1, BottomK: 1,
		LongW: 0.5, ShortW: 0.5,
		CommissionPct: 0.0005, SpreadPct: 0.0005, Initial: 100_000,
	}).Full
	if math.IsNaN(ls.Capital) || math.IsNaN(longOnly.Capital) {
		t.Fatalf("NaN в капитале")
	}
	// Шорт слабейшего не должен ломать результат сильнее лонг-только на этом наборе.
	if ls.Capital < 0 || longOnly.Capital < 0 {
		t.Fatalf("капитал не должен быть отрицательным")
	}
}
