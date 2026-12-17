package main

import (
	"strings"
	"testing"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/strategyformula"
)

func TestOnlyFullyObservedClosedBarsCanMatch(t *testing.T) {
	f, err := strategyformula.Compile(strategyformula.Rules{UniverseFormula: `bars(5, "SBER")`, EntryFormula: "bars.close > bars.open", ExitFormula: "position.age_seconds >= 900"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 15, 10, 0, 0, 0, time.FixedZone("MSK", 10800))
	data := &input{Ticker: "SBER", SHA256: strings.Repeat("a", 64), Days: []string{"2026-12-15"}}
	for i := 0; i < 20; i++ {
		if i == 6 {
			continue
		}
		data.minutes = append(data.minutes, moex.Candle{Begin: start.Add(time.Duration(i) * time.Minute), Open: 100, High: 101, Low: 99, Close: 101, Volume: 1, VolumeUnit: moex.VolumeShares})
	}
	got, err := observe(f, 1, data, start, start.Add(19*time.Minute))
	if err != nil || got.Evaluated != 2 || len(got.Positive) != 2 || got.Failed != 0 || !got.Positive[0].Close.Equal(start.Add(5*time.Minute)) || !got.Positive[1].Close.Equal(start.Add(15*time.Minute)) {
		t.Fatalf("unexpected evaluation: %+v, %v", got, err)
	}
}

func TestRejectLiveOrUnknownRoster(t *testing.T) {
	from := time.Date(2025, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, s := range []selection{{Environment: "LIVE", Strategies: []rule{{Number: 1}}}, {Environment: "SANDBOX"}, {Environment: "SANDBOX", Strategies: []rule{{Number: 1, Version: "unknown"}}}} {
		if _, err := run(from, from.Add(time.Hour), s, ""); err == nil {
			t.Fatal("invalid roster accepted")
		}
	}
}
