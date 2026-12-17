package strategyformula

import "time"

// ExitDueByAge proves that the elapsed time alone implies an exit. Unlike
// HasExitAgeBeyond, it must not descend into conjunctions, negations, history
// operators, or computed thresholds. Use the same seconds as Decide.
func (s *Strategy) ExitDueByAge(age time.Duration) bool {
	if s == nil || s.exit == nil || age < 0 {
		return false
	}
	return matchesExitAge(s.exit.root, age.Seconds())
}

func matchesExitAge(n *node, age float64) bool {
	if n.op != "binary" {
		return false
	}
	a, b := n.args[0], n.args[1]
	switch n.name {
	case "or":
		return matchesExitAge(a, age) || matchesExitAge(b, age)
	case "<", "<=":
		a, b = b, a
	case ">", ">=":
	default:
		return false
	}
	if a.op != "field" || a.name != "position.age_seconds" || b.op != "number" {
		return false
	}
	return age > b.number || (age == b.number && (n.name == ">=" || n.name == "<="))
}
