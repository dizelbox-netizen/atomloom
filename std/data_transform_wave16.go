package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

func registerDataTransformWave16(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.match_keyed_interval_overlaps_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: matchKeyedIntervalOverlaps},
		{Descriptor: al.Spec{Name: "records.subtract_keyed_intervals_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Records, "blockers": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: subtractKeyedIntervals},
		{Descriptor: al.Spec{Name: "records.assign_interval_lanes_int", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: assignIntervalLanes},
		{Descriptor: al.Spec{Name: "records.group_hysteresis_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "value_field": al.String, "low": al.Int, "high": al.Int, "initial": al.Bool}, Output: al.Records, Effect: al.Pure}, Apply: groupHysteresis},
		{Descriptor: al.Spec{Name: "records.group_value_transition_pairs", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "value_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: groupValueTransitionPairs},
		{Descriptor: al.Spec{Name: "records.group_materialize_value_runs", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "value_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: groupMaterializeValueRuns},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave16Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

type wave16Interval struct {
	k       string
	s, e, i int64
}

func wave16Intervals(ctx context.Context, v any) ([]wave16Interval, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, e
	}
	out := make([]wave16Interval, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		s, ok := r["start"].(int64)
		z, q := r["end"].(int64)
		if !ok || !q || s >= z {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, wave16Interval{k, s, z, int64(i)})
	}
	return out, nil
}
func wave16Sort(rows []wave16Interval) {
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.k != b.k {
			return a.k < b.k
		}
		if a.s != b.s {
			return a.s < b.s
		}
		return a.i < b.i
	})
}
func matchKeyedIntervalOverlaps(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave16Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := wave16Intervals(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave16Intervals(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if len(a)*len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0)
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, y := range b {
			if x.k != y.k {
				continue
			}
			s, z := max(x.s, y.s), min(x.e, y.e)
			if s < z {
				if len(out) == 4096 {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"left_ordinal": x.i, "right_ordinal": y.i, "start": s, "end": z})
			}
		}
	}
	return wave12Finish(ctx, out)
}
func subtractKeyedIntervals(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave16Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := wave16Intervals(ctx, in["candidates"])
	if e != nil {
		return nil, e
	}
	b, e := wave16Intervals(ctx, in["blockers"])
	if e != nil {
		return nil, e
	}
	if len(a)*len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	wave16Sort(b)
	groups := map[string][]wave16Interval{}
	for _, x := range b {
		g := groups[x.k]
		if len(g) > 0 && x.s <= g[len(g)-1].e {
			g[len(g)-1].e = max(g[len(g)-1].e, x.e)
		} else {
			g = append(g, x)
		}
		groups[x.k] = g
	}
	out := make([]any, 0)
	add := func(i, s, e int64) error {
		if len(out) == 4096 {
			return al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"candidate_ordinal": i, "start": s, "end": e})
		return nil
	}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		cursor := x.s
		for _, y := range groups[x.k] {
			if y.e <= cursor {
				continue
			}
			if y.s >= x.e {
				break
			}
			if y.s > cursor {
				if e := add(x.i, cursor, y.s); e != nil {
					return nil, e
				}
			}
			cursor = max(cursor, y.e)
			if cursor >= x.e {
				break
			}
		}
		if cursor < x.e {
			if e := add(x.i, cursor, x.e); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, out)
}
func assignIntervalLanes(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave16Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave16Intervals(ctx, in["intervals"])
	if e != nil {
		return nil, e
	}
	wave16Sort(rows)
	out := make([]any, len(rows))
	var ends []int64
	key := ""
	work := 0
	for _, x := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if x.k != key {
			ends = nil
			key = x.k
		}
		lane := 0
		for lane < len(ends) {
			work++
			if work > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			if ends[lane] <= x.s {
				break
			}
			lane++
		}
		if lane == len(ends) {
			ends = append(ends, x.e)
		} else {
			ends[lane] = x.e
		}
		out[x.i] = al.Inputs{"ordinal": x.i, "lane": int64(lane)}
	}
	return wave12Finish(ctx, out)
}
func wave16Source(ctx context.Context, in al.Inputs, n int) ([]any, string, string, error) {
	if e := wave16Start(ctx, in, n); e != nil {
		return nil, "", "", e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, "", "", e
	}
	g, e := wave12Text(in["group_field"])
	if e != nil {
		return nil, "", "", e
	}
	f, e := wave12Text(in["value_field"])
	if e != nil {
		return nil, "", "", e
	}
	return rows, g, f, nil
}
func groupHysteresis(ctx context.Context, in al.Inputs) (any, error) {
	rows, g, f, e := wave16Source(ctx, in, 6)
	if e != nil {
		return nil, e
	}
	low, p := in["low"].(int64)
	high, q := in["high"].(int64)
	initial, z := in["initial"].(bool)
	if !p || !q || !z || low >= high {
		return nil, al.Reject(al.Invalid)
	}
	states := map[string]bool{}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r[g])
		if e != nil {
			return nil, e
		}
		v, ok := r[f].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		before, ok := states[k]
		if !ok {
			before = initial
		}
		after := before
		if v >= high {
			after = true
		} else if v <= low {
			after = false
		}
		states[k] = after
		out = append(out, al.Inputs{"ordinal": int64(i), "active": after, "changed": before != after})
	}
	return wave12Finish(ctx, out)
}
func wave16Scalar(v any) (string, error) {
	switch v.(type) {
	case nil, bool, int64, string:
	default:
		return "", al.Reject(al.Invalid)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > 4096 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func groupValueTransitionPairs(ctx context.Context, in al.Inputs) (any, error) {
	rows, g, f, e := wave16Source(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	type last struct {
		wire string
		i    int64
		v    any
	}
	prev := map[string]last{}
	out := make([]any, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r[g])
		if e != nil {
			return nil, e
		}
		v, p := r[f]
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		wire, e := wave16Scalar(v)
		if e != nil {
			return nil, e
		}
		old, p := prev[k]
		if p && old.wire != wire {
			out = append(out, al.Inputs{"key": k, "before_ordinal": old.i, "after_ordinal": int64(i), "before": old.v, "after": v})
		}
		prev[k] = last{wire, int64(i), v}
	}
	return wave12Finish(ctx, out)
}
func groupMaterializeValueRuns(ctx context.Context, in al.Inputs) (any, error) {
	rows, g, f, e := wave16Source(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	type last struct {
		wire  string
		index int
	}
	prev := map[string]last{}
	out := make([]any, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r[g])
		if e != nil {
			return nil, e
		}
		v, p := r[f]
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		wire, e := wave16Scalar(v)
		if e != nil {
			return nil, e
		}
		old, p := prev[k]
		if p && old.wire == wire {
			r := out[old.index].(al.Inputs)
			r["ordinals"] = append(r["ordinals"].([]any), int64(i))
		} else {
			prev[k] = last{wire, len(out)}
			out = append(out, al.Inputs{"key": k, "value": v, "ordinals": []any{int64(i)}})
		}
	}
	return wave12Finish(ctx, out)
}
