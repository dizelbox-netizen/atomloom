package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func ovCandle(t time.Time, open, close float64) moex.Candle {
	return moex.Candle{Open: open, High: math.Max(open, close), Low: math.Min(open, close), Close: close, Begin: t}
}

// Синтетика: overnight систематически растёт (+1%), intraday боком (0%) —
// декомпозиция обязана это разделить.
func TestRunOvernightSeparatesComponents(t *testing.T) {
	t0 := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	const n = 60
	// open[i] = +1% от close[i-1] (overnight растёт), close[i] = open[i] (intraday боком).
	var candles []moex.Candle
	p := 100.0
	for i := 0; i < n; i++ {
		open := p
		close := open // intraday = 0
		candles = append(candles, ovCandle(t0.Add(time.Duration(i)*24*time.Hour), open, close))
		p = close * 1.01 // overnight +1%
	}
	bs := []BasketStock{{Ticker: "A", Candles: candles, Lot: 1, IntervalMinutes: 1440}}
	r := RunOvernight(bs, 100_000, 0)
	if r.OverRetPct <= 0 {
		t.Fatalf("overnight должен расти: over=%.2f%%", r.OverRetPct)
	}
	if r.IntrRetPct <= -0.01 || r.IntrRetPct > 0.01 {
		t.Fatalf("intraday должен быть ~0 (боком): intr=%.2f%%", r.IntrRetPct)
	}
	if r.OverCap <= r.IntrCap {
		t.Fatalf("overnight капитал должен превышать intraday: %v vs %v", r.OverCap, r.IntrCap)
	}
}

func TestRangeSliceSplits(t *testing.T) {
	t0 := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	var c []moex.Candle
	for i := 0; i < 10; i++ {
		c = append(c, ovCandle(t0.Add(time.Duration(i)*24*time.Hour), 100, 101))
	}
	bs := []BasketStock{{Ticker: "A", Candles: c, IntervalMinutes: 1440}}
	early := RangeSlice(bs, 0, 0.5)
	late := RangeSlice(bs, 0.5, 1.0)
	if len(early[0].Candles) == 0 || len(late[0].Candles) == 0 {
		t.Fatalf("обе половины должны быть непусты: early=%d late=%d", len(early[0].Candles), len(late[0].Candles))
	}
	if len(early[0].Candles)+len(late[0].Candles) > 10 {
		t.Fatalf("половины не должны пересекаться: %d+%d", len(early[0].Candles), len(late[0].Candles))
	}
}
