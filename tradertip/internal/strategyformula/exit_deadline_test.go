package strategyformula

import (
	"testing"
	"time"
)

func TestLabAgeAloneImpliesExit(t *testing.T) {
	for _, tc := range []struct {
		expr         string
		equal, after bool
	}{
		{"position.net_return > 0.02 or position.net_return < -0.02 or position.age_seconds >= 14400", true, true},
		{"14400 < position.age_seconds", false, true},
		{"14400 <= position.age_seconds", true, true},
		{"position.age_seconds > 14400", false, true},
		{"position.age_seconds < 14400", false, false},
		{"position.age_seconds >= 14400 and position.net_return > 0", false, false},
		{"(position.age_seconds > 60 or position.net_return < 0) and bars.open < bars.close", false, false},
		{"position.age_seconds >= 2 * 7200", false, false},
		{"not (position.age_seconds >= 14400)", false, false},
		{"position.net_return > 0.02", false, false},
	} {
		s, err := Compile(Rules{UniverseFormula: `bars(15,"MAGN")`, EntryFormula: "bars.close > bars.open", ExitFormula: tc.expr})
		if err != nil {
			t.Fatalf("%s: %v", tc.expr, err)
		}
		if s.ExitDueByAge(-time.Second) || s.ExitDueByAge(4*time.Hour-time.Nanosecond) ||
			s.ExitDueByAge(4*time.Hour) != tc.equal || s.ExitDueByAge(4*time.Hour+time.Nanosecond) != tc.after {
			t.Errorf("incorrect time-only exit for %s", tc.expr)
		}
	}
}
