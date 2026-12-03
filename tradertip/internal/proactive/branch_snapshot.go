package proactive

// BranchSnapshot preserves runtime fields that ordinary Branch JSON omits.
// It is an observation, not a plan or permission to enable a rule.
type BranchSnapshot struct {
	Branch       Branch  `json:"branch"`
	ATR          float64 `json:"atr"`
	MedianVolume float64 `json:"median_volume"`
}

func SnapshotBranch(b *Branch) *BranchSnapshot {
	if b == nil {
		return nil
	}
	return &BranchSnapshot{Branch: *b, ATR: b.atr, MedianVolume: b.medianVol}
}

func (s *BranchSnapshot) Restore() *Branch {
	if s == nil {
		return nil
	}
	b := s.Branch
	b.atr, b.medianVol = s.ATR, s.MedianVolume
	return &b
}
