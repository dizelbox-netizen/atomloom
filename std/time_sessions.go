package std

import (
	"math"

	al "github.com/dizelbox-netizen/atomloom"
)

const timeSessionLimit = 16384

func timeSessions(r *al.Registry) error {
	ports := al.Ports{"ticks": al.Array, "max_gap": al.Int}
	if err := add(r, "time.session_windows", ports, al.Records, timeSessionRows(false)); err != nil {
		return err
	}
	return add(r, "time.event_gaps", ports, al.Records, timeSessionRows(true))
}

func timeSessionRows(gaps bool) handler {
	return func(in al.Inputs) (any, error) {
		ticks := in["ticks"].([]any)
		threshold := in["max_gap"].(int64)
		if threshold < 0 {
			return bad()
		}
		if len(ticks) > timeSessionLimit {
			return nil, al.Reject(al.Limit)
		}
		out := []any{}
		var prev, first int64
		start := 0
		emit := func(end int) {
			out = append(out, al.Inputs{"first": first, "last": prev, "count": int64(end - start)})
		}
		for i, raw := range ticks {
			next, ok := raw.(int64)
			if !ok || (i > 0 && next <= prev) {
				return bad()
			}
			if i == 0 {
				first = next
			} else if distance := uint64(next) - uint64(prev); distance > uint64(threshold) {
				if gaps {
					if distance > math.MaxInt64 {
						return bad()
					}
					out = append(out, al.Inputs{"after": prev, "before": next, "gap": int64(distance)})
				} else {
					emit(i)
					first, start = next, i
				}
			}
			prev = next
		}
		if !gaps && len(ticks) != 0 {
			emit(len(ticks))
		}
		return out, nil
	}
}
