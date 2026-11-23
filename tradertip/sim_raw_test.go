package main

// sim_raw_test.go — ВРЕМЕННАЯ диагностическая симуляция (не для коммита — удалить после отчёта).
// Корзинный бэктест по правилам движка на ЛОКАЛЬНЫХ 1-минутных данных ai_strategy_data/raw.
// Атрибуция сделок к состоянию рынка В МОМЕНТ ВХОДА: ширина рынка (доля бумаг выше SMA20
// на 5-м ТФ — движковая метрика) и обороты ленты. Запуск:
// go test -run TestSimBreadth -v . -timeout 40m

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

const rawRootB = "ai_strategy_data/raw"

func loadRaw5m(t *testing.T, ticker string, days int) []moex.Candle {
	t.Helper()
	var all []struct {
		o, h, l, c float64
		v          int
		t          time.Time
	}
	base, _ := time.Parse("2006-01-02", time.Now().AddDate(0, 0, -days).Format("2006-01-02"))
	for d := base; !d.After(time.Now()); d = d.AddDate(0, 0, 1) {
		p := filepath.Join(rawRootB, d.Format("2006/01/02"), ticker+".txt")
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Split(line, "\t")
			if len(f) < 6 {
				continue
			}
			tm, err := time.Parse(time.RFC3339, f[0])
			if err != nil {
				continue
			}
			var o, h, l, c float64
			var v int
			fmt.Sscanf(f[1], "%f", &o)
			fmt.Sscanf(f[2], "%f", &h)
			fmt.Sscanf(f[3], "%f", &l)
			fmt.Sscanf(f[4], "%f", &c)
			fmt.Sscanf(f[5], "%d", &v)
			all = append(all, struct {
				o, h, l, c float64
				v          int
				t          time.Time
			}{o, h, l, c, v, tm})
		}
	}
	bucket := map[time.Time]*moex.Candle{}
	var keys []time.Time
	for _, m := range all {
		k := m.t.Truncate(5 * time.Minute)
		bk, ok := bucket[k]
		if !ok {
			bucket[k] = &moex.Candle{Open: m.o, Close: m.c, High: m.h, Low: m.l, Volume: m.v, Begin: k}
			keys = append(keys, k)
			continue
		}
		bk.Close = m.c
		if m.h > bk.High {
			bk.High = m.h
		}
		if m.l < bk.Low {
			bk.Low = m.l
		}
		bk.Volume += m.v
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Before(keys[j]) })
	out := make([]moex.Candle, 0, len(keys))
	for _, k := range keys {
		out = append(out, *bucket[k])
	}
	return out
}

