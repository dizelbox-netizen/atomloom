package backtest

// Файл overnight.go — декомпозиция доходности на overnight (закрытие → следующее
// открытие) и intraday (открытие → закрытие). Мировой документированный эффект:
// акционерная премия и моментум концентрируются в overnight-части, а внутридневная
// часть слаба/значимо меньше. Если на MOEX это так и стабильно — инвестабельный
// сигнал без подбора конфигов (просто держим только overnight). Структурно это
// ДРУГОЙ класс альфы: микроструктура границ сессий, а не тренд/моментум по close.

import (
	"sort"
	"time"

	"tradertip/internal/moex"
)

// OVResult — результаты декомпозиции (капитал из Initial с компаундом дневных
// кросс-секционных средних по вселенной).
type OVResult struct {
	Label      string
	Initial    float64
	OverCap    float64 // капитал, если держать только overnight (close→open) каждый день
	IntrCap    float64 // капитал, если держать только intraday (open→close) каждый день
	FullCap    float64 // buy&hold обоих компонентов подряд
	OverRetPct float64
	IntrRetPct float64
	FullRetPct float64
	// Net — та же стратегия за вычетом издержек на полный ежедневный оборот
	// (2 сделки × costPct на единицу капитала в день: overnight и intraday требуют
	// торговли каждый день, чтобы изолировать компонент доходности).
	OverNetPct  float64
	IntrNetPct  float64
	CostPct     float64 // суммарные издержки на ОДНУ сделку (комиссия+спред+скольжение)
	OverSharpe  float64
	IntrSharpe  float64
	OverDD      float64
	IntrDD      float64
	OverWinRate float64 // доля дней, когда overnight среднее > intraday среднее
	NDays       int
	Years       float64
}

// RangeSlice — подмножество бумаг, у каждой оставлены свечи в долях [a;b) её
// временного интервала (0..1). Нужно для честного out-of-sample раскола.
func RangeSlice(stocks []BasketStock, a, b float64) []BasketStock {
	out := make([]BasketStock, 0, len(stocks))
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
		lo := t0.Add(time.Duration(float64(span) * a))
		hi := t0.Add(time.Duration(float64(span) * b))
		var c []moex.Candle
		for _, cc := range s.Candles {
			if !cc.Begin.Before(lo) && cc.Begin.Before(hi) {
				c = append(c, cc)
			}
		}
		if len(c) > 0 {
			copied := s
			copied.Candles = c
			out = append(out, copied)
		}
	}
	return out
}

// RunOvernight — кросс-секционная overnight/intraday декомпозиция.
// costPct — суммарные издержки на одну сделку (комиссия+спред+скольжение);
// 0 — без издержек (только gross).
func RunOvernight(stocks []BasketStock, initial, costPct float64) *OVResult {
	if initial <= 0 {
		initial = 100_000
	}
	r := &OVResult{Label: "overnight", Initial: initial, CostPct: costPct}

	// per-date: сумма и счётчики overnight/intraday доходностей по всем бумагам.
	type acc struct {
		overSum, intrSum float64
		overN, intrN     int
	}
	day := map[int64]*acc{}
	var dates []int64
	addDay := func(k int64) *acc {
		a, ok := day[k]
		if !ok {
			a = &acc{}
			day[k] = a
			dates = append(dates, k)
		}
		return a
	}
	for _, s := range stocks {
		c := s.Candles
		if len(c) < 2 {
			continue
		}
		// свечи отсортированы по Begin (гарантировано источником); overnight — close[b-1]→open[b].
		for i := 1; i < len(c); i++ {
			prev, cur := c[i-1], c[i]
			if prev.Close <= 0 || cur.Open <= 0 || cur.Close <= 0 {
				continue
			}
			k := cur.Begin.Unix() / 86400
			a := addDay(k)
			a.overSum += cur.Open/prev.Close - 1
			a.overN++
			a.intrSum += cur.Close/cur.Open - 1
			a.intrN++
		}
	}
	if len(dates) == 0 {
		return r
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i] < dates[j] })

	overZ, intrZ := initial, initial
	fullZ := initial
	// net: за вычетом издержек на полный ежедневный оборот (2 сделки × costPct).
	overNZ, intrNZ := initial, initial
	overPeak, intrPeak := initial, initial
	overDD, intrDD := 0.0, 0.0
	var overRe, intrRe []float64
	dO, dI := 0, 0 // дни когда overnight>0, intr>0 (для winrate сравнения)

	for _, k := range dates {
		a := day[k]
		if a.overN == 0 || a.intrN == 0 {
			continue
		}
		o := a.overSum / float64(a.overN)
		it := a.intrSum / float64(a.intrN)
		overZ *= 1 + o
		intrZ *= 1 + it
		fullZ *= (1 + o) * (1 + it)
		// ежедневный полный оборот: overnight требует вход и выход каждый день.
		overNZ *= (1 + o) * (1 - 2*costPct)
		intrNZ *= (1 + it) * (1 - 2*costPct)
		overRe = append(overRe, o)
		intrRe = append(intrRe, it)
		if o > it {
			dO++
		} else if it > o {
			dI++
		}
		if overZ > overPeak {
			overPeak = overZ
		}
		if intrZ > intrPeak {
			intrPeak = intrZ
		}
		if dd := (overPeak - overZ) / overPeak; dd > overDD {
			overDD = dd
		}
		if dd := (intrPeak - intrZ) / intrPeak; dd > intrDD {
			intrDD = dd
		}
	}

	r.OverCap, r.IntrCap, r.FullCap = overZ, intrZ, fullZ
	r.OverRetPct = (overZ/initial - 1) * 100
	r.IntrRetPct = (intrZ/initial - 1) * 100
	r.FullRetPct = (fullZ/initial - 1) * 100
	r.OverNetPct = (overNZ/initial - 1) * 100
	r.IntrNetPct = (intrNZ/initial - 1) * 100
	r.OverSharpe = sliceSharpe(overRe)
	r.IntrSharpe = sliceSharpe(intrRe)
	r.OverDD, r.IntrDD = overDD, intrDD
	r.NDays = len(overRe)
	if len(dates) > 1 {
		span := time.Duration(dates[len(dates)-1]-dates[0]) * 24 * time.Hour
		r.Years = span.Hours() / 24 / 365.25
	}
	n := dO + dI
	if n > 0 {
		r.OverWinRate = float64(dO) / float64(n) * 100
	}
	return r
}

