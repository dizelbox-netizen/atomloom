package tune

import (
	"fmt"
	"math"
	"reflect"
	"strings"
)

// ValidateThresholds rejects adjustments that could relax a configured guard.
// Zero multipliers are the legacy representation of multiplicative identity.
func ValidateThresholds(th Thresholds) error {
	v := reflect.ValueOf(th)
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		switch f.Kind() {
		case reflect.Float64:
			n := f.Float()
			if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
				return fmt.Errorf("invalid gate %s", v.Type().Field(i).Name)
			}
		case reflect.Int:
			if f.Int() < 0 {
				return fmt.Errorf("negative gate %s", v.Type().Field(i).Name)
			}
		}
	}
	if (th.TurnMult != 0 && th.TurnMult < 1) || (th.MinPriceMult != 0 && th.MinPriceMult < 1) || (th.CooldownMult != 0 && th.CooldownMult < 1) {
		return fmt.Errorf("gate multiplier would weaken a restriction")
	}
	return nil
}

func thresholdAdjustmentsPresent(th Thresholds) bool {
	// A retired stop-veto adjustment must not mask a broader active restriction.
	th.StopVetoAdd = 0
	if th.TurnMult == 1 {
		th.TurnMult = 0
	}
	if th.MinPriceMult == 1 {
		th.MinPriceMult = 0
	}
	if th.CooldownMult == 1 {
		th.CooldownMult = 0
	}
	return th != (Thresholds{})
}

func mergeThresholds(dst *Thresholds, g Thresholds) error {
	dst.MinScoreAdd += g.MinScoreAdd
	dst.RVOLAdd += g.RVOLAdd
	dst.TurnMult = or1(dst.TurnMult) * or1(g.TurnMult)
	dst.Forbidden = dst.Forbidden || g.Forbidden
	dst.CompositeGateSub += g.CompositeGateSub
	dst.ConflictSub += g.ConflictSub
	dst.BreadthAdd += g.BreadthAdd
	dst.MaxVolSub += g.MaxVolSub
	dst.PeakSub += g.PeakSub
	dst.KnifeSub += g.KnifeSub
	dst.MinPriceMult = or1(dst.MinPriceMult) * or1(g.MinPriceMult)
	dst.CooldownMult = or1(dst.CooldownMult) * or1(g.CooldownMult)
	add := func(a *int, b int) error {
		if b < 0 || *a > int(^uint(0)>>1)-b {
			return fmt.Errorf("integer gate overflow")
		}
		*a += b
		return nil
	}
	for _, v := range []struct {
		a *int
		b int
	}{{&dst.NoEntryAdd, g.NoEntryAdd}, {&dst.EntriesDaySub, g.EntriesDaySub}, {&dst.AIConfirmAdd, g.AIConfirmAdd}, {&dst.AIGateVetoSub, g.AIGateVetoSub}} {
		if err := add(v.a, v.b); err != nil {
			return err
		}
	}
	dst.WeakRvolAdd += g.WeakRvolAdd
	dst.WeakCompAdd += g.WeakCompAdd
	dst.AIMinCompAdd += g.AIMinCompAdd
	dst.AIMinRvolAdd += g.AIMinRvolAdd
	dst.AIMaxVolSub += g.AIMaxVolSub
	dst.StopVetoAdd += g.StopVetoAdd
	return ValidateThresholds(*dst)
}

// Shared executable-profile calculation. Operation mode and persistent entry
// holds are checked separately by the live provider; historical diagnostics do
// not reinterpret today's hold as a historical trading decision.
func resolvePolicyThresholds(tbl *LiveTable, c EntryCtx) (Thresholds, error) {
	th := Thresholds{TurnMult: 1, MinPriceMult: 1, CooldownMult: 1}
	if tbl == nil {
		return th, nil
	}
	apply := func(st *CellState) (bool, error) {
		if err := validateCellState(st); err != nil {
			return false, err
		}
		if !st.tightened() {
			return false, nil
		}
		base := Thresholds{MinScoreAdd: round2(float64(st.MinScoreSteps) * StepMinScore), RVOLAdd: round2(float64(st.RVOLSteps) * StepRVOL), TurnMult: turnMult(st.TurnSteps), Forbidden: st.Forbidden}
		if err := mergeThresholds(&th, base); err != nil {
			return false, err
		}
		if err := mergeThresholds(&th, st.Gates); err != nil {
			return false, err
		}
		return true, nil
	}
	if _, err := apply(tbl.Global); err != nil {
		return Thresholds{}, err
	}
	if c.Ticker != "" {
		if _, err := apply(tbl.Axes["тикер "+c.Ticker]); err != nil {
			return Thresholds{}, err
		}
	}
	for i, key := range ctxKeys(c) {
		if strings.HasPrefix(key, "тикер ") {
			continue
		}
		st := tbl.Axes[key]
		if i == 0 {
			st = tbl.Cells[key]
		}
		used, err := apply(st)
		if err != nil {
			return Thresholds{}, err
		}
		if used {
			break
		}
	}
	// Retain the existing aggregate caps for the two basic score adjustments.
	th.MinScoreAdd = math.Min(th.MinScoreAdd, HardMinScoreAdd)
	th.RVOLAdd = math.Min(th.RVOLAdd, HardRVOLAdd)
	return th, nil
}
