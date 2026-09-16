package backtest

// Файл cross.go — кросс-секционный long-short по относительной силе (отдельный класс
// альфы: состояние ВСЕГО списка, а не один тикер). Каждые Rebalance баров ранжируем бумаги
// по накопленной доходности за Lookback баров, держим TopK сильнейших (лонг) и BottomK
// слабейших (шорт, при включении), перевзвешиваем. Классическая "cross-sectional momentum".

import (
	"math"
	"sort"
	"time"

	"tradertip/internal/moex"
)

// CSCfg — параметры кросс-секционного прогона.
type CSCfg struct {
	Lookback      int     // баров для расчёта силы (trailing return); 0 → 20
	Rebalance     int     // через сколько баров ребаланс; 0 → 5
	TopK          int     // сколько сильнейших держать в лонге; 0 → 5
	BottomK       int     // сколько слабейших держать в шорте; 0 → без шортов
	LongW         float64 // доля капитала в лонге; <=0 → 0.5
	ShortW        float64 // доля капитала в шорте; <=0 → 0.5
	CommissionPct float64 // издержки на один (вход или выход)
	SpreadPct     float64
	SlippagePct   float64
	Initial       float64
}

// RunCrossSectional — кросс-секционный long-short по свечам списка бумаг.
// Возвращает отчёт (капитал, B&H, сделки, просадку, Sharpe).
func RunCrossSectional(stocks []BasketStock, cfg CSCfg) *Result {
	if cfg.Lookback <= 0 {
		cfg.Lookback = 20
	}
	if cfg.Rebalance <= 0 {
		cfg.Rebalance = 5
	}
	if cfg.TopK <= 0 {
		cfg.TopK = 5
	}
	if cfg.LongW <= 0 {
		cfg.LongW = 0.5
	}
	if cfg.ShortW <= 0 {
		cfg.ShortW = 0.5
	}
	if cfg.Initial <= 0 {
		cfg.Initial = 100_000
	}
	costPct := cfg.CommissionPct + cfg.SpreadPct + cfg.SlippagePct

	// Единая шкала времени: все бары по (t, ticker).
	type bar struct {
		t time.Time
		k string
		p float64
	}
	var bars []bar
	firstP := map[string]float64{}
	lastP := map[string]float64{}
	for _, s := range stocks {
		if len(s.Candles) == 0 {
			continue
		}
		firstP[s.Ticker] = s.Candles[0].Close
		lastP[s.Ticker] = s.Candles[len(s.Candles)-1].Close
		for _, c := range s.Candles {
			bars = append(bars, bar{c.Begin, s.Ticker, c.Close})
		}
	}
	if len(bars) == 0 {
		return &Result{Full: Report{Label: "cross", Capital: cfg.Initial}}
	}
	sort.Slice(bars, func(i, j int) bool {
		if !bars[i].t.Equal(bars[j].t) {
			return bars[i].t.Before(bars[j].t)
		}
		return bars[i].k < bars[j].k
	})

	// Уникальные слоты времени.
	slots := make([]time.Time, 0, 64)
	for _, b := range bars {
		if len(slots) == 0 || !b.t.Equal(slots[len(slots)-1]) {
			slots = append(slots, b.t)
		}
	}
	// Цена тикера в слоте (несёт последнюю известную цену, если баров нет).
	priceAtSlot := make([]map[string]float64, len(slots))
	carry := map[string]float64{}
	// Заполняем priceAtSlot: для каждого слота копируем carry (после групп баров слота).
	idx := 0
	for si := range slots {
		for idx < len(bars) && bars[idx].t.Equal(slots[si]) {
			carry[bars[idx].k] = bars[idx].p
			idx++
		}
		m := make(map[string]float64, len(carry))
		for k, v := range carry {
			m[k] = v
		}
		priceAtSlot[si] = m
	}

	equity := cfg.Initial
	peak := equity
	maxDD := 0.0
	var trades, wins int
	rets := make([]float64, 0, len(slots))

	// Держимые позиции: ticker → (isLong, weight).
	type pos struct {
		isLong bool
		w      float64 // вес на капитал (сумма = 1 * норм.)
	}
	held := map[string]pos{}
	entry := map[string]float64{}

	for si := range slots {
		if si == 0 {
			continue
		}
		// Ребаланс: закрываем и открываем новые позиции по силе за Lookback.
		if si >= cfg.Lookback && (si-cfg.Lookback)%cfg.Rebalance == 0 {
			// издержки на оборот (закрыли + открыли).
			turnover := 0.0
			for _, p := range held {
				turnover += math.Abs(p.w)
			}
			equity -= equity * turnover * costPct
			// закрытые позиции: считаем сделки и исход удержания от предыдущего входа.
			for t, p := range held {
				if pri, ok := priceAtSlot[si][t]; ok && entry[t] > 0 {
					trades++
					if p.isLong && pri > entry[t] || !p.isLong && pri < entry[t] {
						wins++
					}
				}
			}
			held = map[string]pos{}
			entry = map[string]float64{}

			// Сила: trailing return за Lookback.
			type rk struct {
				k string
				r float64
			}
			var ranked []rk
			for t, prNow := range priceAtSlot[si] {
				prPrev, ok := priceAtSlot[si-cfg.Lookback][t]
				if !ok || prPrev <= 0 {
					continue
				}
				ranked = append(ranked, rk{t, prNow/prPrev - 1})
			}
			sort.Slice(ranked, func(i, j int) bool { return ranked[i].r < ranked[j].r })
			n := len(ranked)
			if n < 2 {
				continue
			}
			// Лонг: сильнейшие TopK.
			var longs []rk
			if cfg.TopK < n {
				longs = ranked[n-cfg.TopK:]
			} else {
				longs = ranked
			}
			// Шорт: слабейшие BottomK.
			var shorts []rk
			if cfg.BottomK > 0 {
				if cfg.BottomK >= n {
					shorts = ranked
				} else {
					shorts = ranked[:cfg.BottomK]
				}
			}
			lw := cfg.LongW / float64(len(longs))
			if len(longs) > 0 {
				for _, r := range longs {
					pri := priceAtSlot[si][r.k]
					held[r.k] = pos{true, lw}
					entry[r.k] = pri
				}
			}
			if len(shorts) > 0 {
				sw := cfg.ShortW / float64(len(shorts))
				for _, r := range shorts {
					pri := priceAtSlot[si][r.k]
					held[r.k] = pos{false, sw}
					entry[r.k] = pri
				}
			}
			continue
		}
		// Промежуточный слот: портфель-доходность с прошлого слота.
		prev := priceAtSlot[si-1]
		cur := priceAtSlot[si]
		pr := 0.0
		for t, p := range held {
			p0, ok0 := prev[t]
			p1, ok1 := cur[t]
			if !ok0 || !ok1 || p0 <= 0 {
				continue
			}
			r := p1/p0 - 1
			if p.isLong {
				pr += p.w * r
			} else {
				pr += p.w * (-r)
			}
		}
		equity *= (1 + pr)
		rets = append(rets, pr)
		if equity > peak {
			peak = equity
		}
		if dd := (peak - equity) / peak; dd > maxDD {
			maxDD = dd
		}
	}

	// Buy&Hold равновесной корзины за период (по тикерам со сквозными ценами).
	bhN, bhAcc := 0, 0.0
	for t := range firstP {
		if lp, ok := lastP[t]; ok {
			fp := firstP[t]
			if fp > 0 {
				bhN++
				bhAcc += lp/fp - 1
			}
		}
	}

	report := Report{
		Label:       "cross",
		Capital:     equity,
		TotalRetPct: (equity/cfg.Initial - 1) * 100,
		BuyHoldPct:  ter(bhN > 0, bhAcc/float64(bhN)) * 100,
		Trades:      trades,
		Wins:        wins,
		MaxDrawdown: maxDD,
		Sharpe:      sliceSharpe(rets),
		WinRate:     ter(trades > 0, float64(wins)/float64(trades)) * 100,
	}
	if report.MaxDrawdown > 0 {
		report.Calmar = (report.TotalRetPct / 100) / report.MaxDrawdown
	}
	return &Result{Full: report}
}

