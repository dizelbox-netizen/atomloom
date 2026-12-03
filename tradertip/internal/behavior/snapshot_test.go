package behavior

import "testing"

func TestBehaviorClonePreservesAllCollectionsAndDescriptiveBounds(t *testing.T) {
	s := &StockBehavior{Ticker: "SBER", Gaps: []GapStat{{Lo: -2, Hi: -1, N: 200, Mean: 1}}, StreakUp: []StreakStat{{K: 2}}, StreakDn: []StreakStat{{K: 3}}, Drawdowns: []DDStat{{Bucket: 1}}, Week: []WeekStat{{Wd: 1}}}
	c := s.Clone()
	s.Gaps[0].Lo = -9
	s.StreakUp[0].K = 9
	s.StreakDn[0].K = 9
	s.Drawdowns[0].Bucket = 9
	s.Week[0].Wd = 9
	if c.Gaps[0].Lo != -2 || c.Gaps[0].Hi != -1 || c.StreakUp[0].K != 2 || c.StreakDn[0].K != 3 || c.Drawdowns[0].Bucket != 1 || c.Week[0].Wd != 1 {
		t.Fatal("behavior passport clone lost or shared fields")
	}
	bounds := PolicySnapshot()["gapBounds"].([]float64)
	bounds[0] = 123
	if PolicySnapshot()["gapBounds"].([]float64)[0] == 123 {
		t.Fatal("policy snapshot exposed global bounds")
	}
}

func TestBehaviorDescriptiveGapBoundsAreNotClassifierPolicy(t *testing.T) {
	s := &StockBehavior{Gaps: make([]GapStat, 7)}
	s.Gaps[1] = GapStat{Lo: -2, Hi: -1, N: 200, Stable: true, Mean: 1, UpClose: .8}
	before := s.Prior(DayCtx{GapPct: -1.5})
	s.Gaps[1].Lo, s.Gaps[1].Hi = 10, 11
	if after := s.Prior(DayCtx{GapPct: -1.5}); after != before || before.MinScoreAdd == 0 {
		t.Fatal("descriptive bounds incorrectly treated as actual classification inputs")
	}
}