// WeekdayOV — overnight-стратегия, привязанная к конкретному дню недели.
// NetCap: держим с закрытия дня W до открытия следующего дня, раз в неделю
// (оборот в 5 раз меньше ежедневного) → издержки 2×costPct за одну недельную сделку.
type WeekdayOV struct {
	Weekday  string
	GrossPct float64 // компаунд overnight-доходностей только по дням W (без издержек)
	NetPct   float64 // с издержками на одну недельную сделку
	NDays    int
}

// RunOvernightByWeekday — разбивка overnight по дням недели. Показывает, где
// концентрируется ночная доходность и переживает ли недельная селекция издержки.
func RunOvernightByWeekday(stocks []BasketStock, initial, costPct float64) []WeekdayOV {
	if initial <= 0 {
		initial = 100_000
	}
	// Агрегируем по УНИКАЛЬНОЙ дате: кросс-секционная средняя overnight по бумагам
	// за сессию дня (именно это берёт портфель, торгуя раз в этот день недели).
	type dacc struct {
		wd  int
		sum float64
		n   int
	}
	perDate := map[int64]*dacc{}
	for _, s := range stocks {
		c := s.Candles
		if len(c) < 2 {
			continue
		}
		for i := 1; i < len(c); i++ {
			prev, cur := c[i-1], c[i]
			if prev.Close <= 0 || cur.Open <= 0 {
				continue
			}
			k := cur.Begin.Unix() / 86400
			a, ok := perDate[k]
			if !ok {
				a = &dacc{wd: int(cur.Begin.Weekday())}
				perDate[k] = a
			}
			a.sum += cur.Open/prev.Close - 1
			a.n++
		}
	}
	// per weekday: средняя overnight за каждое вхождение (по дате), компаунд.
	type wacc struct {
		means []float64
	}
	var wm [7]wacc
	for _, a := range perDate {
		if a.n == 0 {
			continue
		}
		wm[a.wd].means = append(wm[a.wd].means, a.sum/float64(a.n))
	}
	names := [7]string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"}
	out := make([]WeekdayOV, 0, 7)
	for wd := 0; wd < 7; wd++ {
		m := wm[wd].means
		if len(m) == 0 {
			continue
		}
		gross, net := initial, initial
		for _, mv := range m {
			gross *= 1 + mv
			net *= (1 + mv) * (1 - 2*costPct)
		}
		out = append(out, WeekdayOV{
			Weekday:  names[wd],
			GrossPct: (gross/initial - 1) * 100,
			NetPct:   (net/initial - 1) * 100,
			NDays:    len(m),
		})
	}
	return out
}