func TestSimBreadth(t *testing.T) {
	if testing.Short() {
		t.Skip("local historical diagnostic; run explicitly with -run TestSimBreadth -timeout 40m")
	}
	if _, err := os.Stat(rawRootB); err != nil {
		t.Skip("нет локальных raw-данных")
	}
	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	_ = json.Unmarshal(cb, &stocks)
	b, err := os.ReadFile(filepath.Join("data", "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json"))
	if err != nil {
		t.Fatal(err)
	}
	var lm map[string]struct {
		Lot int `json:"lot"`
	}
	_ = json.Unmarshal(b, &lm)

	// Загрузка свечей + SMA20 по каждой бумаге (для ширины рынка)
	candlesByTk := map[string][]moex.Candle{}
	smaByTk := map[string][]float64{}
	for _, s := range stocks {
		candles := loadRaw5m(t, s.Ticker, 40)
		if len(candles) < 500 {
			continue
		}
		sma := make([]float64, len(candles))
		var win []float64
		sum := 0.0
		for i, c := range candles {
			win = append(win, c.Close)
			sum += c.Close
			if len(win) > 20 {
				sum -= win[0]
				win = win[1:]
			}
			if len(win) == 20 {
				sma[i] = sum / 20
			}
		}
		candlesByTk[s.Ticker] = candles
		smaByTk[s.Ticker] = sma
	}
	t.Logf("бумаг с данными: %d", len(candlesByTk))

	// Общая шкала баров — ТОЧНО как RunBasket: конкатенация + сортировка (t, ticker)
	type bar struct {
		t time.Time
		k string
		p float64
		v float64
	}
	var bars []bar
	for _, s := range stocks {
		for _, c := range candlesByTk[s.Ticker] {
			bars = append(bars, bar{c.Begin, s.Ticker, c.Close, float64(c.Volume)})
		}
	}
	sort.Slice(bars, func(i, j int) bool {
		if !bars[i].t.Equal(bars[j].t) {
			return bars[i].t.Before(bars[j].t)
		}
		return bars[i].k < bars[j].k
	})
	byT := map[int64][]int{} // минута unix/60 → индексы баров
	for i, b := range bars {
		byT[b.t.Unix()/60] = append(byT[b.t.Unix()/60], i)
	}
	// Индекс бара ВНУТРИ своей бумаги (для SMA20) и карта (тикер, unix) → barIdx общей шкалы
	ownIdx := map[string]map[int64]int{}
	for tk, cs := range candlesByTk {
		m := map[int64]int{}
		for j, c := range cs {
			m[c.Begin.Unix()] = j
		}
		ownIdx[tk] = m
	}
	// Ширина рынка и медианный оборот ленты для каждой минуты
	breadth := make([]float64, len(bars))
	turnover := make([]float64, len(bars))
	keys := make([]int64, 0, len(byT))
	for k := range byT {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		idxs := byT[k]
		up, tot := 0, 0
		turns := make([]float64, 0, len(idxs))
		for _, i := range idxs {
			tk := bars[i].k
			j, ok := ownIdx[tk][bars[i].t.Unix()]
			if !ok || j >= len(smaByTk[tk]) || smaByTk[tk][j] == 0 {
				continue
			}
			tot++
			if bars[i].p > smaByTk[tk][j] {
				up++
			}
			turns = append(turns, bars[i].p*bars[i].v/5.0) // ₽/мин (бар 5 мин)
		}
		if tot == 0 {
			continue
		}
		sort.Float64s(turns)
		med := turns[len(turns)/2]
		for _, i := range idxs {
			breadth[i] = float64(up) / float64(tot)
			turnover[i] = med
		}
	}

	var bsp []backtest.BasketStock
	for _, s := range stocks {
		candles := candlesByTk[s.Ticker]
		if len(candles) < 500 {
			continue
		}
		lot := lm[s.Ticker].Lot
		if lot <= 0 {
			lot = 1
		}
		bsp = append(bsp, backtest.BasketStock{Ticker: s.Ticker, Lot: lot, Candles: candles, WarmupBars: 240})
	}

	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	riskCfg := risk.Config{PerTradeRisk: 0.008, MaxPosShare: 0.05, MaxShortShare: 0.05, UseVolStop: true, MaxDailyLoss: 0.02}
	p := backtest.BasketParams{
		Initial: 1_000_000,
		Cost:    execution.CostModel{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005},
		Risk:    riskCfg, Trailing: true, MinStopPct: 0.01,
		TakeProfit: true, ManageWinners: true, ManageWinPct: 0.008,
		ScaleOut: true, ScaleFirst: 0.5, Intraday: true,
		GrindPct: 0.003, GrindMins: 30,
		Cooldown: 2, TrendBars: 20, RVOLMin: 0.9, MinScore: 0.75, // НОВЫЙ дефолт live (--min-score 0.75)
		Short: false, Rebalance: true, TrimThresh: 1.5,
		LastEntryMinute: 1080, NoEntryFirstMin: 60,
		MinEntryPrice: 1.0, MinTurnover: 20000, MaxOrderShare: 0.10,
		PanicStopPct: 0.02, MaxVol: 0.2,
		KnifePct: 0.05, PeakPct: 0.12, MinExitProfit: 0.01, EarlyExitLoss: 0.01,
		LossCooldown: 12, MinPositionRub: 1000,
		ContradictThr: 0.35, CompositeGate: 0.15, BounceRelaxGate: 0,
		RvolCompGate: true, RvolCompRvol: 3.0, RvolCompComp: 0,
		MomentumGate: false, BreadthMin: 0.45, VWAPFilter: false,
	}
	res := backtest.RunBasket(ind, bsp, p)
	r := res.Full
	t.Logf("ИТОГ (min-score 0.75): %+.2f%% | B&H %+.2f%% | сделок %d | win %.1f%% | PF %.2f | DD %.1f%%",
		r.TotalRetPct, r.BuyHoldPct, r.Trades, r.WinRate, r.ProfitFactor, r.MaxDrawdown*100)

	type bucketAgg struct {
		n    int
		rub  float64
		wins int
	}
	add := func(m map[string]*bucketAgg, k string, rub float64, win bool) {
		a := m[k]
		if a == nil {
			a = &bucketAgg{}
			m[k] = a
		}
		a.n++
		a.rub += rub
		if win {
			a.wins++
		}
	}
	byBr := map[string]*bucketAgg{}
	byTo := map[string]*bucketAgg{}
	byDay := map[string]*bucketAgg{}
	dayBreadth := map[string][]float64{}
	for _, tr := range res.Trades {
		i := tr.EntryTime
		if i < 0 || i >= len(bars) || turnover[i] <= 0 {
			continue
		}
		rub := tr.ReturnPct * tr.Margin / 100
		br := breadth[i]
		var bk string
		switch {
		case br < 0.30:
			bk = "<30%"
		case br < 0.45:
			bk = "30-45%"
		case br < 0.55:
			bk = "45-55%"
		case br < 0.65:
			bk = "55-65%"
		default:
			bk = ">65%"
		}
		add(byBr, bk, rub, tr.ReturnPct > 0)
		var tk string
		switch {
		case turnover[i] < 30000:
			tk = "<30k₽/мин"
		case turnover[i] < 100000:
			tk = "30-100k"
		case turnover[i] < 1000000:
			tk = "100k-1M"
		default:
			tk = ">1M"
		}
		add(byTo, tk, rub, tr.ReturnPct > 0)
		day := bars[i].t.Format("2006-01-02")
		add(byDay, day, rub, tr.ReturnPct > 0)
		dayBreadth[day] = append(dayBreadth[day], br)
	}
	order := []string{"<30%", "30-45%", "45-55%", "55-65%", ">65%"}
	t.Log("=== P/L сделок по ШИРИНЕ РЫНКА В МОМЕНТ ВХОДА (₽ по номиналу позиции) ===")
	for _, k := range order {
		a := byBr[k]
		if a == nil {
			continue
		}
		t.Logf("  широта %7s: n=%4d win=%3.0f%% P/L %+.0f₽", k, a.n, float64(a.wins)/float64(a.n)*100, a.rub)
	}
	t.Log("=== P/L сделок по ОБОРОТАМ ЛЕНТЫ В МОМЕНТ ВХОДА ===")
	for _, k := range []string{"<30k₽/мин", "30-100k", "100k-1M", ">1M"} {
		a := byTo[k]
		if a == nil {
			continue
		}
		t.Logf("  оборот %10s: n=%4d win=%3.0f%% P/L %+.0f₽", k, a.n, float64(a.wins)/float64(a.n)*100, a.rub)
	}
	t.Log("=== ДНИ, худшие: P/L входов дня + средняя широта в момент входов ===")
	var days []string
	for k := range byDay {
		days = append(days, k)
	}
	sort.Slice(days, func(i, j int) bool { return byDay[days[i]].rub < byDay[days[j]].rub })
	if len(days) > 8 {
		days = days[:8]
	}
	for _, d := range days {
		a := byDay[d]
		mb := 0.0
		for _, v := range dayBreadth[d] {
			mb += v
		}
		mb /= float64(len(dayBreadth[d]))
		t.Logf("  %s: входов %3d, P/L %+.0f₽, ср.широта %.0f%%", d, a.n, a.rub, mb*100)
	}
}
