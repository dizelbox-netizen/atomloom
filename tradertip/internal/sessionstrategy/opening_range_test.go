package sessionstrategy

import (
	"encoding/json"
	"math"
	"reflect"
	"sync"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func orbFixture(n int) []moex.Candle {
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, moscow)
	out := make([]moex.Candle, n)
	for i := range out {
		out[i] = moex.Candle{Begin: at.Add(time.Duration(5*i) * time.Minute), Open: 100, High: 100.5, Low: 99.5, Close: 100, Volume: 1000}
	}
	return out
}

func orbBreak(cs []moex.Candle, i int) {
	cs[i].Open, cs[i].High, cs[i].Low, cs[i].Close, cs[i].Volume = 100, 101.2, 99.9, 101, 2000
}

func orbStrategy(t *testing.T) *OpeningRange {
	t.Helper()
	s, err := NewOpeningRange(DefaultOpeningRangeConfig())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestOpeningRangeHandRangeVolumeVWAPAndClosedClock(t *testing.T) {
	cs := orbFixture(12)
	orbBreak(cs, 11)
	d := orbStrategy(t).EvaluateClosed(cs, 5)
	wantAt := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)
	// 11 bars ×100×1000 + one typical price 100.7×2000, volume13000.
	if d.Signal != strategy.Buy || d.Score != 1 || d.Reason != "orb_breakout_confirmed" || !d.At.Equal(wantAt) ||
		d.SessionDay != "2026-11-04" || d.OpeningHigh != 100.5 || d.OpeningLow != 99.5 || d.RelativeVolume != 2 ||
		math.Abs(d.VWAPProxy-1301400./13000) > 1e-12 || d.SourceBars != 12 {
		t.Fatal("manual ORB calculation disagrees", d)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("OB1_DECISION=" + string(raw))
}

func TestOpeningRangeNoPartialWindowOrRetrospectiveBreak(t *testing.T) {
	s := orbStrategy(t)
	cs := orbFixture(12)
	for _, tc := range []struct {
		bars   []moex.Candle
		reason string
	}{
		{nil, "orb_history_missing"},
		{cs[:2], "orb_range_forming"},
		{cs[:6], "orb_range_ready"},
		{cs[1:], "orb_opening_history_missing"},
		{cs[:11], "orb_outside_entry_window"},
		{cs, "orb_no_fresh_breakout"},
	} {
		d := s.EvaluateClosed(tc.bars, 5)
		if d.Signal != strategy.Hold || d.Score != 0 || d.Reason != tc.reason {
			t.Fatal(tc.reason, d)
		}
	}
	orbBreak(cs, 10) // Closing breakout at10:55 is outside the entry window.
	orbBreak(cs, 11) // Still above range; not a new cross at11:00.
	if d := s.EvaluateClosed(cs, 5); d.Signal != strategy.Hold || d.Reason != "orb_no_fresh_breakout" {
		t.Fatal("old breakout became a new entry", d)
	}
}

func TestOpeningRangeSingleSignalAcrossReentryAndEvaluationOrder(t *testing.T) {
	s := orbStrategy(t)
	cs := orbFixture(16)
	orbBreak(cs, 11)
	orbBreak(cs, 14)
	before := append([]moex.Candle(nil), cs...)
	buys := 0
	for i := len(cs); i > 0; i-- { // Stateless, even when prefixes arrive backwards.
		d := s.EvaluateClosed(cs[:i], 5)
		if d.Signal == strategy.Buy {
			buys++
			if i != 12 {
				t.Fatal("repeated signal", i, d)
			}
		}
		if i > 12 && d.Reason != "orb_already_signalled" {
			t.Fatal("daily candidate not consumed", i, d)
		}
	}
	if buys != 1 || !reflect.DeepEqual(cs, before) {
		t.Fatal("stateful strategy or input mutation", buys)
	}
	// Another symbol/session cannot inherit a consumed daily opportunity.
	other := append([]moex.Candle(nil), cs[:12]...)
	for i := range other {
		other[i].Begin = other[i].Begin.AddDate(0, 0, 1)
	}
	if s.EvaluateClosed(other, 5).Signal != strategy.Buy || s.EvaluateClosed(cs[:12], 5).Signal != strategy.Buy {
		t.Fatal("evaluation order leaked state across symbols or dates")
	}
}

func TestOpeningRangeRejectsDataDefectsAndAnomalousGaps(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		change       func([]moex.Candle) []moex.Candle
	}{
		{"missing", "orb_session_gap_or_disorder", func(c []moex.Candle) []moex.Candle { return append(c[:4], c[5:]...) }},
		{"duplicate", "orb_session_gap_or_disorder", func(c []moex.Candle) []moex.Candle { c[8] = c[7]; return c }},
		{"disorder", "orb_session_gap_or_disorder", func(c []moex.Candle) []moex.Candle { c[7], c[8] = c[8], c[7]; return c }},
		{"zero_volume", "orb_invalid_or_illiquid_bar", func(c []moex.Candle) []moex.Candle { c[1].Volume = 0; return c }},
		{"nan", "orb_invalid_or_illiquid_bar", func(c []moex.Candle) []moex.Candle { c[2].High = math.NaN(); return c }},
		{"ohlc", "orb_invalid_or_illiquid_bar", func(c []moex.Candle) []moex.Candle { c[2].Low = 101; return c }},
		{"subminute", "orb_invalid_or_illiquid_bar", func(c []moex.Candle) []moex.Candle { c[2].Begin = c[2].Begin.Add(time.Second); return c }},
		{"range_too_wide", "orb_range_outside_bounds", func(c []moex.Candle) []moex.Candle { c[1].High = 104; return c }},
		{"gap_shock", "orb_anomalous_signal_bar", func(c []moex.Candle) []moex.Candle {
			c[11].Open, c[11].Low, c[11].Close, c[11].High = 104, 103.9, 104.1, 104.2
			return c
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := orbFixture(12)
			orbBreak(cs, 11)
			d := orbStrategy(t).EvaluateClosed(tc.change(cs), 5)
			if d.Signal != strategy.Hold || d.Reason != tc.reason {
				t.Fatal(d)
			}
		})
	}
}

