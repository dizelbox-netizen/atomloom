package main

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

func TestPolicyThresholdsNeutralProviderKeepsLiquidityLimit(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = .9
	q.TurnoverPM = 10
	cfg := EngineConfig{MaxShare: .2, MinEntryScore: .6, MinTurnover: 1000}
	lot := func(string) int { return 10 }
	for _, provider := range []tune.ParamProvider{nil, &fakeTuneProvider{th: tune.Thresholds{}}} {
		if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, provider); len(got) != 0 {
			t.Fatalf("neutral provider bypassed liquidity: %+v", got)
		}
	}
}

func TestPolicyThresholdsInvalidProviderCannotCreateEntry(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = .9
	cfg := EngineConfig{MaxShare: .2, MinEntryScore: .6}
	for _, th := range []tune.Thresholds{{MinScoreAdd: -1}, {TurnMult: .5}, {MinPriceMult: math.NaN()}, {CooldownMult: math.Inf(1)}} {
		if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, &fakeTuneProvider{th: th}); len(got) != 0 {
			t.Fatalf("invalid adjustment allowed entry: %+v", got)
		}
	}
}

func TestPolicyThresholdsFinePriceMultiplierIsEnforced(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = .9
	cfg := EngineConfig{MaxShare: .2, MinEntryScore: .6, MinEntryPrice: 100}
	if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(got) != 1 {
		t.Fatal("invalid positive control")
	}
	if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, &fakeTuneProvider{th: tune.Thresholds{MinPriceMult: 1.0005}}); len(got) != 0 {
		t.Fatalf("small saved price adjustment ignored: %+v", got)
	}
}

func TestPolicyThresholdsCooldownCannotOverflowOrRoundDown(t *testing.T) {
	for _, v := range []struct {
		base time.Duration
		mult float64
		want time.Duration
	}{
		{time.Second, 1.5, 1500 * time.Millisecond}, {0, 2, 0}, {time.Second, 0, time.Second},
		{time.Duration(math.MaxInt64 / 2), 3, time.Duration(math.MaxInt64)},
		{time.Nanosecond, 1.0005, 2 * time.Nanosecond},
	} {
		if got := policyCooldownDuration(v.base, v.mult); got != v.want {
			t.Fatalf("duration %v × %g: got %v want %v", v.base, v.mult, got, v.want)
		}
	}
}

func TestPolicyThresholdsMorningGuardCannotOverflow(t *testing.T) {
	now := time.Date(2026, 11, 3, 14, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	if blocked, _ := morningEntryBlocked(EngineConfig{NoEntryFirstMin: 15}, now); blocked {
		t.Fatal("invalid positive control")
	}
	if blocked, _ := morningEntryBlocked(EngineConfig{NoEntryFirstMin: int(^uint(0) >> 1)}, now); !blocked {
		t.Fatal("large waiting period overflowed into permission")
	}
}

func TestPolicyThresholdsAIPilotsCannotOverrideSavedBan(t *testing.T) {
	for _, kind := range []string{"early", "confirm", "short"} {
		t.Run(kind, func(t *testing.T) {
			q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
			q.Score, q.Regime, q.RVOL = .9, "боковик", 1.5
			cfg := EngineConfig{MaxShare: .2}
			switch kind {
			case "early":
				q.Strategy, q.AIStrongBuy = strategy.AIStrategyName, true
				cfg.AIEarlyEntry = .5
			case "confirm":
				q.Strategy = strategy.AIProgName
				q.StratsMap = map[string]float64{strategy.AIStrategyName: .95, strategy.AIProgName: .9, "композит": .1}
				cfg.AIPilotConfirmSize = .25
			case "short":
				q = mkQuote("SBER", 100, 0, 0, strategy.Sell)
				q.Score, q.Regime, q.RVOL, q.Strategy = -1, "боковик", 1.5, strategy.AI2StrategyName
				q.StratsMap = map[string]float64{strategy.AI2StrategyName: -1, "композит": .4}
				cfg.Short, cfg.ShortPilotSize, cfg.ShortPilotMinComp = true, .5, .15
			}
			if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(got) != 1 {
				t.Fatal("invalid positive control")
			}
			if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, &fakeTuneProvider{th: tune.Thresholds{Forbidden: true}}); len(got) != 0 {
				t.Fatalf("%s pilot bypassed saved ban: %+v", kind, got)
			}
		})
	}
}

func TestPolicyThresholdsPilotCannotBypassSavedBan(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = .9
	q.Regime = "боковик"
	cfg := EngineConfig{MaxShare: .2, MinEntryScore: .6, CellPilotQuota: 3, TrendPilotSize: .25}
	lot := func(string) int { return 10 }
	if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(got) != 1 {
		t.Fatal("invalid positive control")
	}
	if got := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, &fakeTuneProvider{th: tune.Thresholds{Forbidden: true}}); len(got) != 0 {
		t.Fatalf("pilot bypassed saved ban: %+v", got)
	}
}
