package pairs

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
)

// dayCandles — синтетический ряд: цена с трендом и шумом.
func dayCandles(base, trend float64, noise func(i int) float64, n int) []moex.Candle {
	out := make([]moex.Candle, 0, n)
	p := base
	for i := 0; i < n; i++ {
		p = p*(1+trend/100) + noise(i)
		out = append(out, diagnosticCandle(i, p/(1+trend/100), p))
	}
	return out
}

func day(i int) time.Time { return time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i) }

// pairSeries — синтетическая пара: общий фактор f (тренд) + возвратный спред s.
// ln a = f + s/2, ln b = f − s/2 → β ≈ +1, спред возвращается к нулю (AR(1)).
func pairSeries(n int) (a, b []moex.Candle) {
	x := uint32(12345)
	s := 0.0
	for i := 0; i < n; i++ {
		f := 0.0003 * float64(i)
		// Детерминированный LCG — псевдослучайные гауссовы шоки спреда.
		x = x*1103515245 + 12345
		g := (float64(x>>1)/float64(1<<30) - 0.5) * 0.006
		s = 0.9*s + g
		pa := 100 * math.Exp(f+s/2)
		pb := 100 * math.Exp(f-s/2)
		oa, ob := 100., 100.
		if i > 0 {
			oa, ob = a[i-1].Close, b[i-1].Close
		}
		a = append(a, diagnosticCandle(i, oa, pa))
		b = append(b, diagnosticCandle(i, ob, pb))
	}
	return
}

func TestHedgeRatioCloseToOne(t *testing.T) {
	a, b := pairSeries(300)
	beta := HedgeRatio(a2f(a), b2f(b))
	if math.Abs(beta-1) > 0.15 {
		t.Fatalf("β для со-движущихся рядов должна быть ≈1, got %.3f", beta)
	}
}

func TestHalfLifeMeanReverting(t *testing.T) {
	// Возврат к среднему: s_t = 0.5·s_{t-1} + шум.
	s := make([]float64, 400)
	for i := 1; i < len(s); i++ {
		s[i] = 0.5*s[i-1] + float64(i%7-3)*0.1
	}
	hl := HalfLife(s)
	if hl <= 0 || hl > 100 {
		t.Fatalf("половина жизни возвратного спреда должна быть конечной, got %.1f", hl)
	}
	// Расходящийся ряд.
	div := make([]float64, 400)
	for i := 1; i < len(div); i++ {
		div[i] = div[i-1] + 0.05
	}
	if HalfLife(div) != -1 {
		t.Fatal("расходящийся спред должен давать -1")
	}
}

func TestRunTradesMeanRevertingPair(t *testing.T) {
	a, b := pairSeries(600)
	res := Run(a, b, Params{Window: 60, Entry: 2.0, Exit: 0.5, StopZ: 3.5, MaxHold: 20, CostPct: 0.3, TrainFrac: 0.5})
	if !res.OK {
		t.Fatal("прогон должен состояться")
	}
	if len(res.Trades) == 0 {
		t.Fatal("на возвратном спреде ожидались сделки")
	}
	if res.Status != "DIAGNOSTIC_NOT_VALIDATED" {
		t.Fatal("diagnostic became a trading certificate")
	}
	for _, tr := range res.Trades {
		if tr.EntryIdx <= tr.EntrySignalIdx || tr.ExitIdx <= tr.ExitSignalIdx || tr.ExitIdx <= tr.EntryIdx {
			t.Fatal("noncausal execution")
		}
	}
	// Synthetic prices verify accounting and timing, never a profitability claim.

}

func TestRunInsufficientData(t *testing.T) {
	a := dayCandles(100, 0, func(int) float64 { return 0 }, 50)
	b := dayCandles(100, 0, func(int) float64 { return 0 }, 50)
	res := Run(a, b, Default)
	if res.OK {
		t.Fatal("на короткой истории торговля должна быть отключена")
	}
}

// a2f/b2f — цены закрытия в []float64.
func a2f(c []moex.Candle) []float64 { return closes(c) }
func b2f(c []moex.Candle) []float64 { return closes(c) }
func closes(c []moex.Candle) []float64 {
	out := make([]float64, len(c))
	for i, v := range c {
		out[i] = v.Close
	}
	return out
}

func diagnosticCandle(i int, open, close float64) moex.Candle {
	return moex.Candle{Begin: day(i), Open: open, High: math.Max(open, close), Low: math.Min(open, close), Close: close, Volume: 1000}
}
