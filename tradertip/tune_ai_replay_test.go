package main

import (
	"slices"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

func TestAlignAIReplaySignalsAtDecisionClock(t *testing.T) {
	at := time.Date(2026, 11, 27, 10, 0, 0, 0, risk.MSK)
	makeSignal := func(minute int, step time.Duration, direction int, probability float64) aistrat.DaySignal {
		known := at.Add(time.Duration(minute) * time.Minute)
		return aistrat.DaySignal{T: known, ValidUntil: known.Add(step),
			BarBegin: known.Add(-step), Dir: direction, Prob: probability}
	}
	candles := func(minutes ...int) []moex.Candle {
		result := make([]moex.Candle, len(minutes))
		for i, minute := range minutes {
			result[i].Begin = at.Add(time.Duration(minute) * time.Minute)
		}
		return result
	}
	bar := candles(0, 5, 10, 15, 20, 25)
	sigs := []aistrat.DaySignal{makeSignal(5, 10*time.Minute, 1, .8), makeSignal(20, 5*time.Minute, -1, .7),
		makeSignal(25, 15*time.Minute, 0, .99), makeSignal(30, 15*time.Minute, 1, .9)}
	got := alignAIReplaySignals(sigs, bar)
	if want := []float64{.8, .8, 0, -.7, 0, .9}; !slices.Equal(got, want) {
		t.Fatalf("decision ignored clock, expiry or latest HOLD: got %v, want %v", got, want)
	}
	if prefix := alignAIReplaySignals(sigs[:2], bar[:4]); !slices.Equal(prefix, got[:4]) {
		t.Fatal("future recommendations changed the past", prefix, got)
	}
	late := sigs[0]
	late.T = late.T.Add(time.Nanosecond)
	if got := alignAIReplaySignals([]aistrat.DaySignal{late}, bar[:2]); !slices.Equal(got, []float64{0, .8}) {
		t.Fatal("publication after the first decision reached it", got)
	}
	previousDay := makeSignal(-600, 30*time.Minute, 1, .9)
	if got := alignAIReplaySignals([]aistrat.DaySignal{previousDay}, candles(-600)); !slices.Equal(got, []float64{0}) {
		t.Fatal("previous-date source admitted after midnight", got)
	}
	longLifetime := makeSignal(30, 30*time.Minute, 1, .8)
	if got := alignAIReplaySignals([]aistrat.DaySignal{longLifetime}, candles(50, 55)); !slices.Equal(got, []float64{.8, 0}) {
		t.Fatal("replay used the hard-coded 15-minute lifetime", got)
	}
}
