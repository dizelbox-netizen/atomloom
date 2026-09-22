package strategy

import (
	"testing"
)

// cumCandles возвращает растущий (для grow>0) или падающий ряд свечей.
func cumCandles(n int, start, step, vol float64, grow bool) []Candle {
	cs := make([]Candle, n)
	c := start
	for i := 0; i < n; i++ {
		hi, lo := c+step*0.5, c-step*0.5
		if hi < c {
			hi, lo = c+step*0.5, c-step*0.5
		}
		_ = lo
		cs[i] = Candle{High: c + step*0.6, Low: c - step*0.4, Close: c, Volume: vol}
		if grow {
			c += step
		} else {
			c -= step
		}
	}
	return cs
}

// TestBreakoutBuy — пробой вверх диапазона с ретестом должен дать Buy.
func TestBreakoutBuy(t *testing.T) {
	// Горизонтальный диапазон 24 бара.
	cs := mkRange(24, 100, 0.3, 1e6)
	// Пробой: закрытие выше недавних вершин.
	cs = append(cs, Candle{High: 101.6, Low: 100.2, Close: 101.4, Volume: 2e6})
	// Ретест: откат к пробитому уровню и удержание над ним.
	cs = append(cs, Candle{High: 101.8, Low: 100.5, Close: 101.5, Volume: 2e6})
	cs = append(cs, Candle{High: 102.0, Low: 100.4, Close: 101.6, Volume: 2e6})

	st := breakout{Period: 20, RVOLThr: 1.15}
	r := st.Evaluate(cs)
	if r.Signal != Buy {
		t.Fatalf("ожидали Buy по пробою-ретесту, got %s (%s)", r.Signal, r.Detail)
	}
}

// TestChannelBuy — цена у нижней границы боковика с бычьим закрытием → Buy.
func TestChannelBuy(t *testing.T) {
	// Боковик 24 бар с диапазоном ~[99,101].
	var cs []Candle
	for i := 0; i < 24; i++ {
		c := 100.0
		if i%2 == 0 {
			c = 100.5
		} else {
			c = 99.5
		}
		cs = append(cs, Candle{High: c + 0.5, Low: c - 0.5, Close: c, Volume: 1e6})
	}
	// Последний бар: нырок к нижней границе канала и бычье закрытие внутри него.
	cs = append(cs, Candle{High: 99.5, Low: 98.9, Close: 99.3, Volume: 1e6})
	st := channel{Period: 20, RangePct: 0.35}
	r := st.Evaluate(cs)
	if r.Signal != Buy {
		t.Fatalf("ожидали Buy по каналу, got %s (%s)", r.Signal, r.Detail)
	}
	// Защитный тейк и стоп формируются из границ канала: тейк — у верхней (hi ≈ 101),
	// стоп — у нижней (lo ≈ 99). Оба уровня должны быть заданы и не равны 0.
	if r.TP <= 0 || r.SL <= 0 {
		t.Fatalf("канал должен задать TP/SL по границам, got TP=%.2f SL=%.2f", r.TP, r.SL)
	}
	if r.TP <= r.SL {
		t.Fatalf("тейк (%v) должен быть выше стопа (%v) для лонга по каналу", r.TP, r.SL)
	}
}

// TestChannelLevelsThroughSet — набор стратегий отдаёт уровни канала через SignalLevels,
// когда «канал» — сильнейшая сработавшая стратегия с покупкой.
func TestChannelLevelsThroughSet(t *testing.T) {
	var cs []Candle
	for i := 0; i < 24; i++ {
		c := 100.0
		if i%2 == 0 {
			c = 100.5
		} else {
			c = 99.5
		}
		cs = append(cs, Candle{High: c + 0.5, Low: c - 0.5, Close: c, Volume: 1e6})
	}
	cs = append(cs, Candle{High: 99.5, Low: 98.9, Close: 99.3, Volume: 1e6})

	set := NewSet(SetConfig{Enabled: map[string]bool{"канал": true}})
	sig, _, _ := Evaluate(set, cs)
	if sig != Buy {
		t.Fatalf("для канала-покупки ждали Buy, got %s", sig)
	}
	tp, sl := set.SignalLevels(cs)
	if set.Winning(cs) != "канал" {
		t.Fatalf("сильнейшей должна быть «канал», got %q", set.Winning(cs))
	}
	if tp <= 0 || sl <= 0 || tp <= sl {
		t.Fatalf("SignalLevels дал некорректные уровни: tp=%.2f sl=%.2f", tp, sl)
	}
}

// TestVolumeBuy — объём ×RVOL с бычьим закрытием → Buy.
func TestVolumeBuy(t *testing.T) {
	cs := mkCandlesV([]float64{50, 50.3, 50.1, 50.6, 50.9, 51.2, 51.0, 51.5, 51.8, 52.1, 52.3, 52.0, 52.6, 52.9, 53.2, 53.5, 53.8, 54.1}, 1e5)
	// Делаем последние 5 баров с существенно большим объёмом, чем предыдущие 5,
	// и с закрытием в верхней половине бара (бычий импульс с подтверждением объёмом).
	for i := len(cs) - 5; i < len(cs); i++ {
		cs[i].Volume = 5e5
		cs[i].High = cs[i].Close + 0.2
		cs[i].Low = cs[i].Close - 0.4
	}
	st := volume{RVOLThr: 1.3, Window: 20}
	r := st.Evaluate(cs)
	if r.Signal != Buy {
		t.Fatalf("ожидали Buy по объёму, got %s (%s)", r.Signal, r.Detail)
	}
}

// TestPatternHammer — свеча-«молот» → Buy.
func TestPatternHammer(t *testing.T) {
	cs := mkCandlesV([]float64{100, 99, 98, 97}, 1e6)
	// Молот: длинная нижняя тень, закрытие у верха.
	cs = append(cs, Candle{High: 97.4, Low: 94.0, Close: 97.2, Volume: 2e6})
	st := patterns{}
	r := st.Evaluate(cs)
	if r.Signal != Buy {
		t.Fatalf("ожидали Buy по «молоту», got %s (%s)", r.Signal, r.Detail)
	}
}

// TestTrendBounceBuy — откат к растущей EMA в восходящем тренде → Buy.
func TestTrendBounceBuy(t *testing.T) {
	cs := cumCandles(50, 100, 0.6, 1e6, true)
	// Резкий откат вниз к линии EMA последним баром, затем бычий разворот.
	last := cs[len(cs)-1]
	cs = append(cs, Candle{High: last.Close - 1.0, Low: last.Close - 3.0, Close: last.Close - 1.5, Volume: 2e6})
	cs = append(cs, Candle{High: cs[len(cs)-1].Close + 2.0, Low: cs[len(cs)-1].Close - 0.5, Close: cs[len(cs)-1].Close + 1.5, Volume: 2e6})
	st := trendBounce{Fast: 10, Slow: 30, ATRMult: 1.0}
	r := st.Evaluate(cs)
	if r.Signal != Buy {
		t.Fatalf("ожидали Buy по отскоку по тренду, got %s (%s)", r.Signal, r.Detail)
	}
}

// TestEvaluateSetIsCandleScored — Set работает через единый Evaluate.
func TestEvaluateSetIsCandleScored(t *testing.T) {
	s := NewSet(SetConfig{})
	cs := mkRange(60, 100, 0.5, 1e6)
	sig, _, score := Evaluate(s, cs)
	if sig == "" || score < -1 || score > 1 {
		t.Fatalf("Evaluate(Set) некорректен: sig=%s score=%v", sig, score)
	}
}
