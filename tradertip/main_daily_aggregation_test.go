package main

import (
	"testing"
	"time"
	"tradertip/internal/moex"
)

func TestDailyAggregationUsesSessionOHLCVNotLastCandle(t *testing.T) {
	start := time.Date(2024, 2, 5, 7, 0, 0, 0, time.UTC)
	bars := []moex.Candle{{Begin: start, Open: 100, High: 103, Low: 99, Close: 102, Volume: 10}, {Begin: start.Add(5 * time.Minute), Open: 102, High: 104, Low: 101, Close: 103, Volume: 20}, {Begin: start.AddDate(0, 0, 1), Open: 110, High: 112, Low: 109, Close: 111, Volume: 5}}
	r := aggregateDailyCandles(bars)
	if len(r) != 2 || r[0].Begin != start || r[0].Open != 100 || r[0].High != 104 || r[0].Low != 99 || r[0].Close != 103 || r[0].Volume != 30 || r[1] != bars[2] {
		t.Fatalf("wrong daily aggregation: %+v", r)
	}
	bars[1].Begin = start
	if aggregateDailyCandles(bars) != nil {
		t.Fatal("duplicate bars accepted")
	}
}

func TestDailyAggregationRejectsCorruptBarAndOverflow(t *testing.T) {
	start := time.Date(2024, 2, 5, 7, 0, 0, 0, time.UTC)
	bars := []moex.Candle{{Begin: start, Open: 100, High: 99, Low: 90, Close: 95, Volume: 1}}
	if aggregateDailyCandles(bars) != nil {
		t.Fatal("invalid source bar hidden by aggregation")
	}
	bars[0].High = 100
	bars[0].Volume = int(^uint(0) >> 1)
	bars = append(bars, moex.Candle{Begin: start.Add(time.Minute), Open: 95, High: 100, Low: 90, Close: 95, Volume: 1})
	if aggregateDailyCandles(bars) != nil {
		t.Fatal("overflowed volume accepted")
	}
}
