package main

// Загрузка данных для слоёного оптимизатора (06.10.2026): raw 1-мин → 5-м свечи,
// реплей нейросети, шкала времени, срезы walk-forward фолдов.

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

type optimizerMarketInputs struct {
	rawDir    string
	lotCache  string
	asOf      time.Time
	checksums map[string]string
}

type optLoaded struct {
	ticker  string
	lot     int
	candles []moex.Candle
	minutes []aistrat.Bar
	volume  float64
	aiArr   []float64
}

// optLoadData — параллельная загрузка (I/O — 2 воркера, реплей ИИ — 2 воркера,
// паузы 5 мс: не душим диск/CPU живого цикла; паттерны грида).
func optLoadData(ctx context.Context, d *dashboard, days int, ai *aistrat.AIStrategy, note func(string)) ([]optLoaded, []string) {
	var stocks []Stock
	inputs := d.optMarket
	if d.optArchive != nil {
		stocks, inputs, ai = d.optArchive.stocks, d.optArchive.market, nil
	} else {
		stocks = d.tradingStocks()
	}
	if len(stocks) == 0 {
		return nil, []string{"Не задан список акций для исторического расчёта."}
	}
	if inputs.rawDir == "" || days <= 0 || days > 3660 {
		return nil, []string{"Нужен каталог свечей и период от 1 до 3660 календарных дней."}
	}
	at := inputs.asOf
	if at.IsZero() {
		at = time.Now()
	}
	day := at.In(optMSK)
	until := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, optMSK)
	from := until.AddDate(0, 0, -days)
	source := rawSource{root: inputs.rawDir, checksums: inputs.checksums}
	lots := loadLotsFromFigiCache(inputs.lotCache)
	var uni []optLoaded
	var warnings []string
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	for _, s := range stocks {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(stock Stock) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			tk := stock.Ticker
			bars, err := source.Candles(ctx, tk, 1, from, until.Add(-time.Nanosecond))
			if err != nil {
				mu.Lock()
				warnings = append(warnings, fmt.Sprintf("%s: %v", tk, err))
				mu.Unlock()
				return
			}
			minutes := make([]aistrat.Bar, 0, len(bars))
			for _, bar := range bars {
				minutes = append(minutes, aistrat.Bar{Time: bar.Begin, Open: bar.Open, High: bar.High, Low: bar.Low, Close: bar.Close, Volume: float64(bar.Volume)})
			}
			candles := aggregate5mBars(minutes)
			if len(candles) == 0 {
				mu.Lock()
				warnings = append(warnings, tk+": нет полных пятиминутных свечей")
				mu.Unlock()
				return
			}
			vol := 0.0
			for _, c := range candles {
				// Оборот в РУБЛЯХ (не число акций): иначе в топ по «объёму»
				// попадают копеечные бумаги с ценой 0.004–0.05 ₽ (TGKA/FEES) —
				// документированный класс убытков (спред/комиссия съедают ход).
				vol += float64(c.Volume) * c.Close
			}
			lot := stock.Lot
			if lot == 0 {
				lot = lots[tk]
			}
			mu.Lock()
			uni = append(uni, optLoaded{ticker: tk, lot: lot, candles: candles, minutes: minutes, volume: vol})
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
		}(s)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, nil
	}
	sort.Strings(warnings)
	if d.optArchive != nil && len(warnings) > 0 {
		return nil, warnings
	}
	// Universe ranking/truncation happens after development boundaries exist.
	sort.Slice(uni, func(i, j int) bool { return uni[i].ticker < uni[j].ticker })
	if ai != nil {
		done := int32(0)
		var wgAI sync.WaitGroup
		aiSem := make(chan struct{}, 2)
		var aiMu sync.Mutex
		for i := range uni {
			wgAI.Add(1)
			go func(idx int) {
				defer wgAI.Done()
				aiSem <- struct{}{}
				defer func() { <-aiSem }()
				u := uni[idx] // слайс мутируется только до этой точки
				arr := aiSignalsFromMinutes(ai, u.ticker, u.minutes, u.candles)
				aiMu.Lock()
				uni[idx].aiArr = arr
				aiMu.Unlock()
				atomic.AddInt32(&done, 1)
				note(fmt.Sprintf("нейросеть: %s (%d/%d)", u.ticker, atomic.LoadInt32(&done), len(uni)))
				time.Sleep(5 * time.Millisecond)
			}(i)
		}
		wgAI.Wait()
	}
	return uni, warnings
}

// optTimeline — глобальная шкала баров и список торговых дней (как у грида).
func optTimeline(bsp []backtest.BasketStock) ([]string, []time.Time) {
	barT := make([]time.Time, 0, 1<<20)
	for _, s := range bsp {
		for _, c := range s.Candles {
			barT = append(barT, c.Begin)
		}
	}
	sort.Slice(barT, func(i, j int) bool { return barT[i].Before(barT[j]) })
	daySet := map[string]bool{}
	var dayList []string
	for _, t := range barT {
		dd := t.In(optMSK).Format("2006-01-02")
		if !daySet[dd] {
			daySet[dd] = true
			dayList = append(dayList, dd)
		}
	}
	sort.Strings(dayList)
	return dayList, barT
}

// optFoldSlice is development only. Callers that intentionally diagnose a
// combined interval must request optCombinedSlice explicitly.
func optFoldSlice(bsp []backtest.BasketStock, f wfFold, warmup int) []backtest.BasketStock {
	s, err := optWindowSlice(bsp, f.OptStart, f.OptEnd, warmup)
	if err != nil {
		return nil
	}
	return s
}
func optCombinedSlice(bsp []backtest.BasketStock, f wfFold, warmup int) []backtest.BasketStock {
	s, err := optWindowSlice(bsp, f.OptStart, f.ValEnd, warmup)
	if err != nil {
		return nil
	}
	return s
}

// Global indices match Basket's (timestamp,ticker) order. Empty cells are
// foreign instruments, never a fabricated future date. Dates are when the
// complete execution window becomes observable, in Moscow time.
type optOutcomeTime struct{ Ticker, Day string }

func optDayOfTimes(bsp []backtest.BasketStock) []optOutcomeTime {
	type clock struct {
		at        time.Time
		ticker    string
		available time.Time
	}
	var bars []clock
	for _, s := range bsp {
		for _, c := range s.Candles {
			bars = append(bars, clock{c.Begin, s.Ticker, c.Begin.Add(time.Duration(s.IntervalMinutes) * time.Minute)})
		}
	}
	sort.Slice(bars, func(i, j int) bool {
		if !bars[i].at.Equal(bars[j].at) {
			return bars[i].at.Before(bars[j].at)
		}
		return bars[i].ticker < bars[j].ticker
	})
	out := make([]optOutcomeTime, len(bars))
	for i, b := range bars {
		out[i] = optOutcomeTime{b.ticker, b.available.In(optMSK).Format("2006-01-02")}
	}
	return out
}