func TestOpeningRangeConfirmationFiltersDoNotConsumeFailedCandidate(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		change       func([]moex.Candle)
	}{
		{"volume", "orb_volume_unconfirmed", func(c []moex.Candle) { c[11].Volume = 1199 }},
		{"bearish", "orb_nonbullish_breakout", func(c []moex.Candle) { c[11].Open = 101.1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := orbFixture(15)
			orbBreak(cs, 11)
			tc.change(cs)
			orbBreak(cs, 14)
			s := orbStrategy(t)
			if d := s.EvaluateClosed(cs[:12], 5); d.Reason != tc.reason || d.Signal != strategy.Hold {
				t.Fatal(d)
			}
			if d := s.EvaluateClosed(cs, 5); d.Signal != strategy.Buy {
				t.Fatal("rejected filter consumed a qualified later cross", d)
			}
		})
	}
	// Earlier unconfirmed movement can lift the causal VWAP above a fresh
	// range cross. It must block this falling-market rebound.
	cs := orbFixture(22)
	for i := 6; i < 20; i++ {
		cs[i].Open, cs[i].Close, cs[i].Low, cs[i].High = 105, 105, 104.9, 105.1
	}
	orbBreak(cs, 21)
	if d := orbStrategy(t).EvaluateClosed(cs, 5); d.Reason != "orb_vwap_unconfirmed" || d.Signal != strategy.Hold {
		t.Fatal("bar-derived VWAP not applied causally", d)
	}
}

func TestOpeningRangeTimeZoneAndEntryBoundaries(t *testing.T) {
	for _, tc := range []struct {
		n   int
		buy bool
	}{{11, false}, {12, true}, {80, true}, {81, false}} {
		cs := orbFixture(tc.n)
		orbBreak(cs, tc.n-1)
		s := orbStrategy(t)
		a := s.EvaluateClosed(cs, 5)
		for i := range cs {
			cs[i].Begin = cs[i].Begin.UTC()
		}
		b := s.EvaluateClosed(cs, 5)
		if !reflect.DeepEqual(a, b) || (a.Signal == strategy.Buy) != tc.buy {
			t.Fatal("time-zone or boundary changed the decision", tc, a, b)
		}
	}
	cs := orbFixture(1)
	cs[0].Begin = cs[0].Begin.Add(-5 * time.Minute)
	if d := orbStrategy(t).EvaluateClosed(cs, 5); d.Reason != "orb_before_main_session" {
		t.Fatal(d)
	}
}

func TestOpeningRangeImmutableDefinitionAndInvalidConfiguration(t *testing.T) {
	cfg := DefaultOpeningRangeConfig()
	s, err := NewOpeningRange(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.ResearchDefinition()
	cfg.RangeMinutes = 15
	b, _ := s.ResearchDefinition()
	other, _ := NewOpeningRange(cfg)
	c, _ := other.ResearchDefinition()
	if string(a) != string(b) || string(a) == string(c) {
		t.Fatal("configuration identity or isolation lost")
	}
	for _, mutate := range []func(*OpeningRangeConfig){
		func(c *OpeningRangeConfig) { c.MinRelativeVolume = math.NaN() },
		func(c *OpeningRangeConfig) { c.VolumeLookbackBars = 0 },
		func(c *OpeningRangeConfig) { c.EntryStartMinute = c.SessionStartMinute },
		func(c *OpeningRangeConfig) { c.MaxRangeFraction = 0 },
		func(c *OpeningRangeConfig) { c.LastEntryMinute = 1440 },
	} {
		c := DefaultOpeningRangeConfig()
		mutate(&c)
		if _, e := NewOpeningRange(c); e == nil {
			t.Fatal("invalid config silently defaulted", c)
		}
	}
	var absent *OpeningRange
	if _, e := absent.ResearchDefinition(); e == nil {
		t.Fatal("nil strategy defined")
	}
	if d := absent.EvaluateClosed(orbFixture(12), 5); d.Reason != "orb_configuration_invalid" {
		t.Fatal(d)
	}
	if d := s.EvaluateClosed(orbFixture(12), 7); d.Reason != "orb_interval_unsupported" {
		t.Fatal(d)
	}
}

func TestOpeningRangeConcurrentPrefixesArePure(t *testing.T) {
	s := orbStrategy(t)
	cs := orbFixture(12)
	orbBreak(cs, 11)
	want := s.EvaluateClosed(cs, 5)
	var wg sync.WaitGroup
	for n := 0; n < 4; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				if d := s.EvaluateClosed(cs, 5); !reflect.DeepEqual(d, want) {
					t.Error("concurrent state leaked", d)
				}
			}
		}()
	}
	wg.Wait()
}
