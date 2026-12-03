package risk

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"
)

func TestRestoreRecordedDrawdownReinstatesPermanentLimit(t *testing.T) {
	day := time.Date(2026, 11, 17, 0, 0, 0, 0, MSK)
	for _, drawdown := range []float64{.10, .12, 1} {
		for _, halted := range []bool{false, true} {
			t.Run(fmt.Sprintf("drawdown_%.2f_halted_%t", drawdown, halted), func(t *testing.T) {
				cfg := Config{MaxDrawdown: .10, TradeOnGap: true}
				saved := State{Day: day, DayStart: 100000, DrawdownVersion: 1,
					PeakEquity: 100000, Drawdown: drawdown, Halted: halted}
				e := New(cfg)
				e.SetState(saved)
				st := e.State()
				if !st.Halted || !st.DrawdownHalted || st.DrawdownReason == "" || e.CanEnter(day.Add(12*time.Hour)).Allow {
					t.Fatal("recorded total drawdown breach did not restore its permanent entry halt", st)
				}
				// Recovery of equity and a new session cannot erase an already
				// observed crossing of the lifetime drawdown limit.
				st = e.Update(110000, day.AddDate(0, 0, 1))
				if !st.Halted || !st.DrawdownHalted || st.Drawdown != 0 || st.PeakEquity != 110000 {
					t.Fatal("new day/equity recovery cleared the restored limit", st)
				}
				raw, err := json.Marshal(st)
				if err != nil {
					t.Fatal(err)
				}
				var copy State
				if err := json.Unmarshal(raw, &copy); err != nil {
					t.Fatal(err)
				}
				restarted := New(cfg)
				restarted.SetState(copy)
				st = restarted.Update(120000, day.AddDate(0, 0, 2))
				if !st.DrawdownHalted || restarted.CanEnter(day.AddDate(0, 0, 2)).Allow {
					t.Fatal("restored halt lost after serialization and restart", st)
				}
			})
		}
	}
}

func TestRestoreDrawdownMissingBooleanFieldsFailsClosed(t *testing.T) {
	// The numeric loss survives in a readable checkpoint even when redundant
	// boolean fields are omitted. Permission must not follow from zero values.
	raw := []byte(`{"Day":"2026-11-17T00:00:00+03:00","DayStart":88000,"DrawdownVersion":1,"PeakEquity":100000,"Drawdown":0.12}`)
	var saved State
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	e := New(Config{MaxDrawdown: .10, TradeOnGap: true})
	e.SetState(saved)
	if got := e.State(); !got.DrawdownHalted || e.CanEnter(saved.Day.Add(12*time.Hour)).Allow {
		t.Fatal("omitted checkpoint booleans authorized a recorded breached limit", got)
	}
}

func TestRestoreDrawdownBelowThresholdAndDisabledLimitRemainCompatible(t *testing.T) {
	day := time.Date(2026, 11, 17, 0, 0, 0, 0, MSK)
	for _, tc := range []struct {
		name            string
		limit, drawdown float64
	}{
		{"below", .1, .05},
		{"adjacent_below", .1, math.Nextafter(.1, 0)},
		{"at_peak", .1, 0},
		{"optional_disabled", 0, .12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := New(Config{MaxDrawdown: tc.limit, TradeOnGap: true})
			e.SetState(State{Day: day, DayStart: 100000, DrawdownVersion: 1, PeakEquity: 100000, Drawdown: tc.drawdown})
			if !e.CanEnter(day.Add(12*time.Hour)).Allow || e.Update(110000, day.AddDate(0, 0, 1)).Halted {
				t.Fatal("valid or optionally disabled state gained a new halt", e.State())
			}
		})
	}
}

func TestRestoreDrawdownObservedReplayPreservesRecordedHold(t *testing.T) {
	day := time.Date(2026, 11, 17, 0, 0, 0, 0, MSK)
	e := New(Config{MaxDrawdown: .10, TradeOnGap: true})
	e.SetState(State{Day: day, DayStart: 88000, DrawdownVersion: 1, PeakEquity: 100000, Drawdown: .12})
	st, update := e.UpdateObserved(110000, day.AddDate(0, 0, 1))
	entry, observed := e.CanEnterObserved(day.AddDate(0, 0, 1))
	if !st.DrawdownHalted || entry.Allow || VerifyUpdateObservation(update) != nil || VerifyEntryObservation(observed) != nil {
		t.Fatal("native observations lost or could not replay the restored hold", st, entry)
	}
}
