package marketstrategy

import (
	"bytes"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

func fixture(t *testing.T, control string, seed int) (*RelativeStrength, []Series, time.Time) {
	t.Helper()
	cfg := DefaultConfig([]string{"C", "A", "B"})
	cfg.Control, cfg.Seed = control, seed
	r, err := NewRelativeStrength(cfg)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2023, 1, 9, 10, 0, 0, 0, moscow)
	out := []Series{}
	for _, v := range []struct {
		tk                string
		base, step, width float64
	}{{"A", 100, 1, 5}, {"B", 200, 2, 10}, {"C", 100, -1, 5}} {
		s := Series{Ticker: v.tk, IntervalMinutes: 5}
		for i := 0; i < 13; i++ {
			c := v.base + float64(i)*v.step
			s.Candles = append(s.Candles, moex.Candle{Begin: start.Add(time.Duration(i*5) * time.Minute), Open: c, High: c + v.width, Low: c - v.width, Close: c, Volume: 10000})
		}
		out = append(out, s)
	}
	return r, out, start.Add(65 * time.Minute)
}

func TestRelativeStrengthHandComputedCausalRankAndVWAP(t *testing.T) {
	r, series, at := fixture(t, "relative", 0)
	out, err := r.EvaluateMarketClosed(at, series)
	if err != nil {
		t.Fatal(err)
	}
	if out["A"].Signal != strategy.Buy || out["B"].Signal == strategy.Buy || out["C"].Signal != strategy.Sell {
		t.Fatal("exact rank tie must select lexical A", out)
	}
	ctx := out["A"].Market
	if ctx == nil || ctx.PreviousKnown || !reflect.DeepEqual(ctx.Eligible, []string{"A", "B"}) || !reflect.DeepEqual(ctx.Selected, []string{"A"}) {
		t.Fatal(ctx)
	}
	// Equal-volume symmetric candles: session TP-VWAP=(100+...+112)/13=106.
	// ATR12=10; own return12%; normalized momentum=(112-100)/10=1.2.
	p := ctx.Peers[0]
	if math.Abs(p.VWAP-106) > 1e-12 || math.Abs(p.ATR-10) > 1e-12 || math.Abs(p.Momentum-.12) > 1e-12 || math.Abs(p.Normalized-1.2) > 1e-12 {
		t.Fatal("manual features disagree", p)
	}
}

func TestRelativeStrengthReordersInputsWithoutChangingDecisionOrDefinition(t *testing.T) {
	r, s, at := fixture(t, "relative", 0)
	definition, _ := r.ResearchDefinition()
	before, _ := r.EvaluateMarketClosed(at, s)
	s[0], s[2] = s[2], s[0]
	after, err := r.EvaluateMarketClosed(at, s)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("asset iteration affects decision", err)
	}
	current, _ := r.ResearchDefinition()
	if !bytes.Equal(definition, current) {
		t.Fatal("evaluation mutated definition")
	}
}

func TestRelativeStrengthControlsMatchEventAndIgnoreTimeZoneRepresentation(t *testing.T) {
	for _, control := range []string{"relative", "absolute", "random"} {
		seed := 0
		if control == "random" {
			seed = 41
		}
		r, s, at := fixture(t, control, seed)
		out, err := r.EvaluateMarketClosed(at, s)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, d := range out {
			if d.Signal == strategy.Buy {
				count++
			}
		}
		expected := 1
		if control == "absolute" {
			expected = 2
		}
		if count != expected {
			t.Fatal(control, count)
		}
		utc, err := r.EvaluateMarketClosed(at.UTC(), s)
		if err != nil {
			t.Fatal(err)
		}
		for ticker, d := range out {
			if utc[ticker].Signal != d.Signal || !reflect.DeepEqual(utc[ticker].Market.Selected, d.Market.Selected) {
				t.Fatal("timezone changed selection")
			}
		}
	}
}

func TestRelativeStrengthFreshPoolTransitionAndRepeatedSignalNoTrade(t *testing.T) {
	r, s, at := fixture(t, "relative", 0)
	for i := range s {
		last := s[i].Candles[12]
		last.Begin = last.Begin.Add(5 * time.Minute)
		s[i].Candles = append(s[i].Candles, last)
	}
	out, err := r.EvaluateMarketClosed(at.Add(5*time.Minute), s)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range out {
		if d.Signal == strategy.Buy || d.Market != nil {
			t.Fatal("unchanged pool repeated entry", d)
		}
	}
	// A loses VWAP, C recovers, and B remains strongest. Two peers are positive.
	for i := range s {
		last := s[i].Candles[13]
		last.Begin = last.Begin.Add(5 * time.Minute)
		if s[i].Ticker == "A" {
			last.Open, last.Close, last.Low, last.High = 90, 90, 89, 91
		}
		if s[i].Ticker == "C" {
			last.Open, last.Close, last.Low, last.High = 102, 102, 101, 103
		}
		s[i].Candles = append(s[i].Candles, last)
	}
	out, err = r.EvaluateMarketClosed(at.Add(10*time.Minute), s)
	if err != nil {
		t.Fatal(err)
	}
	if out["A"].Signal != strategy.Sell || out["B"].Signal != strategy.Buy || out["B"].Market == nil || !out["B"].Market.PreviousKnown {
		t.Fatal("pool transition incorrect", out)
	}
}

