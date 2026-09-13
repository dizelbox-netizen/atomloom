package main

import (
	"testing"
	"time"
	"tradertip/internal/ai"

	"tradertip/internal/moex"
)

func TestAIHistoryDaysCoversFeatureWindow(t *testing.T) {
	for _, tc := range []struct {
		interval int
		want     int
	}{
		{1, 3},
		{5, 3},
		{60, 7},
		{1440, 86},
	} {
		cfg := ai.DefaultConfig()
		cfg.CandleInterval = tc.interval
		if got := aiHistoryDays(cfg); got != tc.want {
			t.Fatalf("interval %d: historyDays=%d, want %d", tc.interval, got, tc.want)
		}
	}
}

func TestHistoryFromCoversIndicators(t *testing.T) {
	now := time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		interval int
		wantDays int
	}{
		{1, 2},
		{5, 2},
		{60, 8},
		{1440, 54},
	}
	for _, tc := range cases {
		from := historyFrom(now, tc.interval, 1)
		got := int(now.Sub(from).Hours() / 24)
		if got < tc.wantDays {
			t.Fatalf("interval %d: from=%v days=%d, want >=%d", tc.interval, from, got, tc.wantDays)
		}
	}
	// Явно заданный большой --history не должен урезаться.
	if got := int(now.Sub(historyFrom(now, 5, 180)).Hours() / 24); got != 180 {
		t.Fatalf("history=180: days=%d, want 180", got)
	}
}

func TestCompletedCandlesDropsFormingBar(t *testing.T) {
	now := time.Date(2026, 9, 12, 10, 5, 0, 0, time.UTC)
	src := []moex.Candle{
		{Open: 1, Close: 2, High: 3, Low: 1, Volume: 10, Begin: now.Add(-3 * time.Minute)},
		{Open: 1, Close: 2, High: 3, Low: 1, Volume: 10, Begin: now},
	}
	got := completedCandles(src, 1, now)
	if len(got) != 1 {
		t.Fatalf("completed candles = %d, want 1", len(got))
	}
	if !got[0].Begin.Equal(now.Add(-3 * time.Minute)) {
		t.Fatalf("wrong completed candle: %v", got[0].Begin)
	}
}
