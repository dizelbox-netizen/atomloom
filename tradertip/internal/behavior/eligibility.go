package behavior

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const MinStudyDays = 120

// ValidateAt checks source identity, finite statistics and causal availability.
// It does not independently validate an edge, authenticate the source file or
// establish that daily-return rules are useful for intraday trading.
func (s *StockBehavior) ValidateAt(ticker string, at time.Time) error {
	if s == nil {
		return fmt.Errorf("behavior_passport_missing")
	}
	if at.IsZero() || ticker == "" || ticker != strings.ToUpper(strings.TrimSpace(ticker)) || s.Ticker != ticker {
		return fmt.Errorf("behavior_identity_invalid")
	}
	if s.Days < MinStudyDays || s.First.IsZero() || s.Last.IsZero() || s.First.After(s.Last) {
		return fmt.Errorf("behavior_period_invalid")
	}
	msk := time.FixedZone("MSK", 3*3600)
	if s.Last.In(msk).Format("2006-01-02") >= at.In(msk).Format("2006-01-02") {
		return fmt.Errorf("behavior_passport_not_available")
	}
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	prob := func(v float64) bool { return finite(v) && v >= 0 && v <= 1 }
	for _, v := range []float64{s.RangeMed, s.ADR, s.Momentum} {
		if !finite(v) || v < 0 {
			return fmt.Errorf("behavior_statistics_invalid")
		}
	}
	if s.VolMed < 0 || s.Momentum > 1 || (len(s.Gaps) != 0 && len(s.Gaps) != len(gapBounds)-1) {
		return fmt.Errorf("behavior_statistics_invalid")
	}
	for _, g := range s.Gaps {
		if g.N < 0 || !prob(g.UpClose) || !finite(g.Mean) || !finite(g.Lo) || !finite(g.Hi) {
			return fmt.Errorf("behavior_gap_invalid")
		}
	}
	for _, list := range [][]StreakStat{s.StreakUp, s.StreakDn} {
		seen := map[int]bool{}
		for _, st := range list {
			if st.K < 1 || st.K > 4 || seen[st.K] || st.N < 0 || !prob(st.Continue) || !finite(st.Mean) {
				return fmt.Errorf("behavior_streak_invalid")
			}
			seen[st.K] = true
		}
	}
	seen := map[int]bool{}
	for _, dd := range s.Drawdowns {
		if dd.Bucket < 1 || dd.Bucket > 3 || seen[dd.Bucket] || dd.N < 0 || dd.RecMed < 0 || !prob(dd.Up5) || !finite(dd.Mean5) {
			return fmt.Errorf("behavior_drawdown_invalid")
		}
		seen[dd.Bucket] = true
	}
	for _, w := range s.Week {
		if w.Wd < 0 || w.Wd > 4 || w.N < 0 || !prob(w.Up) || !finite(w.Mean) {
			return fmt.Errorf("behavior_week_invalid")
		}
	}
	return nil
}

// RequiredContextDays derives coverage from rules that can actually trigger.
// A short history cannot stand in for the trained twenty-day drawdown window.
func (s *StockBehavior) RequiredContextDays() int {
	n := 2
	if s == nil {
		return n
	}
	for _, list := range [][]StreakStat{s.StreakUp, s.StreakDn} {
		for _, st := range list {
			if float64(st.N) >= minStreakN && st.Stable && st.Continue >= minCont && n < 5 {
				n = 5
			}
		}
	}
	for _, dd := range s.Drawdowns {
		if float64(dd.N) >= minDDN && dd.Stable && (dd.Up5 <= ddVetoUp || dd.Up5 >= ddVetoDn) {
			return 21
		}
	}
	return n
}
