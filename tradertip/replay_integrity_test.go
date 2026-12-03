package main

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/replay"
	"tradertip/internal/strategy"
)

func TestReplayComparisonChecksQuantityAndHold(t *testing.T) {
	ticks := []replay.TickSnap{{Ticker: "A", Action: "BUY", Qty: 10}, {Ticker: "B", Action: "HOLD"}}
	r := compareReplayActions(ticks, []Action{{Ticker: "A", IsBuy: true, Shares: 500}})
	if r.Compared != 2 || r.ExactMatches != 1 || r.DirectionMatches != 2 || r.QuantityMismatches != 1 {
		t.Fatalf("wrong evidence: %+v", r)
	}
}

func TestReplayComparisonDoesNotDiscardDuplicatesOrExtras(t *testing.T) {
	ticks := []replay.TickSnap{{Ticker: "A", Action: "BUY", Qty: 10}}
	r := compareReplayActions(ticks, []Action{{Ticker: "A", IsBuy: true, Shares: 10}, {Ticker: "A", IsBuy: true, Shares: 10}, {Ticker: "B", IsBuy: true, Shares: 1}})
	if r.ExactMatches != 0 || r.ExtraActions != 1 {
		t.Fatalf("hidden actions: %+v", r)
	}
}

func TestReplayUnknownEvidenceIsNotHold(t *testing.T) {
	r := compareReplayActions([]replay.TickSnap{{Ticker: "A"}, {Ticker: "B", Action: "BUY"}}, nil)
	if r.UnknownRecorded != 2 || r.ExactMatches != 0 {
		t.Fatalf("missing evidence guessed: %+v", r)
	}
	if len(legacyReplayLimitations()) == 0 {
		t.Fatal("legacy replay must remain uncertified")
	}
}

func TestReplayActionLabelsDoNotConfuseShortWithSale(t *testing.T) {
	for _, tc := range []struct {
		action Action
		want   string
	}{
		{Action{IsBuy: false, Short: true}, "SHORT"}, {Action{IsBuy: true, Cover: true}, "COVER"},
		{Action{IsBuy: false}, "SELL"}, {Action{IsBuy: true}, "BUY"},
	} {
		if got := actionKind(tc.action); got != tc.want {
			t.Fatalf("got %s want %s", got, tc.want)
		}
	}
}

func TestReplayBlockedTickersHaveCanonicalOrder(t *testing.T) {
	cfg := EngineConfig{BlockedTickers: map[string]bool{"SBER": true, "GAZP": true, "A": false}}
	for i := 0; i < 30; i++ {
		if cfgToS(cfg)["BlockedTickers"] != "GAZP,SBER" {
			t.Fatal("unstable snapshot")
		}
	}
}

func TestReplayForwardEventChargesCostsAndBoundsHorizon(t *testing.T) {
	base := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	series := []struct {
		ts time.Time
		p  float64
	}{{base, 100}, {base.Add(4 * time.Hour), 101}}
	r, ok := forwardEventNet(series, base, 4*time.Hour, 5*time.Minute, .3)
	if !ok || math.Abs(r-.7) > 1e-9 {
		t.Fatalf("100->101 minus .3 percentage points: %v %v", r, ok)
	}
	series[1].ts = base.Add(8 * time.Hour)
	if _, ok := forwardEventNet(series, base, 4*time.Hour, 5*time.Minute, .3); ok {
		t.Fatal("late endpoint accepted")
	}
	series[1].ts = base.Add(4 * time.Hour)
	series[0].ts = base.Add(time.Minute)
	if _, ok := forwardEventNet(series, base, 4*time.Hour, 5*time.Minute, .3); ok {
		t.Fatal("missing entry quote guessed")
	}
}

func TestReplayForwardRejectsBrokenPriceSeries(t *testing.T) {
	base := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	for _, p := range []float64{0, math.NaN(), math.Inf(1)} {
		series := []struct {
			ts time.Time
			p  float64
		}{{base, 100}, {base.Add(4 * time.Hour), p}}
		if _, ok := forwardEventNet(series, base, 4*time.Hour, 5*time.Minute, .3); ok {
			t.Fatalf("bad price %v", p)
		}
	}
}

func TestReplayDiagnosticInvokesActualDecideWithoutMutatingSnapshot(t *testing.T) {
	s := replay.CycleSnap{Ts: time.Date(2026, 10, 1, 11, 0, 0, 0, time.UTC), Total: 10000, Free: 10000,
		CfgF: map[string]float64{"MaxShare": .2}, Ticks: []replay.TickSnap{{Ticker: "A", Price: 100, Score: .5, Signal: string(strategy.Buy)}}}
	a, err := evaluateLegacyDecision(s, "")
	if err != nil || len(a) != 1 || !a[0].IsBuy || a[0].Shares != 20 {
		t.Fatalf("actual decide result: %+v %v", a, err)
	}
	if s.Ticks[0].Qty != 0 || s.Ticks[0].Action != "" {
		t.Fatal("snapshot modified")
	}
	s.Ticks[0].Cooldown = "invalid"
	if _, err := evaluateLegacyDecision(s, ""); err == nil {
		t.Fatal("bad cooldown silently ignored")
	}
}
