package main

import (
	"testing"

	"tradertip/internal/moex"
)

func TestMetadataCachedBasketCannotInventMissingLot(t *testing.T) {
	got := cachedBasketStocks(map[string][]moex.Candle{"KNOWN": {{Close: 100}}, "UNKNOWN": {{Close: 200}}},
		[]string{"KNOWN", "UNKNOWN"}, 1440, map[string]int{"KNOWN": 10})
	if len(got) != 2 || got[0].Lot != 10 || got[1].Lot != 0 || got[1].IntervalMinutes != 1440 || got[1].Candles[0].Close != 200 {
		t.Fatalf("cached history invented a lot or changed observations: %+v", got)
	}
}
