package main

import (
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
)

func TestMetadataFoldPreservesDetachedEvidenceWithoutSliceAliasing(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
	raw, _ := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 1, Tick: "0.01",
		KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)})
	snapshot, err := marketmeta.Declared(raw, at.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	s := []backtest.BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Metadata: []*marketmeta.Snapshot{snapshot}, Candles: []moex.Candle{
		{Begin: at, Open: 100, High: 100, Low: 100, Close: 100, Volume: 100},
	}}}
	fold := optFoldSlice(s, wfFold{OptStart: "2026-01-12", OptEnd: "2026-01-12", ValEnd: "2026-01-12"}, 0)
	if len(fold) != 1 || len(fold[0].Metadata) != 1 || fold[0].Metadata[0].Info().ID != snapshot.Info().ID {
		t.Fatal("fold discarded metadata")
	}
	s[0].Metadata[0] = nil
	if fold[0].Metadata[0] == nil {
		t.Fatal("fold metadata aliases source slice")
	}
}
