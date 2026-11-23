package tune

// Expired restrictions become research proposals. Calendar age alone never
// removes a ban or establishes a statistical trading advantage.

import (
	"sort"
	"time"
)

// ttlSweepInterval — как часто фоновый тикер проверяет истёкшие TTL запретов.
const ttlSweepInterval = 10 * time.Minute

// relaxExpiredForbidden creates a persistent candidate for expired bans,
// including in observe mode. It never changes the actual restriction.
func (p *LiveProvider) relaxExpiredForbidden(at time.Time) {
	if p.mode == ModeOff {
		return
	}
	var changes []PolicyDelta
	for _, scope := range []struct {
		name   string
		states map[string]*CellState
	}{{"axis", p.tbl.Axes}, {"cell", p.tbl.Cells}} {
		keys := make([]string, 0, len(scope.states))
		for key := range scope.states {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			st := scope.states[key]
			if st == nil || !st.Forbidden || st.LastTighten == "" {
				continue
			}
			tightened := parseOr(st.LastTighten, time.Time{})
			if tightened.IsZero() || at.Sub(tightened) <= time.Duration(RelaxForbiddenAfterDays)*24*time.Hour {
				continue
			}
			after := *st
			after.Forbidden = false
			changes = append(changes, PolicyDelta{Scope: scope.name, Key: key, Before: *st, After: after})
		}
	}
	if len(changes) > 0 {
		p.proposePolicyLocked("ttl", changes, at)
	}
}
