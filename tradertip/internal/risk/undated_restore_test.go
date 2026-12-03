package risk

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestUndatedRiskRecordedHaltRequiresReview(t *testing.T) {
	at := time.Date(2026, 11, 17, 12, 0, 0, 0, MSK)
	for _, tc := range []struct {
		name string
		st   State
		cfg  Config
	}{
		{"daily_boolean", State{Halted: true, HaltReason: "saved daily halt", DayStart: 100000, DayPnL: -.04}, Config{MaxDailyLoss: .03, TradeOnGap: true}},
		{"recorded_daily_loss", State{DayStart: 100000, DayPnL: -.04}, Config{MaxDailyLoss: .03, TradeOnGap: true}},
		{"permanent_boolean", State{DrawdownHalted: true, DrawdownReason: "original review hold"}, Config{MaxDailyLoss: .03, TradeOnGap: true}},
		{"permanent_missing_reason", State{DrawdownHalted: true}, Config{MaxDailyLoss: .03, TradeOnGap: true}},
		{"disabled_config_saved_halt", State{Halted: true, HaltReason: "saved restriction"}, Config{TradeOnGap: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := New(tc.cfg)
			e.SetState(tc.st)
			st := e.State()
			entry, observed := e.CanEnterObserved(at)
			if !st.Day.IsZero() || !st.Halted || !st.DrawdownHalted || st.DrawdownReason == "" || entry.Allow || VerifyEntryObservation(observed) != nil {
				t.Fatal("undated recorded restriction became permission or an invented date", st, entry)
			}
			if tc.st.DrawdownReason != "" && st.DrawdownReason != tc.st.DrawdownReason {
				t.Fatal("original review reason was replaced", st)
			}
			// Obtaining a fresh valuation does not establish the missing date
			// or settle the restriction's original financial history.
			st, update := e.UpdateObserved(110000, at)
			if !st.DrawdownHalted || VerifyUpdateObservation(update) != nil {
				t.Fatal("fresh capital or observed replay erased the review hold", st)
			}
			raw, err := json.Marshal(st)
			if err != nil {
				t.Fatal(err)
			}
			var saved State
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			restarted := New(tc.cfg)
			restarted.SetState(saved)
			if !restarted.Update(120000, at.AddDate(0, 0, 1)).DrawdownHalted || restarted.CanEnter(at.AddDate(0, 0, 1)).Allow {
				t.Fatal("restart or next session erased the undated restriction")
			}
		})
	}
}

func TestUndatedRiskNonfiniteDailyStateKeepsSerializableReview(t *testing.T) {
	at := time.Date(2026, 11, 17, 12, 0, 0, 0, MSK)
	for _, field := range []string{"baseline", "pnl"} {
		for _, value := range []struct {
			name string
			v    float64
		}{{"nan", math.NaN()}, {"positive_infinity", math.Inf(1)}, {"negative_infinity", math.Inf(-1)}} {
			t.Run(field+"_"+value.name, func(t *testing.T) {
				st := State{DayStart: 100000}
				if field == "baseline" {
					st.DayStart = value.v
				} else {
					st.DayPnL = value.v
				}
				e := New(Config{MaxDailyLoss: .03, TradeOnGap: true})
				e.SetState(st)
				if !e.State().DrawdownHalted || e.CanEnter(at).Allow {
					t.Fatal("nonfinite undated history authorized entry", e.State())
				}
				if _, err := json.Marshal(e.State()); err != nil {
					t.Fatal("reconciliation hold cannot be persisted", err)
				}
			})
		}
	}
}

func TestUndatedRiskFreshDisabledAndLifetimeOnlyCompatibility(t *testing.T) {
	at := time.Date(2026, 11, 17, 12, 0, 0, 0, MSK)
	for _, tc := range []struct {
		name string
		cfg  Config
		st   State
	}{
		{"fresh", Config{MaxDailyLoss: .03, TradeOnGap: true}, State{}},
		{"optional_daily_disabled", Config{TradeOnGap: true}, State{DayStart: 100000, DayPnL: -.04}},
		{"lifetime_peak_only", Config{MaxDrawdown: .10, TradeOnGap: true}, State{DrawdownVersion: 1, PeakEquity: 100000, Drawdown: .01}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := New(tc.cfg)
			e.SetState(tc.st)
			if !e.CanEnter(at).Allow || e.Update(110000, at).Halted {
				t.Fatal("fresh/optional/lifetime-only input gained an unrelated halt", e.State())
			}
		})
	}
}
