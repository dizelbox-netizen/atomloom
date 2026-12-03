package main

import (
	"math"
	"testing"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
)

func mcRegressionBars(at time.Time, n int) []moex.Candle {
	cs := make([]moex.Candle, n)
	for i := range cs {
		cs[i] = moex.Candle{Begin: at.Add(time.Duration(i-n) * 5 * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 1000}
	}
	return cs
}

// The regression also compiles against PE1. The new API is variadic solely to
// let old callers fail explicitly for missing observation, never infer a clock.
func mcRegressionEvaluate(t *testing.T, cfg *proactive.Cfg, cs []moex.Candle, at time.Time) (bool, float64, float64) {
	t.Helper()
	// A baseline has no observation type. Use an adapter supplied by a new
	// test file only after the unchanged baseline has demonstrated the bug.
	if mcObservedRegressionAdapter != nil {
		return mcObservedRegressionAdapter(cfg, cs, at)
	}
	return proactiveMC(cfg, cs, 100, nil, .01, true, 7)
}

var mcObservedRegressionAdapter func(*proactive.Cfg, []moex.Candle, time.Time) (bool, float64, float64)

func TestProactiveMCCausalFutureValuesCannotChangePastGate(t *testing.T) {
	at := time.Now()
	cfg := proactive.DefaultCfg()
	cfg.MCSim = 100
	cfg.MCScale = true
	past := mcRegressionBars(at, 120)
	base, _, _ := mcRegressionEvaluate(t, &cfg, past, at)
	if base {
		t.Fatal("positive control: flat closed history rejected")
	}
	future := append([]moex.Candle(nil), past...)
	price := 100.0
	for i := 0; i < 160; i++ {
		price *= .99
		future = append(future, moex.Candle{Begin: at.Add(time.Duration(i+1) * 5 * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 1000})
	}
	got, _, _ := mcRegressionEvaluate(t, &cfg, future, at)
	if got != base {
		t.Fatal("future prices changed a past gate")
	}
}

func TestProactiveMCCausalInvalidObservedSampleFailsClosed(t *testing.T) {
	for _, bad := range []float64{math.NaN(), math.Inf(1), 0, -100} {
		at := time.Now()
		cs := mcRegressionBars(at, 120)
		for i := range cs {
			cs[i].Close = bad
		}
		cfg := proactive.DefaultCfg()
		cfg.MCSim = 100
		if rejected, _, _ := mcRegressionEvaluate(t, &cfg, cs, at); !rejected {
			t.Fatal("invalid observed sample allowed new risk", bad)
		}
	}
}

func TestProactiveMCCausalInsufficientHistoryIsNotAnApproval(t *testing.T) {
	at := time.Now()
	cfg := proactive.DefaultCfg()
	cfg.MCSim = 100
	if rejected, _, _ := mcRegressionEvaluate(t, &cfg, mcRegressionBars(at, 10), at); !rejected {
		t.Fatal("enabled MC approved without an estimable sample")
	}
}
