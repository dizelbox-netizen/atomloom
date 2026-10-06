// Годовой прогон симулятора для системы самонастройки (одноразовый режим
// --tune-sim-days N). Что делает:
//
//  1. Прогоняет корзинный бэктест (internal/backtest.RunBasket) по правилам
//     движка на ЛОКАЛЬНЫХ 1-минутных данных ai_strategy_data/raw за N календарных
//     дней (обычно 365 = год; warmup +40 дней на индикаторы).
//  2. Для каждой симулированной сделки фиксирует контекст входа (час МСК, режим
//     рынка, кластер ликвидности ленты, кластер волатильности) — то же, что
//     tunehist.Enrich делает для живых сделок. ContextSource="sim": архив
//     симуляции физически отделён от живого enriched-архива и в живое окно
//     самоокупаемости НЕ попадает (честность: вердикт «окупается» доказывается
//     только реальной торговлей).
//  3. Пишет артефакты:
//     - data/tune/sim-history/trades/ГГГГ-ММ.json — сделки с контекстом (вход
//       бандита: таблица политик строится по году, а не по месяцу);
//     - data/tune/sim-history.json — сводка для карточки «По истории» на
//       /auto-tune: год P/L/PF/сделок + статистика скользящих 20-дневных окон
//       (доля окупающихся, медиана, худшее окно);
//     - data/tune/tune-config-sim.json — bootstrap-таблица по году (статус
//       bootstrap-proposed-sim); провайдер при старте предпочитает её
//       tune-config.json, если файл есть (см. NewLiveProvider).
//
// Время: год ≈ 2–3 часа (чтение ~15 ГБ raw-баров); 2 недели ≈ 5 минут.

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/regime"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

const simRawRoot = "ai_strategy_data/raw"

