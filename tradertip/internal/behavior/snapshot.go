package behavior

import "slices"

// Clone preserves fields that JSON intentionally omits, including descriptive
// GapStat.Lo/Hi. Actual gap classification still uses the policy's gapBounds.
func (s *StockBehavior) Clone() *StockBehavior {
	if s == nil {
		return nil
	}
	c := *s
	c.Gaps = slices.Clone(s.Gaps)
	c.StreakUp = slices.Clone(s.StreakUp)
	c.StreakDn = slices.Clone(s.StreakDn)
	c.Drawdowns = slices.Clone(s.Drawdowns)
	c.Week = slices.Clone(s.Week)
	return &c
}

func CloneMap(src map[string]*StockBehavior) map[string]*StockBehavior {
	if src == nil {
		return nil
	}
	dst := make(map[string]*StockBehavior, len(src))
	for k, v := range src {
		dst[k] = v.Clone()
	}
	return dst
}

// PolicySnapshot exposes the actual built-in classification thresholds as
// values. It carries no approval and never shares the mutable bounds slice.
func PolicySnapshot() map[string]any {
	return map[string]any{
		"schema": Schema, "minStudyDays": MinStudyDays, "gapBounds": slices.Clone(gapBounds), "minGapN": minGapN,
		"minStreakN": minStreakN, "minDDN": minDDN, "minGapMean": minGapMean,
		"minCont": minCont, "ddVetoUp": ddVetoUp, "ddVetoDn": ddVetoDn,
		"scorePerPct": scorePerPct, "maxScoreAdd": maxScoreAdd, "stableMinEv": stableMinEv,
	}
}
