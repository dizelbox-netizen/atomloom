package tune

import (
	"fmt"
	"math"
)

const PolicyStateSchema = 1

// Valid structure establishes neither broker authenticity nor a release.
// Reject execution adjustments that could lower configured safeguards.
func validatePolicyTable(t *LiveTable) error {
	if t == nil || t.SchemaVersion < 0 || t.SchemaVersion > PolicyStateSchema || t.Version < 0 {
		return fmt.Errorf("unsupported or invalid policy schema")
	}
	check := func(global *CellState, cells, axes map[string]*CellState) error {
		if err := validateCellState(global); err != nil {
			return err
		}
		for _, states := range []map[string]*CellState{cells, axes} {
			for key, st := range states {
				if err := validateCellState(st); err != nil {
					return fmt.Errorf("invalid policy state %q: %w", key, err)
				}
			}
		}
		return nil
	}
	if err := check(t.Global, t.Cells, t.Axes); err != nil {
		return err
	}
	for _, s := range t.Versions {
		if s.Version < 0 {
			return fmt.Errorf("invalid prior policy version")
		}
		if err := check(s.Global, s.Cells, s.Axes); err != nil {
			return err
		}
	}
	if t.EntryHold != nil {
		if err := validateEntryHold(t.EntryHold); err != nil {
			return err
		}
	}
	if t.LedgerSHA256 != "" && !validHistoricalHash(t.LedgerSHA256) {
		return fmt.Errorf("invalid financial checkpoint fingerprint")
	}
	if err := validateBanditEvidence(t.BanditEvidence); err != nil {
		return err
	}
	return nil
}

func validateCellState(st *CellState) error {
	if st == nil {
		return nil
	}
	if st.MinScoreSteps < 0 || st.RVOLSteps < 0 || st.TurnSteps < 0 || st.ExtraSteps < 0 || st.N < 0 || st.Wins < 0 || st.Wins > st.N || st.SinceChange < 0 || st.GrossSq < 0 {
		return fmt.Errorf("invalid policy steps or counters")
	}
	for _, v := range []float64{st.PnL, st.GrossSum, st.GrossSq} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("non-finite policy aggregate")
		}
	}
	if err := ValidateThresholds(st.Gates); err != nil {
		return err
	}
	g := st.Gates
	// These bounds already belong to the gate contract. They also prevent
	// overflow when several adjustments are added to configured integer limits.
	if g.NoEntryAdd > MaxNoEntryAdd || g.EntriesDaySub > MaxEntriesDaySub || g.AIConfirmAdd > MaxAIConfirmAdd || g.AIGateVetoSub > MaxAIGateVetoSub {
		return fmt.Errorf("gate exceeds its existing limit")
	}
	return nil
}

func cloneCell(st *CellState) *CellState {
	if st == nil {
		return nil
	}
	c := *st
	c.RecentLosses = append([]string(nil), st.RecentLosses...)
	return &c
}

func cloneProfileSnapshot(s ProfileSnapshot) ProfileSnapshot {
	s.Global = cloneCell(s.Global)
	s.Cells = copyStates(s.Cells)
	s.Axes = copyStates(s.Axes)
	return s
}
