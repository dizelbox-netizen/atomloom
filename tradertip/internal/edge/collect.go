package edge

// Сбор точек срабатывания стратегий на истории: свечи произвольного ТФ
// (5м/60м/1440м — резэмплинг из 1-минутных raw), прогон полного набора
// стратегий на скользящем окне (как в корзинной эмуляции), форварды
// 1ч/6ч/EOD в «настенных» минутах (для дневного ТФ — следующий бар).

import (
	"math"
	"sort"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// StockInput — свечи одной бумаги для сбора точек.
type StockInput struct {
	Ticker  string
	Candles []moex.Candle
}

// ResampleMinutes — агрегация 1-минутных баров в свечи step минут
// (moex.Candle; 1/5/60/1440). Граница бакета — Truncate(step).
func ResampleMinutes(minutes []moex.Candle, step int) []moex.Candle {
	if step <= 1 {
		return minutes
	}
	d := time.Duration(step) * time.Minute
	bucket := map[time.Time]*moex.Candle{}
	keys := make([]time.Time, 0, len(minutes)/step+1)
	for _, m := range minutes {
		k := m.Begin.Truncate(d)
		bk, ok := bucket[k]
		if !ok {
			cc := m
			cc.Begin = k
			bucket[k] = &cc
			keys = append(keys, k)
			continue
		}
		bk.Close = m.Close
		if m.High > bk.High {
			bk.High = m.High
		}
		if m.Low < bk.Low {
			bk.Low = m.Low
		}
		bk.Volume += m.Volume
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Before(keys[j]) })
	out := make([]moex.Candle, 0, len(keys))
	for _, k := range keys {
		out = append(out, *bucket[k])
	}
	return out
}

// CollectStock — точки срабатываний стратегий одной бумаги на её свечах.
// Горизонты форварда — в настенных минутах: 1ч и 6ч округляются до баров ТФ
// (на дневном ТФ — нет данных: бар и есть день), EOD — последний бар того же
// торгового дня МСК (на дневном ТФ — следующий бар, т.е. +1 день).
func CollectStock(in StockInput, stepMins, evalWindow int) []Point {
	n := len(in.Candles)
	if n < 30 {
		return nil
	}
	set := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	all := make([]strategy.Candle, n)
	for i, c := range in.Candles {
		all[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	// Последний бар каждого торгового дня (МСК) — цель EOD-форварда.
	lastOfDay := map[string]int{}
	dayKey := make([]string, n)
	msk := time.FixedZone("MSK", 3*60*60)
	for i, c := range in.Candles {
		k := c.Begin.In(msk).Format("2006-01-02")
		dayKey[i] = k
		lastOfDay[k] = i
	}
	h1 := 60 / stepMins
	h6 := 360 / stepMins
	if h1 < 1 {
		h1 = 0 // ТФ крупнее часа — часового форварда нет
	}
	if h6 < 1 {
		h6 = 0
	}
	var pts []Point
	for i := 30; i < n; i++ {
		win := all[:i+1]
		if evalWindow > 0 && len(win) > evalWindow {
			win = win[evalWindow:]
		}
		rs := set.EvaluateAll(win)
		for _, r := range rs {
			if !r.Fired || r.Signal == strategy.Hold {
				continue
			}
			dir := 1
			if r.Signal == strategy.Sell {
				dir = -1
			}
			p := Point{
				Ticker: in.Ticker,
				Day:    dayKey[i],
				Min:    DayMin(in.Candles[i].Begin),
				Strat:  r.Name,
				Dir:    dir,
				Score:  r.Score,
				RVOL:   rvolAt(all, i),
				TurnPm: turnPmAt(in.Candles, i, stepMins),
				Price:  in.Candles[i].Close,
			}
			// Нож/пик: движение за 10 баров; воля — RecentVol окна.
			if n10 := i - 10; n10 >= 0 {
				d := all[i].Close/all[n10].Close - 1
				if d < 0 {
					p.Fall = -d
				} else {
					p.Rise = d
				}
			}
			p.Vol = strategy.RecentVol(closesOf(all[:i+1]))
			if i+1 < n {
				p.NextLow, p.NextHigh = in.Candles[i+1].Low, in.Candles[i+1].High
			}
			// 1ч / 6ч.
			if h1 > 0 && i+h1 < n {
				p.Fwd1h = float64(dir) * (in.Candles[i+h1].Close/in.Candles[i].Close - 1) * 100
			} else {
				p.Fwd1h = math.NaN()
			}
			if h6 > 0 && i+h6 < n {
				p.Fwd6h = float64(dir) * (in.Candles[i+h6].Close/in.Candles[i].Close - 1) * 100
			} else {
				p.Fwd6h = math.NaN()
			}
			// EOD: последний бар дня; на дневном ТФ — следующий день.
			if e := lastOfDay[dayKey[i]]; stepMins < 1440 && e > i {
				p.FwdEOD = float64(dir) * (in.Candles[e].Close/in.Candles[i].Close - 1) * 100
			} else if stepMins >= 1440 && i+1 < n {
				p.FwdEOD = float64(dir) * (in.Candles[i+1].Close/in.Candles[i].Close - 1) * 100
			} else {
				p.FwdEOD = math.NaN()
			}
			pts = append(pts, p)
		}
	}
	return pts
}

// closesOf — цены закрытия из свечей набора.
func closesOf(cs []strategy.Candle) []float64 {
	out := make([]float64, len(cs))
	for i, c := range cs {
		out[i] = c.Close
	}
	return out
}

// rvolAt — относительный объём бара: объём против медианы предыдущих
// ~2 часов (на 5м — 24 бара, на 60м — 2 бара, минимум 6 значений).
func rvolAt(cs []strategy.Candle, i int) float64 {
	if i < 8 {
		return 0
	}
	back := 360 / 5
	if back < 6 {
		back = 6
	}
	lo := i - back
	if lo < 0 {
		lo = 0
	}
	vals := make([]float64, 0, i-lo)
	for j := lo; j < i; j++ {
		vals = append(vals, cs[j].Volume)
	}
	if len(vals) == 0 {
		return 0
	}
	sort.Float64s(vals)
	med := vals[len(vals)/2]
	if med <= 0 {
		return 0
	}
	return cs[i].Volume / med
}

// turnPmAt — оборот бара в ₽/мин (контекст ликвидности).
func turnPmAt(cs []moex.Candle, i, stepMins int) float64 {
	if i < 0 || i >= len(cs) || stepMins <= 0 {
		return 0
	}
	return float64(cs[i].Volume) * cs[i].Close / float64(stepMins)
}
