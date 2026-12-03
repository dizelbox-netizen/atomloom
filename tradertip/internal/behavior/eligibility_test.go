package behavior

import (
	"math"
	"testing"
	"time"
)

func TestBehaviorEligibilityRejectsUnavailableOrInvalidStudies(t *testing.T) {
	at := time.Date(2026, 10, 15, 11, 0, 0, 0, time.FixedZone("MSK", 10800))
	valid := StockBehavior{Ticker: "SBER", Days: MinStudyDays, First: at.AddDate(-1, 0, 0), Last: at.AddDate(0, 0, -1)}
	if err := valid.ValidateAt("SBER", at); err != nil {
		t.Fatal(err)
	}
	changes := []func(*StockBehavior){func(s *StockBehavior) { s.Ticker = "GAZP" }, func(s *StockBehavior) { s.Last = at }, func(s *StockBehavior) { s.Last = time.Time{} }, func(s *StockBehavior) { s.Days = 1 }, func(s *StockBehavior) { s.Gaps = []GapStat{{N: 100, Mean: math.NaN()}} }, func(s *StockBehavior) { s.StreakUp = []StreakStat{{K: 2, N: 100, Continue: 1.1}} }, func(s *StockBehavior) { s.Drawdowns = []DDStat{{Bucket: 1, N: 100, Up5: -.1}} }}
	for _, change := range changes {
		s := valid
		change(&s)
		if s.ValidateAt("SBER", at) == nil {
			t.Fatal("invalid study accepted")
		}
	}
	if (*StockBehavior)(nil).ValidateAt("SBER", at) == nil {
		t.Fatal("nil study accepted")
	}
}

func TestBehaviorContextCoverageFollowsRuleWindows(t *testing.T) {
	s := &StockBehavior{}
	if s.RequiredContextDays() != 2 {
		t.Fatal("gap context does not need two days")
	}
	s.StreakUp = []StreakStat{{K: 4, N: 200, Stable: true, Continue: .6}}
	if s.RequiredContextDays() != 5 {
		t.Fatal("capped streak coverage missing")
	}
	s.Drawdowns = []DDStat{{Bucket: 1, N: 100, Stable: true, Up5: .2}}
	if s.RequiredContextDays() != 21 {
		t.Fatal("twenty-day drawdown coverage missing")
	}
}
