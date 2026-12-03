package backtest

import (
	"testing"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/moex"
)

func TestBasketRelativeVolumeClock(t *testing.T) {
	for _, tc := range []struct {
		name     string
		interval int
		gap      bool
		fills    int
	}{
		{name: "contiguous", interval: 5, fills: 1},
		{name: "missing M5 candles", interval: 5, gap: true},
		{name: "legacy clock", gap: true, fills: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var candles []moex.Candle
			start := time.Date(2026, 11, 21, 11, 25, 0, 0, msk)
			for i := 0; i < 13; i++ {
				begin := start.Add(time.Duration(i) * 5 * time.Minute)
				if tc.gap && i >= 9 {
					begin = begin.Add(10 * time.Minute)
				}
				candles = append(candles, entryCausalCandle(begin, 100, 100))
			}
			candles[9].Volume = 0
			p := entryCausalParams()
			p.RVOLMin = .7
			p.EntryJournal = true
			r := RunBasket(&clockControl{Buy: map[int]bool{12: true}}, []BasketStock{{Ticker: "IRKT", Lot: 1, IntervalMinutes: tc.interval, Candles: candles}}, p)
			if r.Full.InputError != "" || r.EntryExecution.Filled != tc.fills {
				t.Fatalf("wanted %d fills, got %d (input error %q)", tc.fills, r.EntryExecution.Filled, r.Full.InputError)
			}
			if tc.fills == 0 && (len(r.Admission.Events) != 1 || r.Admission.Events[0].Reason != "rvol" || r.Admission.Events[0].Detail != intraday.RVOLWindowIncomplete) {
				t.Fatalf("missing M5 candles were recorded as low volume: %+v", r.Admission.Events)
			}
		})
	}
}
