package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"sort"
)

func registerDataTransformWave14(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_checked_field_patches", Version: "1.0.0", Inputs: al.Ports{"before": al.Records, "after": al.Records, "key_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: buildCheckedFieldPatches},
		{Descriptor: al.Spec{Name: "records.invert_checked_field_patches", Version: "1.0.0", Inputs: al.Ports{"patches": al.Records, "key_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: invertCheckedFieldPatches},
		{Descriptor: al.Spec{Name: "records.expand_match_pairs", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: expandMatchPairs},
		{Descriptor: al.Spec{Name: "records.factor_representative_rows", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: factorRepresentativeRows},
		{Descriptor: al.Spec{Name: "records.expand_representative_rows", Version: "1.0.0", Inputs: al.Ports{"representatives": al.Records, "mapping": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: expandRepresentativeRows},
		{Descriptor: al.Spec{Name: "records.group_rolling_distinct_count", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "value_field": al.String, "width": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: groupRollingDistinctCount},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave14Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave14Cell(v any, p bool) al.Inputs { return al.Inputs{"present": p, "value": v} }
func buildCheckedFieldPatches(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave14Start(ctx, in, 3); e != nil {
		return nil, e
	}
	key, e := wave12Text(in["key_field"])
	if e != nil {
		return nil, e
	}
	before, e := wave12Rows(in["before"])
	if e != nil {
		return nil, e
	}
	after, e := wave12Rows(in["after"])
	if e != nil {
		return nil, e
	}
	index := func(rows []any) (map[string]al.Inputs, error) {
		m := map[string]al.Inputs{}
		for _, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row := raw.(al.Inputs)
			k, e := wave12Text(row[key])
			if e != nil {
				return nil, e
			}
			if _, ok := m[k]; ok {
				return nil, al.Reject(al.Conflict)
			}
			for f := range row {
				if _, e := wave12Text(f); e != nil {
					return nil, e
				}
			}
			m[k] = row
		}
		return m, nil
	}
	a, e := index(before)
	if e != nil {
		return nil, e
	}
	b, e := index(after)
	if e != nil {
		return nil, e
	}
	if len(a) != len(b) {
		return nil, al.Reject(al.Conflict)
	}
	out := make([]any, 0)
	for _, raw := range before {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := raw.(al.Inputs)
		k := x[key].(string)
		y, ok := b[k]
		if !ok {
			return nil, al.Reject(al.Conflict)
		}
		fields := map[string]bool{}
		for f := range x {
			fields[f] = true
		}
		for f := range y {
			fields[f] = true
		}
		names := make([]string, 0, len(fields))
		for f := range fields {
			if f != key {
				names = append(names, f)
			}
		}
		sort.Strings(names)
		for _, f := range names {
			v, p := x[f]
			w, q := y[f]
			if p == q && reflect.DeepEqual(v, w) {
				continue
			}
			if len(out) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"key": k, "field": f, "before": wave14Cell(v, p), "after": wave14Cell(w, q)})
		}
	}
	return wave12Finish(ctx, out)
}
func invertCheckedFieldPatches(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave14Start(ctx, in, 2); e != nil {
		return nil, e
	}
	key, e := wave12Text(in["key_field"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["patches"])
	if e != nil {
		return nil, e
	}
	cellOK := func(v any) bool {
		m, ok := v.(al.Inputs)
		if !ok || len(m) != 2 {
			return false
		}
		p, pok := m["present"].(bool)
		val, vok := m["value"]
		return pok && vok && (p || val == nil)
	}
	out := make([]any, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		f, e := wave12Text(r["field"])
		if e != nil {
			return nil, e
		}
		if f == key || !cellOK(r["before"]) || !cellOK(r["after"]) {
			return nil, al.Reject(al.Invalid)
		}
		out[len(rows)-1-i] = al.Inputs{"key": k, "field": f, "before": r["after"], "after": r["before"]}
	}
	return wave12Finish(ctx, out)
}
func wave14Ordinal(v any, n int) (int, bool) {
	x, ok := v.(int64)
	return int(x), ok && x >= 0 && x < int64(n)
}
func expandMatchPairs(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave14Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := wave12Rows(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave12Rows(in["right"])
	if e != nil {
		return nil, e
	}
	p, e := wave12Rows(in["pairs"])
	if e != nil {
		return nil, e
	}
	// Track serialized row sizes before duplicate expansion, keeping allocation bounded.
	sizes := func(rows []any) []int {
		out := make([]int, len(rows))
		for i, v := range rows {
			bs, _ := json.Marshal(v)
			out[i] = len(bs)
		}
		return out
	}
	as, bs := sizes(a), sizes(b)
	total := 0
	out := make([]any, 0, len(p))
	for i, raw := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		l, ok := wave14Ordinal(r["left_ordinal"], len(a))
		rr, q := wave14Ordinal(r["right_ordinal"], len(b))
		if !ok || !q {
			return nil, al.Reject(al.Invalid)
		}
		total += as[l] + bs[rr]
		if total > wave12Wire {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "left_ordinal": int64(l), "right_ordinal": int64(rr), "left": a[l], "right": b[rr]})
	}
	return wave12Finish(ctx, out)
}
func factorRepresentativeRows(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave14Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	reps := make([]any, 0)
	mapping := make([]any, 0, len(rows))
	seen := map[string]int64{}
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		bs, e := json.Marshal(r)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		i, ok := seen[string(bs)]
		if !ok {
			i = int64(len(reps))
			reps = append(reps, r)
			seen[string(bs)] = i
		}
		mapping = append(mapping, i)
	}
	return wave12Finish(ctx, al.Inputs{"representatives": reps, "mapping": mapping})
}
func expandRepresentativeRows(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave14Start(ctx, in, 2); e != nil {
		return nil, e
	}
	reps, e := wave12Rows(in["representatives"])
	if e != nil {
		return nil, e
	}
	mapping, ok := in["mapping"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(mapping) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	// Canonical first-occurrence dictionary: no duplicate or unused representative.
	seen := map[string]bool{}
	sizes := make([]int, len(reps))
	for i, r := range reps {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		bs, e := json.Marshal(r)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if seen[string(bs)] {
			return nil, al.Reject(al.Conflict)
		}
		seen[string(bs)] = true
		sizes[i] = len(bs)
	}
	total, next := 0, 0
	out := make([]any, 0, len(mapping))
	for _, v := range mapping {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i, ok := wave14Ordinal(v, len(reps))
		if !ok || i > next {
			return nil, al.Reject(al.Invalid)
		}
		if i == next {
			next++
		}
		total += sizes[i]
		if total > wave12Wire {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, reps[i])
	}
	if next != len(reps) {
		return nil, al.Reject(al.Invalid)
	}
	return wave12Finish(ctx, out)
}
func groupRollingDistinctCount(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave14Start(ctx, in, 4); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	group, e := wave12Text(in["group_field"])
	if e != nil {
		return nil, e
	}
	field, e := wave12Text(in["value_field"])
	if e != nil {
		return nil, e
	}
	w, ok := in["width"].(int64)
	if !ok || w < 1 || w > 4096 {
		return nil, al.Reject(al.Invalid)
	}
	type window struct {
		values []string
		freq   map[string]int
	}
	groups := map[string]*window{}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r[group])
		if e != nil {
			return nil, e
		}
		v, ok := r[field]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch v.(type) {
		case nil, bool, int64, string:
		default:
			return nil, al.Reject(al.Invalid)
		}
		bs, e := json.Marshal(v)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		s := string(bs)
		g := groups[k]
		if g == nil {
			g = &window{freq: map[string]int{}}
			groups[k] = g
		}
		if int64(len(g.values)) == w {
			old := g.values[0]
			g.values = g.values[1:]
			g.freq[old]--
			if g.freq[old] == 0 {
				delete(g.freq, old)
			}
		}
		g.values = append(g.values, s)
		g.freq[s]++
		out = append(out, al.Inputs{"ordinal": int64(i), "count": int64(len(g.freq)), "window_count": int64(len(g.values))})
	}
	return wave12Finish(ctx, out)
}