func TestRelativeStrengthMissingPeerBlocksEntryButNotOwnExit(t *testing.T) {
	r, s, at := fixture(t, "relative", 0)
	s[2].Candles = s[2].Candles[:12]
	out, err := r.EvaluateMarketClosed(at, s)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range out {
		if d.Signal == strategy.Buy {
			t.Fatal("stale peer authorized entry")
		}
	}
	s[0].Candles[12].Open, s[0].Candles[12].Close, s[0].Candles[12].Low, s[0].Candles[12].High = 90, 90, 89, 91
	out, err = r.EvaluateMarketClosed(at, s)
	if err != nil || out["A"].Signal != strategy.Sell {
		t.Fatal("peer outage suppressed own reduction", err)
	}
}

func TestRelativeStrengthGapsAndZeroVolumeDoNotManufactureAnEvent(t *testing.T) {
	for _, kind := range []string{"gap", "zero current", "zero window", "missing session start"} {
		r, s, at := fixture(t, "relative", 0)
		switch kind {
		case "gap":
			s[1].Candles = append(s[1].Candles[:5:5], s[1].Candles[6:]...)
		case "zero current":
			s[1].Candles[12].Volume = 0
		case "zero window":
			s[1].Candles[3].Volume = 0
		case "missing session start":
			s[1].Candles = s[1].Candles[1:]
		}
		out, err := r.EvaluateMarketClosed(at, s)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range out {
			if d.Signal == strategy.Buy {
				t.Fatal("unknown history became eligibility", kind)
			}
		}
	}
}

func TestRelativeStrengthRejectsFutureInvalidOrDifferentMarket(t *testing.T) {
	for _, kind := range []string{"future", "duplicate", "universe", "interval", "ohlc", "nan"} {
		r, s, at := fixture(t, "relative", 0)
		switch kind {
		case "future":
			s[0].Candles[12].Begin = s[0].Candles[12].Begin.Add(time.Minute)
		case "duplicate":
			s[1].Ticker = "A"
		case "universe":
			s[1].Ticker = "OTHER"
		case "interval":
			s[1].IntervalMinutes = 1
		case "ohlc":
			s[0].Candles[12].Low = 120
		case "nan":
			s[0].Candles[12].Close = math.NaN()
		}
		if _, err := r.EvaluateMarketClosed(at, s); err == nil {
			t.Fatal("invalid market accepted", kind)
		}
	}
}

func TestRelativeStrengthDefinitionAndConfigurationAreOwned(t *testing.T) {
	cfg := DefaultConfig([]string{"A", "B", "C"})
	r, err := NewRelativeStrength(cfg)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := r.ResearchDefinition()
	cfg.Universe[0] = "OTHER"
	after, _ := r.ResearchDefinition()
	if !bytes.Equal(before, after) {
		t.Fatal("caller mutated fixed universe")
	}
	for _, mutate := range []func(*Config){func(c *Config) { c.Universe = []string{"A", "A"} }, func(c *Config) { c.RoundTripCost = 0 }, func(c *Config) { c.LookbackBars = 0 }, func(c *Config) { c.Control = "magic" }, func(c *Config) { c.Seed = 41 }} {
		cfg := DefaultConfig([]string{"A", "B", "C"})
		mutate(&cfg)
		if _, err := NewRelativeStrength(cfg); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}

func TestRelativeStrengthRandomChoiceUsesWholeDeclaredPool(t *testing.T) {
	_, s, at := fixture(t, "random", 41)
	peers := []sessionstrategy.MarketPeer{{Ticker: "B", Eligible: true}, {Ticker: "A", Eligible: true}, {Ticker: "C"}}
	selected := Select("random", 41, at, peers)
	peers[0], peers[1] = peers[1], peers[0]
	if !reflect.DeepEqual(selected, Select("random", 41, at, peers)) || len(selected) != 1 {
		t.Fatal("random control depends on iteration")
	}
	_ = s
}
