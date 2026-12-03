package main

import (
	"math"
	"testing"
	"time"
)

func TestProductionRequiresExplicitOwnerModeAndCapital(t *testing.T) {
	for _, x := range []struct {
		live, sandbox, confirm bool
		cap                    float64
	}{
		{false, false, false, 0}, {false, false, true, 1000}, {true, true, false, 1000}, {true, false, true, 0}, {true, false, true, math.NaN()},
	} {
		if validateTradingMode("tinkoff", x.live, x.sandbox, x.confirm, x.cap) == nil {
			t.Fatal("unsafe production mode accepted", x)
		}
	}
	if err := validateTradingMode("tinkoff", false, true, false, 0); err != nil {
		t.Fatal("sandbox rejected", err)
	}
	if err := validateTradingMode("tinkoff", true, false, true, 1000); err != nil {
		t.Fatal("explicit configuration rejected", err)
	}
}

func TestLiveAdmissionRequiresAllRiskLimits(t *testing.T) {
	valid := liveRiskLimits{DailyLoss: .02, Drawdown: .1, PositionShare: .05, PerTradeRisk: .01, EntriesDay: 10, AttemptsDay: 20, MinInterval: time.Minute}
	if err := validateLiveRiskLimits(true, valid); err != nil {
		t.Fatal(err)
	}
	if err := validateLiveRiskLimits(false, liveRiskLimits{}); err != nil {
		t.Fatal("sandbox compatibility", err)
	}
	for _, change := range []func(*liveRiskLimits){
		func(c *liveRiskLimits) { c.DailyLoss = 0 }, func(c *liveRiskLimits) { c.Drawdown = 0 },
		func(c *liveRiskLimits) { c.PositionShare = 0 }, func(c *liveRiskLimits) { c.PerTradeRisk = 0 },
		func(c *liveRiskLimits) { c.EntriesDay = 0 }, func(c *liveRiskLimits) { c.AttemptsDay = 0 },
		func(c *liveRiskLimits) { c.MinInterval = 0 }, func(c *liveRiskLimits) { c.Drawdown = math.NaN() },
		func(c *liveRiskLimits) { c.Drawdown = math.Inf(1) },
	} {
		cfg := valid
		change(&cfg)
		if validateLiveRiskLimits(true, cfg) == nil {
			t.Fatal("incomplete LIVE risk accepted", cfg)
		}
	}
}

func TestRemovedPaperCannotFallBackToLive(t *testing.T) {
	for _, kind := range []string{"paper", "unknown", ""} {
		for _, live := range []bool{false, true} {
			if validateTradingMode(kind, live, true, true, 1000) == nil {
				t.Fatalf("unsupported broker %q accepted, live=%v", kind, live)
			}
		}
	}
}
