package main

// Загрузка данных для слоёного оптимизатора (06.10.2026): raw 1-мин → 5-м свечи,
// реплей нейросети, шкала времени, срезы walk-forward фолдов.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

const optAccID = "fa5065a8-9abe-466c-95a0-4eed6043bc44"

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
func optLoadData(ctx context.Context, d *dashboard, days, top int, ai *aistrat.AIStrategy, note func(string)) ([]optLoaded, []string) {
	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	if err := json.Unmarshal(cb, &stocks); err != nil || len(stocks) == 0 {
		return nil, []string{"config.json не читается или пуст"}
	}
	lots := map[string]int{}
	if b, err := os.ReadFile(filepath.Join(d.tuneDataDir, optAccID, "figi_cache.json")); err == nil {
		var lm map[string]struct {
			Lot int `json:"lot"`
		}
		_ = json.Unmarshal(b, &lm)
		for tk, m := range lm {
			lots[tk] = m.Lot
		}
	}
	var uni []optLoaded
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	for _, s := range stocks {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(tk string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			minutes := parseRawMinutesCtx(ctx, tk, days)
			candles := aggregate5mBars(minutes)
			if len(candles) < 500 {
				return
			}
			vol := 0.0
			for _, c := range candles {
				// Оборот в РУБЛЯХ (не число акций): иначе в топ по «объёму»
				// попадают копеечные бумаги с ценой 0.004–0.05 ₽ (TGKA/FEES) —
				// документированный класс убытков (спред/комиссия съедают ход).
				vol += float64(c.Volume) * c.Close
			}
			mu.Lock()
			uni = append(uni, optLoaded{ticker: tk, lot: lots[tk], candles: candles, minutes: minutes, volume: vol})
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
		}(s.Ticker)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, nil
	}
	if len(uni) == 0 {
		return nil, []string{"нет данных raw за окно (ai_strategy_data/raw)"}
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].volume > uni[j].volume })
	if len(uni) > top {
		uni = uni[:top]
	}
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
	return uni, nil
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
		dd := t.Format("2006-01-02")
		if !daySet[dd] {
			daySet[dd] = true
			dayList = append(dayList, dd)
		}
	}
	sort.Strings(dayList)
	return dayList, barT
}

// optFoldSlice — срез данных фолда: свечи от optStart (с прогревом ≤warmup баров)
// до конца val-окна. WarmupBars — барьер новых входов до начала opt-окна;
// AI-массивы режутся синхронно свечам (выравнивание по индексам сохраняется).
func optFoldSlice(bsp []backtest.BasketStock, f wfFold, warmup int) []backtest.BasketStock {
	out := make([]backtest.BasketStock, 0, len(bsp))
	for _, s := range bsp {
		startIdx, endIdx := len(s.Candles), len(s.Candles)
		for i, c := range s.Candles {
			d := c.Begin.Format("2006-01-02")
			if startIdx == len(s.Candles) && d >= f.OptStart {
				startIdx = i
			}
			if d > f.ValEnd {
				endIdx = i
				break
			}
		}
		if startIdx >= endIdx {
			continue
		}
		lo := startIdx - warmup
		if lo < 0 {
			lo = 0
		}
		ns := backtest.BasketStock{Ticker: s.Ticker, Lot: s.Lot,
			Candles: s.Candles[lo:endIdx], WarmupBars: startIdx - lo}
		if s.AI != nil {
			ai := make([]float64, endIdx-lo)
			copy(ai, s.AI[lo:endIdx])
			ns.AI = ai
		}
		out = append(out, ns)
	}
	return out
}

// optDayOfTimes — даты баров каждой бумаги по индексу (для дневного лимита
// и сплита train/test в fitnessOf).
func optDayOfTimes(bsp []backtest.BasketStock) map[string][]string {
	m := map[string][]string{}
	for _, s := range bsp {
		ts := make([]string, len(s.Candles))
		for i, c := range s.Candles {
			ts[i] = c.Begin.Format("2006-01-02")
		}
		m[s.Ticker] = ts
	}
	return m
}
