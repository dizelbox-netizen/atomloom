package main

// Файл main_walkforward.go — rolling walk-forward валидация текущей конфигурации.
// В отличие от одного статического OOS-окна, история делится на несколько
// последовательных тестовых окон. Каждое окно получает прогрев индикаторов из
// предыдущих баров, но торговля в прогреве запрещена. Это снижает переобучение
// и даёт более честный вердикт для автоторговли.

import (
	"fmt"
	"sort"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

// walkFold — одно последовательное OOS-окно.
type walkFold struct {
	Name   string
	Stocks []backtest.BasketStock
	// Train — префикс истории до начала теста, без баров OOS. Он нужен rolling-свипу:
	// параметры для каждого окна оцениваются только на прошлом, затем тестируются на OOS.
	Train []backtest.BasketStock
}

// walkForwardFolds строит rolling OOS-окна по общей шкале времени всех бумаг.
// initialTrain — доля истории до первого теста (0.2..0.9), folds — число тестов,
// warmup — сколько баров предыдущей истории даётся индикаторам без торговли.
func walkForwardFolds(stocks []backtest.BasketStock, initialTrain float64, folds, warmup int) []walkFold {
	if len(stocks) == 0 {
		return nil
	}
	if initialTrain < 0.2 {
		initialTrain = 0.2
	}
	if initialTrain > 0.9 {
		initialTrain = 0.9
	}
	if folds < 2 {
		folds = 2
	}
	if warmup < 0 {
		warmup = 0
	}

	// Общая шкала времени: уникальные Begin по всем бумагам. Так окна выравниваются
	// по календарю, а не по количеству баров в отдельном тикере.
	seen := map[time.Time]bool{}
	var timeline []time.Time
	// Сортируем свечи каждой бумаги, чтобы Search и сравнение окон не зависели
	// от порядка возврата источником данных.
	for _, s := range stocks {
		sort.SliceStable(s.Candles, func(i, j int) bool {
			return s.Candles[i].Begin.Before(s.Candles[j].Begin)
		})
	}
	for _, s := range stocks {
		for _, c := range s.Candles {
			if !c.Begin.IsZero() && !seen[c.Begin] {
				seen[c.Begin] = true
				timeline = append(timeline, c.Begin)
			}
		}
	}
	sort.Slice(timeline, func(i, j int) bool { return timeline[i].Before(timeline[j]) })
	if len(timeline) < 20 {
		return nil
	}

	step := (1 - initialTrain) / float64(folds)
	out := make([]walkFold, 0, folds)
	for f := 0; f < folds; f++ {
		startIdx := int(float64(len(timeline)) * (initialTrain + float64(f)*step))
		endIdx := int(float64(len(timeline)) * (initialTrain + float64(f+1)*step))
		if startIdx <= warmup || endIdx <= startIdx+1 || endIdx > len(timeline) {
			continue
		}
		startTime := timeline[startIdx]
		var endTime time.Time
		if endIdx == len(timeline) {
			endTime = timeline[len(timeline)-1].Add(time.Nanosecond)
		} else {
			endTime = timeline[endIdx]
		}
		foldStocks := make([]backtest.BasketStock, 0, len(stocks))
		trainStocks := make([]backtest.BasketStock, 0, len(stocks))
		for _, s := range stocks {
			if len(s.Candles) == 0 {
				continue
			}
			testStart := wfIndexAtOrAfter(s.Candles, startTime)
			testEnd := wfIndexAtOrAfter(s.Candles, endTime)
			if testStart <= 0 || testEnd < 0 || testEnd <= testStart {
				continue
			}
			from := testStart - warmup
			if from < 0 {
				from = 0
			}
			if testEnd-from <= warmup {
				continue
			}
			cp := s
			cp.Candles = append([]moex.Candle(nil), s.Candles[from:testEnd]...)
			cp.WarmupBars = testStart - from
			foldStocks = append(foldStocks, cp)
			ct := s
			ct.Candles = append([]moex.Candle(nil), s.Candles[:testStart]...)
			ct.WarmupBars = 0
			trainStocks = append(trainStocks, ct)
		}
		if len(foldStocks) == 0 {
			continue
		}
		out = append(out, walkFold{
			Name: fmt.Sprintf("WF-%d %s…%s", f+1,
				startTime.Format("2006-01-02"), endTime.Add(-time.Nanosecond).Format("2006-01-02")),
			Stocks: foldStocks,
			Train:  trainStocks,
		})
	}
	return out
}

// wfIndexAtOrAfter возвращает первый индекс свечи с Begin >= t (-1, если нет).
func wfIndexAtOrAfter(cs []moex.Candle, t time.Time) int {
	return sort.Search(len(cs), func(i int) bool { return !cs[i].Begin.Before(t) })
}