// simDayCandles — 1-минутные raw-бары тикера, агрегированные в 5-минутные свечи.
func simDayCandles(ticker string, days int) []moex.Candle {
	type minute struct {
		o, h, l, c float64
		v          int
		t          time.Time
	}
	base, _ := time.Parse("2006-01-02", time.Now().AddDate(0, 0, -days).Format("2006-01-02"))
	var all []minute
	for d := base; !d.After(time.Now()); d = d.AddDate(0, 0, 1) {
		p := filepath.Join(simRawRoot, d.Format("2006/01/02"), ticker+".txt")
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
			var m minute
			m.t = tm
			fmt.Sscanf(f[1], "%f", &m.o)
			fmt.Sscanf(f[2], "%f", &m.h)
			fmt.Sscanf(f[3], "%f", &m.l)
			fmt.Sscanf(f[4], "%f", &m.c)
			fmt.Sscanf(f[5], "%d", &m.v)
			all = append(all, m)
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

// simHistory — сводка для карточки «По истории (симуляция)» на /auto-tune.
type simHistory struct {
	BuiltAt  string   `json:"builtAt"`
	From     string   `json:"from"` // первый торговый день в прогоне
	To       string   `json:"to"`   // последний
	Days     int      `json:"days"` // торговых дней
	Trades   int      `json:"trades"`
	PnL      float64  `json:"pnl"`      // суммарный NET P/L, ₽ (номинал 1М ₽)
	PF       float64  `json:"pf"`       // profit factor сделок
	Win      float64  `json:"win"`      // % прибыльных
	MaxDD    float64  `json:"maxDD"`    // просадка кривой дневных P/L, ₽
	WindowsN int      `json:"windowsN"` // скользящих 20-дневных окон
	OkPct    float64  `json:"okPct"`    // % окон с P/L≥0 и PF≥1 («окупается»)
	Median   float64  `json:"median"`   // медианный P/L окна, ₽
	WorstPnl float64  `json:"worstPnl"` // худшее окно, ₽
	WorstPF  float64  `json:"worstPF"`  // PF худшего окна
	Daily    []simDay `json:"daily"`    // кривая по дням (для графика, если понадобится)
}

type simDay struct {
	Day string  `json:"day"`
	PnL float64 `json:"pnl"`
	N   int     `json:"n"`
}

// runTuneSim — основной сценарий флага --tune-sim-days.
func runTuneSim(dataRoot string, days int) error {
	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	_ = json.Unmarshal(cb, &stocks)
	lots := map[string]int{}
	if b, err := os.ReadFile(filepath.Join(dataRoot, "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json")); err == nil {
		var lm map[string]struct {
			Lot int `json:"lot"`
		}
		if json.Unmarshal(b, &lm) == nil {
			for tk, m := range lm {
				lots[tk] = m.Lot
			}
		}
	}

	// Свечи + приращённые ряды цен (для волы/режима на входе).
	type stockData struct {
		closes []float64 // накопленный ряд 5-минутных закрытий
	}
	candlesByTk := map[string][]moex.Candle{}
	smaByTk := map[string][]float64{}
	series := map[string]*stockData{}
	for _, s := range stocks {
		candles := simDayCandles(s.Ticker, days+40) // warmup 40 дней на SMA20/индикаторы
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
		cl := make([]float64, len(candles))
		for i, c := range candles {
			cl[i] = c.Close
		}
		series[s.Ticker] = &stockData{closes: cl}
	}
	log.Printf("[tune-sim] бумаг с данными: %d, дней %d", len(candlesByTk), days)

	// Общая шкала баров (конкатенация + сортировка) — как в RunBasket.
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
	byT := map[int64][]int{}
	for i, b := range bars {
		byT[b.t.Unix()/60] = append(byT[b.t.Unix()/60], i)
	}
	ownIdx := map[string]map[int64]int{}
	for tk, cs := range candlesByTk {
		m := map[int64]int{}
		for j, c := range cs {
			m[c.Begin.Unix()] = j
		}
		ownIdx[tk] = m
	}
	// Ширина рынка и медианный оборот ленты на каждую минуту (как в движке).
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
			turns = append(turns, bars[i].p*bars[i].v/5.0)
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
		lot := lots[s.Ticker]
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
		Cooldown: 2, TrendBars: 20, RVOLMin: 0.9, MinScore: 0.75,
		Short: false, Rebalance: true, TrimThresh: 1.5,
		LastEntryMinute: 1080, NoEntryFirstMin: 60,
		MinEntryPrice: 1.0, MinTurnover: 20000, MaxOrderShare: 0.10,
		PanicStopPct: 0.02, MaxVol: 0.2,
		StopVetoComp: 0.3, StopVetoDepth: 0.3,
		KnifePct: 0.05, PeakPct: 0.12, MinExitProfit: 0.01, EarlyExitLoss: 0.01,
		LossCooldown: 12, MinPositionRub: 1000,
		ContradictThr: 0.35, CompositeGate: 0.15, BounceRelaxGate: 0,
		RvolCompGate: true, RvolCompRvol: 3.0, RvolCompComp: 0,
		MomentumGate: false, BreadthMin: 0.45, VWAPFilter: false,
	}
	res := backtest.RunBasket(ind, bsp, p)
	r := res.Full
	log.Printf("[tune-sim] прогон завершён: %+.1f%% капитала, сделок %d, PF %.2f, DD %.1f%%",
		r.TotalRetPct, r.Trades, r.ProfitFactor, r.MaxDrawdown*100)

	// Сделки с контекстом входа (те же поля, что даёт tunehist.Enrich для живых).
	var all []trades.Trade
	for _, tr := range res.Trades {
		i := tr.EntryTime
		if i < 0 || i >= len(bars) || turnover[i] <= 0 {
			continue
		}
		j, ok := ownIdx[tr.Ticker][bars[i].t.Unix()]
		if !ok {
			continue
		}
		sd := series[tr.Ticker]
		entryT, exitT := bars[i].t, bars[i].t
		if tr.ExitTime >= 0 && tr.ExitTime < len(bars) {
			exitT = bars[tr.ExitTime].t
		}
		vol := 0.0
		regimeStr := ""
		if sd != nil && len(sd.closes) > 30 {
			cut := sd.closes[:j+1]
			vol = strategy.RecentVol(cut) * 100
			if rg := regime.Detect(cut); rg.Mode != regime.Unknown {
				regimeStr = rg.Mode.String()
			}
		}
		pnl := tr.ReturnPct * tr.Margin / 100
		all = append(all, trades.Trade{
			Ticker:     tr.Ticker,
			EntryPrice: 1, ExitPrice: 1,
			EntryTime: entryT.Format(time.RFC3339),
			ExitTime:  exitT.Format(time.RFC3339),
			PnL:       pnl, PnLPct: tr.ReturnPct,
			Reason:        "симуляция",
			Regime:        regimeStr,
			Vol:           vol,
			EntryTurnover: turnover[i],
			EntryBreadth:  breadth[i],
			ContextSource: "sim",
			IsShort:       tr.Short,
			Win:           tr.ReturnPct > 0,
		})
	}

	// Кривая по дням и скользящие 20-дневные окна.
	byDay := map[string]*simDay{}
	for k := range all {
		day := all[k].EntryTime[:10]
		d := byDay[day]
		if d == nil {
			d = &simDay{Day: day}
			byDay[day] = d
		}
		d.PnL += all[k].PnL
		d.N++
	}
	var dayList []string
	for k := range byDay {
		dayList = append(dayList, k)
	}
	sort.Strings(dayList)
	var pnls []float64
	for _, day := range dayList {
		pnls = append(pnls, byDay[day].PnL)
	}

	h := simHistory{BuiltAt: time.Now().Format(time.RFC3339), Trades: len(all)}
	if len(dayList) > 0 {
		h.From, h.To, h.Days = dayList[0], dayList[len(dayList)-1], len(dayList)
	}
	grossWin, grossLoss := 0.0, 0.0
	wins := 0
	for _, tr := range all {
		if tr.PnL >= 0 {
			grossWin += tr.PnL
			wins++
		} else {
			grossLoss -= tr.PnL
		}
	}
	if grossLoss > 0 {
		h.PF = grossWin / grossLoss
	}
	if len(all) > 0 {
		h.Win = 100 * float64(wins) / float64(len(all))
	}
	h.PnL = 0
	for _, v := range pnls {
		h.PnL += v
	}
	// Просадка кумулятивной кривой дневных P/L.
	peak, dd := 0.0, 0.0
	run := 0.0
	for _, v := range pnls {
		run += v
		if run > peak {
			peak = run
		}
		if peak-run > dd {
			dd = peak - run
		}
	}
	h.MaxDD = dd
	// Окна: каждые подряд идущие 20 торговых дней.
	const win = tune.RollingWindow
	if len(pnls) >= win {
		okw := 0
		var med []float64
		worstPnl, worstPF := math.Inf(1), math.Inf(1)
		for i := 0; i+win <= len(pnls); i++ {
			w := pnls[i : i+win]
			sum := 0.0
			gw, gl := 0.0, 0.0
			for _, v := range w {
				sum += v
				if v >= 0 {
					gw += v
				} else {
					gl -= v
				}
			}
			pf := math.Inf(1)
			if gl > 0 {
				pf = gw / gl
			}
			if sum >= 0 && pf >= tune.PFFloor {
				okw++
			}
			med = append(med, sum)
			if sum < worstPnl {
				worstPnl = sum
			}
			if pf < worstPF {
				worstPF = pf
			}
		}
		h.WindowsN = len(med)
		h.OkPct = 100 * float64(okw) / float64(len(med))
		sort.Float64s(med)
		h.Median = med[len(med)/2]
		h.WorstPnl, h.WorstPF = worstPnl, worstPF
	}
	for _, day := range dayList {
		h.Daily = append(h.Daily, *byDay[day])
	}

	// Артефакт 1: сделки с контекстом (группировка по месяцам).
	tradesDir := filepath.Join(dataRoot, "tune", "sim-history", "trades")
	if err := os.MkdirAll(tradesDir, 0o755); err != nil {
		return err
	}
	byMonth := map[string][]trades.Trade{}
	for _, tr := range all {
		m := tr.EntryTime[:7]
		byMonth[m] = append(byMonth[m], tr)
	}
	months := make([]string, 0, len(byMonth))
	for m := range byMonth {
		months = append(months, m)
	}
	sort.Strings(months)
	for _, m := range months {
		path := filepath.Join(tradesDir, m+".json")
		b, err := json.Marshal(byMonth[m])
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			return err
		}
	}
	// Артефакт 2: сводка для карточки.
	sumPath := filepath.Join(dataRoot, "tune", "sim-history.json")
	b, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(sumPath, b, 0o644); err != nil {
		return err
	}
	// Артефакт 3: bootstrap-таблица по году (seeds бандита).
	tbl := tune.BuildTable(all, tune.DefaultBootstrap)
	tbl.Status = "bootstrap-proposed-sim"
	cfgPath := filepath.Join(dataRoot, "tune", "tune-config-sim.json")
	if err := tbl.SaveJSON(cfgPath); err != nil {
		return err
	}
	log.Printf("[tune-sim] артефакты: %s (%d сделок), %s, %s (%d ячеек, %d осей)",
		tradesDir, len(all), sumPath, cfgPath, len(tbl.Cells), len(tbl.Axes))
	log.Printf("[tune-sim] по истории: P/L %+.0f₽, PF %.2f, win %.0f%%, DD %.0f₽; окон 20д: %d, окупается %.0f%%, медиана %+.0f₽, худшее %+.0f₽ (PF %.2f)",
		h.PnL, h.PF, h.Win, h.MaxDD, h.WindowsN, h.OkPct, h.Median, h.WorstPnl, h.WorstPF)
	return nil
}
