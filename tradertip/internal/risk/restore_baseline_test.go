package risk

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestRestoreMissingDailyBaselineCannotEstablishFreshCapital(t *testing.T) {
	day := time.Date(2026, 11, 5, 0, 0, 0, 0, MSK)
	for _, baseline := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		t.Run(fmtBaseline(baseline), func(t *testing.T) {
			e := New(Config{MaxDailyLoss: .03, TradeOnGap: true})
			e.SetState(State{Day: day, DayStart: baseline})
			if _, err := json.Marshal(e.State()); err != nil {
				t.Fatal("invalid scalar prevented persisting the reconciliation hold", err)
			}
			if e.CanEnter(day.Add(12 * time.Hour)).Allow {
				t.Fatal("unknown saved daily baseline authorized entry before valuation")
			}
			st := e.Update(96000, day.Add(12*time.Hour))
			if !st.Halted || e.CanEnter(day.Add(13*time.Hour)).Allow {
				t.Fatal("unknown saved baseline was replaced with current equity, erasing daily loss", st)
			}
			// A new day cannot restore missing history. Preserve the hold on restart.
			restored := New(e.Config())
			restored.SetState(st)
			if !restored.Update(99000, day.AddDate(0, 0, 1)).Halted {
				t.Fatal("reconciliation hold lost after restart/day rollover")
			}
		})
	}
}

func TestRestoreDailyNonfiniteReturnRequiresReconciliation(t *testing.T) {
	day := time.Date(2026, 11, 5, 0, 0, 0, 0, MSK)
	for _, pnl := range []float64{math.NaN(), math.Inf(-1), math.Inf(1)} {
		e := New(Config{MaxDailyLoss: .03, TradeOnGap: true})
		e.SetState(State{Day: day, DayStart: 100000, DayPnL: pnl})
		if e.CanEnter(day.Add(12 * time.Hour)).Allow {
			t.Fatal("nonfinite saved return accepted")
		}
		if _, err := json.Marshal(e.State()); err != nil {
			t.Fatal("reconciliation hold cannot be persisted", err)
		}
		if st := e.Update(99000, day.AddDate(0, 0, 1)); !st.Halted {
			t.Fatal("invalid saved return lost its hold", st)
		}
	}
}

func fmtBaseline(v float64) string {
	if math.IsNaN(v) {
		return "nan"
	}
	if math.IsInf(v, 0) {
		return "infinity"
	}
	if v < 0 {
		return "negative"
	}
	return "missing-zero"
}

func TestRestoreRecordedDailyLossReinstatesCrossedLimit(t *testing.T) {
	day := time.Date(2026, 11, 5, 0, 0, 0, 0, MSK)
	for _, loss := range []float64{-.03, -.04, -1} {
		e := New(Config{MaxDailyLoss: .03, TradeOnGap: true})
		e.SetState(State{Day: day, DayStart: 100000, DayPnL: loss})
		if e.CanEnter(day.Add(12 * time.Hour)).Allow {
			t.Fatal("recorded threshold breach was not restored", loss)
		}
		// A later recovery to 99k must not erase the previously crossed 3% gate.
		st := e.Update(99000, day.Add(13*time.Hour))
		if !st.Halted || math.Abs(st.DayPnL+.01) > 1e-12 || st.DayStart != 100000 {
			t.Fatal("same-day recovery erased crossed loss threshold", st)
		}
		if e.Update(99000, day.AddDate(0, 0, 1)).Halted {
			t.Fatal("ordinary valid daily loss halt did not roll over")
		}
	}
}

func TestRestoreDailyBaselineKeepsFreshAndValidStatesCompatible(t *testing.T) {
	day := time.Date(2026, 11, 5, 0, 0, 0, 0, MSK)
	for _, saved := range []State{{}, {Day: day, DayStart: 100000, DayPnL: -.01}} {
		e := New(Config{MaxDailyLoss: .03, TradeOnGap: true})
		e.SetState(saved)
		if st := e.Update(100000, day.Add(12*time.Hour)); st.Halted {
			t.Fatal("valid/fresh state blocked", st)
		}
	}
	// An optional disabled daily sandbox limit stays disabled; LIVE preflight
	// independently requires owner-defined nonzero limits.
	e := New(Config{TradeOnGap: true})
	e.SetState(State{Day: day, DayStart: 0})
	if st := e.Update(100000, day.Add(12*time.Hour)); st.Halted {
		t.Fatal("disabled optional gate changed", st)
	}
}
