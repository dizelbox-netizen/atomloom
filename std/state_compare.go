package std

import al "github.com/dizelbox-netizen/atomloom"

type stateComparisonSegment struct {
	start, end int64
	label      string
}

func registerStateCompare(r *al.Registry) error {
	return add(r, "state.compare_segments", al.Ports{"actual": al.Records, "expected": al.Records}, al.Records, compareStateSegments)
}

func parseStateComparisonSegments(raw []any) ([]stateComparisonSegment, error) {
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > stateTransitionMaxRows+1 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]stateComparisonSegment, 0, len(raw))
	for i, value := range raw {
		row := value.(al.Inputs)
		start, a := row["start"].(int64)
		end, b := row["end"].(int64)
		label, c := row["state"].(string)
		if len(row) != 3 || !a || !b || !c || start >= end || i > 0 && out[i-1].end != start {
			return nil, al.Reject(al.Invalid)
		}
		if e := stateTransitionLabel(label); e != nil {
			return nil, e
		}
		out = append(out, stateComparisonSegment{start, end, label})
	}
	return out, nil
}

func compareStateSegments(in al.Inputs) (any, error) {
	actual, e := parseStateComparisonSegments(in["actual"].([]any))
	if e != nil {
		return nil, e
	}
	expected, e := parseStateComparisonSegments(in["expected"].([]any))
	if e != nil {
		return nil, e
	}
	start := actual[0].start
	end := actual[len(actual)-1].end
	if start != expected[0].start || end != expected[len(expected)-1].end {
		return nil, al.Reject(al.Invalid)
	}
	out := newStateTransitionOutput()
	var mismatch al.Inputs
	flush := func() error {
		if mismatch == nil {
			return nil
		}
		e := out.add(mismatch)
		mismatch = nil
		return e
	}
	for i, j := 0, 0; start < end; {
		a, b := actual[i], expected[j]
		next := min(a.end, b.end)
		same := a.label == b.label
		if mismatch != nil && (same || mismatch["actual"] != a.label || mismatch["expected"] != b.label) {
			if e := flush(); e != nil {
				return nil, e
			}
		}
		if !same {
			if mismatch == nil {
				mismatch = al.Inputs{"start": start, "actual": a.label, "expected": b.label}
			}
			mismatch["end"] = next
		}
		if a.end == next {
			i++
		}
		if b.end == next {
			j++
		}
		start = next
	}
	if e := flush(); e != nil {
		return nil, e
	}
	return out.rows, nil
}
