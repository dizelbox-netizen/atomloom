package std

import (
	"cmp"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const intervalTimeInputRows = 4096
const intervalTimeOutputRows = 8192

type intervalTimeRange struct {
	start, end int64
}

func registerIntervalTime(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		fn   handler
	}{
		{"time.interval_union", al.Ports{"intervals": al.Records}, intervalTimeUnion},
		{"time.interval_intersection", al.Ports{"left": al.Records, "right": al.Records}, intervalTimeIntersect},
		{"time.interval_subtract", al.Ports{"base": al.Records, "remove": al.Records}, intervalTimeSubtract},
	} {
		if e := add(r, op.name, op.in, al.Records, op.fn); e != nil {
			return e
		}
	}
	return registerLabeledCoalescing(r)
}

func intervalTimeNormalize(raw []any) ([]intervalTimeRange, error) {
	if len(raw) > intervalTimeInputRows {
		return nil, al.Reject(al.Limit)
	}
	ranges := make([]intervalTimeRange, 0, len(raw))
	for _, v := range raw {
		r := v.(al.Inputs)
		start, startOK := r["start"].(int64)
		end, endOK := r["end"].(int64)
		if len(r) != 2 || !startOK || !endOK || start >= end {
			return nil, al.Reject(al.Invalid)
		}
		ranges = append(ranges, intervalTimeRange{start, end})
	}
	slices.SortFunc(ranges, func(a, b intervalTimeRange) int {
		if order := cmp.Compare(a.start, b.start); order != 0 {
			return order
		}
		return cmp.Compare(a.end, b.end)
	})
	out := ranges[:0]
	for _, current := range ranges {
		if n := len(out); n > 0 && current.start <= out[n-1].end {
			out[n-1].end = max(out[n-1].end, current.end)
		} else {
			out = append(out, current)
		}
	}
	return out, nil
}

func intervalTimeRows(ranges []intervalTimeRange) (any, error) {
	if len(ranges) > intervalTimeOutputRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(ranges))
	for _, r := range ranges {
		out = append(out, al.Inputs{"start": r.start, "end": r.end})
	}
	return out, nil
}

func intervalTimeUnion(in al.Inputs) (any, error) {
	ranges, e := intervalTimeNormalize(in["intervals"].([]any))
	if e != nil {
		return nil, e
	}
	return intervalTimeRows(ranges)
}

func intervalTimeIntersect(in al.Inputs) (any, error) {
	left, e := intervalTimeNormalize(in["left"].([]any))
	if e != nil {
		return nil, e
	}
	right, e := intervalTimeNormalize(in["right"].([]any))
	if e != nil {
		return nil, e
	}
	out := make([]intervalTimeRange, 0)
	for i, j := 0, 0; i < len(left) && j < len(right); {
		a, b := left[i], right[j]
		if lo, hi := max(a.start, b.start), min(a.end, b.end); lo < hi {
			out = append(out, intervalTimeRange{lo, hi})
		}
		if a.end <= b.end {
			i++
		}
		if b.end <= a.end {
			j++
		}
	}
	return intervalTimeRows(out)
}

func intervalTimeSubtract(in al.Inputs) (any, error) {
	base, e := intervalTimeNormalize(in["base"].([]any))
	if e != nil {
		return nil, e
	}
	remove, e := intervalTimeNormalize(in["remove"].([]any))
	if e != nil {
		return nil, e
	}
	out := make([]intervalTimeRange, 0)
	j := 0
	for _, source := range base {
		cursor := source.start
		for j < len(remove) && remove[j].end <= cursor {
			j++
		}
		for j < len(remove) && remove[j].start < source.end {
			cut := remove[j]
			if cursor < cut.start {
				out = append(out, intervalTimeRange{cursor, cut.start})
			}
			if cut.end >= source.end {
				cursor = source.end
				// This interval can also cut the next source range.
				break
			}
			cursor = cut.end
			j++
		}
		if cursor < source.end {
			out = append(out, intervalTimeRange{cursor, source.end})
		}
	}
	return intervalTimeRows(out)
}