// CrossOnRange — прогон RunCrossSectional по поддиапазону [startFrac; endFrac)
// временного интервала КАЖДОЙ бумаги (0..1). Нужен для честного out-of-sample:
// тот же конфиг проверяем на ранней и поздней половинах истории, чтобы не поверить
// подбору lookback по всему окну сразу (in-sample селекция).
func CrossOnRange(stocks []BasketStock, cfg CSCfg, startFrac, endFrac float64) *Result {
	cut := make([]BasketStock, 0, len(stocks))
	for _, s := range stocks {
		if len(s.Candles) == 0 {
			continue
		}
		t0 := s.Candles[0].Begin
		t1 := s.Candles[len(s.Candles)-1].Begin
		span := t1.Sub(t0)
		if span <= 0 {
			continue
		}
		lo := t0.Add(time.Duration(float64(span) * startFrac))
		hi := t0.Add(time.Duration(float64(span) * endFrac))
		var c []moex.Candle
		for _, cc := range s.Candles {
			if !cc.Begin.Before(lo) && cc.Begin.Before(hi) {
				c = append(c, cc)
			}
		}
		if len(c) > 0 {
			copied := s
			copied.Candles = c
			cut = append(cut, copied)
		}
	}
	return RunCrossSectional(cut, cfg)
}

func ter(cond bool, a float64) float64 {
	if cond {
		return a
	}
	return 0
}

// sliceSharpe — годовая Sharpe по периодическим доходностям (грубая).
func sliceSharpe(rets []float64) float64 {
	if len(rets) < 2 {
		return 0
	}
	m, v := 0.0, 0.0
	for _, r := range rets {
		m += r
	}
	m /= float64(len(rets))
	for _, r := range rets {
		v += (r - m) * (r - m)
	}
	v /= float64(len(rets) - 1)
	sd := math.Sqrt(v)
	if sd <= 0 {
		return 0
	}
	return m / sd * math.Sqrt(252)
}

var _ = moex.Candle{} // пакет пока используется транзитивно; оставляем импорт явным
