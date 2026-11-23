package main

import (
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

func mkWFCandles(n int) []moex.Candle {
	out := make([]moex.Candle, n)
	base := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	for i := range out {
		out[i] = moex.Candle{Begin: base.AddDate(0, 0, i), Close: 100 + float64(i), High: 101 + float64(i), Low: 99 + float64(i), Volume: 1000}
	}
	return out
}

// TestWalkForwardFoldsUsesSharedTimeline проверяет, что rolling-окна строятся по
// общей шкале времени, а прогрев остаётся вне торговой части.
func TestWalkForwardFoldsUsesSharedTimeline(t *testing.T) {
	stocks := []backtest.BasketStock{
		{Ticker: "A", Lot: 1, Candles: mkWFCandles(20), IntervalMinutes: 1440},
		{Ticker: "B", Lot: 1, Candles: mkWFCandles(20), IntervalMinutes: 1440},
	}
	folds := walkForwardFolds(stocks, 0.6, 2, 2)
	if len(folds) != 2 {
		t.Fatalf("ожидали 2 walk-forward окна, got %d", len(folds))
	}
	for i, f := range folds {
		if len(f.Stocks) != 2 || len(f.Train) != 2 {
			t.Fatalf("fold %d: ожидали 2 тестовых и 2 train-набора, got %d/%d", i, len(f.Stocks), len(f.Train))
		}
		for _, s := range f.Train {
			if s.IntervalMinutes != 1440 {
				t.Fatalf("source interval lost in train fold: %+v", s)
			}
			if s.WarmupBars != 0 || len(s.Candles) == 0 {
				t.Fatalf("fold %d %s: train должен быть префиксом без прогрева, got warm=%d n=%d", i, s.Ticker, s.WarmupBars, len(s.Candles))
			}
		}
		for _, s := range f.Stocks {
			if s.IntervalMinutes != 1440 {
				t.Fatalf("source interval lost in validation fold: %+v", s)
			}
			if s.WarmupBars != 2 {
				t.Fatalf("fold %d %s: WarmupBars=%d, ожидали 2", i, s.Ticker, s.WarmupBars)
			}
			if len(s.Candles) != 6 { // 2 прогревочных + 4 торговых бара
				t.Fatalf("fold %d %s: свечей=%d, ожидали 6", i, s.Ticker, len(s.Candles))
			}
		}
	}
}

// TestWalkForwardFoldsSortsUnorderedCandles проверяет, что rolling-окна строятся
// корректно, даже если источник вернул свечи не в хронологическом порядке.
func TestWalkForwardFoldsSortsUnorderedCandles(t *testing.T) {
	cs := mkWFCandles(20)
	unordered := []backtest.BasketStock{
		{Ticker: "A", Lot: 1, Candles: append([]moex.Candle(nil), cs...)},
		{Ticker: "B", Lot: 1, Candles: append([]moex.Candle(nil), cs...)},
	}
	// Инвертируем порядок баров: без сортировки Search даст бессмысленные окна.
	for i := range unordered {
		for a, b := 0, len(unordered[i].Candles)-1; a < b; a, b = a+1, b-1 {
			unordered[i].Candles[a], unordered[i].Candles[b] = unordered[i].Candles[b], unordered[i].Candles[a]
		}
	}

	folds := walkForwardFolds(unordered, 0.6, 2, 2)
	if len(folds) != 2 {
		t.Fatalf("ожидали 2 окна после сортировки, got %d", len(folds))
	}
	for _, f := range folds {
		for _, s := range f.Stocks {
			for i := 1; i < len(s.Candles); i++ {
				if s.Candles[i-1].Begin.After(s.Candles[i].Begin) {
					t.Fatalf("свечи в OOS-срезе остались неупорядоченными: %+v", s.Candles)
				}
			}
		}
	}
}
