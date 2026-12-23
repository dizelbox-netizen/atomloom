package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

func registerDataTransformWave15(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.diff_membership_sets", Version: "1.0.0", Inputs: al.Ports{"before": al.Records, "after": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: diffMembershipSets},
		{Descriptor: al.Spec{Name: "records.apply_membership_deltas", Version: "1.0.0", Inputs: al.Ports{"base": al.Records, "deltas": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: applyMembershipDeltas},
		{Descriptor: al.Spec{Name: "records.cross_tabulate_scalars", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "row_field": al.String, "column_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: crossTabulateScalars},
		{Descriptor: al.Spec{Name: "records.group_rolling_extrema_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "value_field": al.String, "width": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: groupRollingExtrema},
		{Descriptor: al.Spec{Name: "records.group_rolling_change_count", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "value_field": al.String, "width": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: groupRollingChangeCount},
		{Descriptor: al.Spec{Name: "records.group_coalesce_intervals_int", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupCoalesceIntervals},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave15Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave15Set(raw any) (map[string]bool, error) {
	a, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 256 {
		return nil, al.Reject(al.Limit)
	}
	s := map[string]bool{}
	for _, v := range a {
		k, e := wave12Text(v)
		if e != nil {
			return nil, e
		}
		if s[k] {
			return nil, al.Reject(al.Conflict)
		}
		s[k] = true
	}
	return s, nil
}
func wave15Sorted(s map[string]bool) []any {
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]any, len(keys))
	for i, k := range keys {
		out[i] = k
	}
	return out
}
func wave15Members(ctx context.Context, raw any) (map[string]map[string]bool, []string, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, nil, e
	}
	m := map[string]map[string]bool{}
	order := make([]string, 0, len(rows))
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		if len(r) != 2 {
			return nil, nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, nil, e
		}
		if _, ok := m[k]; ok {
			return nil, nil, al.Reject(al.Conflict)
		}
		s, e := wave15Set(r["members"])
		if e != nil {
			return nil, nil, e
		}
		m[k] = s
		order = append(order, k)
	}
	return m, order, nil
}
func diffMembershipSets(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave15Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, order, e := wave15Members(ctx, in["before"])
	if e != nil {
		return nil, e
	}
	b, _, e := wave15Members(ctx, in["after"])
	if e != nil {
		return nil, e
	}
	if len(a) != len(b) {
		return nil, al.Reject(al.Conflict)
	}
	out := make([]any, 0)
	for _, k := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		y, ok := b[k]
		if !ok {
			return nil, al.Reject(al.Conflict)
		}
		add, remove := map[string]bool{}, map[string]bool{}
		for v := range a[k] {
			if !y[v] {
				remove[v] = true
			}
		}
		for v := range y {
			if !a[k][v] {
				add[v] = true
			}
		}
		if len(add)+len(remove) > 0 {
			out = append(out, al.Inputs{"key": k, "added": wave15Sorted(add), "removed": wave15Sorted(remove)})
		}
	}
	return wave12Finish(ctx, out)
}
func applyMembershipDeltas(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave15Start(ctx, in, 2); e != nil {
		return nil, e
	}
	m, order, e := wave15Members(ctx, in["base"])
	if e != nil {
		return nil, e
	}
	d, e := wave12Rows(in["deltas"])
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	for _, raw := range d {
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
		s, ok := m[k]
		if !ok || seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		add, e := wave15Set(r["added"])
		if e != nil {
			return nil, e
		}
		rm, e := wave15Set(r["removed"])
		if e != nil {
			return nil, e
		}
		for v := range rm {
			if !s[v] || add[v] {
				return nil, al.Reject(al.Conflict)
			}
		}
		for v := range add {
			if s[v] {
				return nil, al.Reject(al.Conflict)
			}
		}
		if len(s)-len(rm)+len(add) > 256 {
			return nil, al.Reject(al.Limit)
		}
		for v := range rm {
			delete(s, v)
		}
		for v := range add {
			s[v] = true
		}
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		out = append(out, al.Inputs{"key": k, "members": wave15Sorted(m[k])})
	}
	return wave12Finish(ctx, out)
}
func wave15Scalar(v any) (string, error) {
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
func crossTabulateScalars(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave15Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	rf, e := wave12Text(in["row_field"])
	if e != nil {
		return nil, e
	}
	cf, e := wave12Text(in["column_field"])
	if e != nil {
		return nil, e
	}
	type key struct{ r, c string }
	index := map[key]int{}
	out := make([]any, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		rv, p := r[rf]
		cv, q := r[cf]
		if !p || !q {
			return nil, al.Reject(al.Invalid)
		}
		a, e := wave15Scalar(rv)
		if e != nil {
			return nil, e
		}
		b, e := wave15Scalar(cv)
		if e != nil {
			return nil, e
		}
		k := key{a, b}
		i, ok := index[k]
		if !ok {
			index[k] = len(out)
			out = append(out, al.Inputs{"row": rv, "column": cv, "count": int64(1)})
		} else {
			m := out[i].(al.Inputs)
			m["count"] = m["count"].(int64) + 1
		}
	}
	return wave12Finish(ctx, out)
}
func wave15Rolling(ctx context.Context, in al.Inputs) ([]any, string, string, int, error) {
	if e := wave15Start(ctx, in, 4); e != nil {
		return nil, "", "", 0, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, "", "", 0, e
	}
	g, e := wave12Text(in["group_field"])
	if e != nil {
		return nil, "", "", 0, e
	}
	f, e := wave12Text(in["value_field"])
	if e != nil {
		return nil, "", "", 0, e
	}
	w, ok := in["width"].(int64)
	if !ok || w < 1 || w > 4096 {
		return nil, "", "", 0, al.Reject(al.Invalid)
	}
	return rows, g, f, int(w), nil
}
func groupRollingExtrema(ctx context.Context, in al.Inputs) (any, error) {
	rows, g, f, w, e := wave15Rolling(ctx, in)
	if e != nil {
		return nil, e
	}
	type item struct {
		v   int64
		i   int64
		seq int
	}
	type group struct {
		seq    int
		lo, hi []item
	}
	groups := map[string]*group{}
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
		s := groups[k]
		if s == nil {
			s = &group{}
			groups[k] = s
		}
		x := item{v, int64(i), s.seq}
		s.seq++
		first := s.seq - w
		for len(s.lo) > 0 && s.lo[0].seq < first {
			s.lo = s.lo[1:]
		}
		for len(s.hi) > 0 && s.hi[0].seq < first {
			s.hi = s.hi[1:]
		}
		for len(s.lo) > 0 && s.lo[len(s.lo)-1].v > v {
			s.lo = s.lo[:len(s.lo)-1]
		}
		for len(s.hi) > 0 && s.hi[len(s.hi)-1].v < v {
			s.hi = s.hi[:len(s.hi)-1]
		}
		s.lo = append(s.lo, x)
		s.hi = append(s.hi, x)
		out = append(out, al.Inputs{"ordinal": int64(i), "min": s.lo[0].v, "max": s.hi[0].v, "min_ordinal": s.lo[0].i, "max_ordinal": s.hi[0].i, "window_count": int64(min(s.seq, w))})
	}
	return wave12Finish(ctx, out)
}
func groupRollingChangeCount(ctx context.Context, in al.Inputs) (any, error) {
	rows, g, f, w, e := wave15Rolling(ctx, in)
	if e != nil {
		return nil, e
	}
	type group struct {
		q       []string
		changes int
	}
	groups := map[string]*group{}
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
		v, ok := r[f]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x, e := wave15Scalar(v)
		if e != nil {
			return nil, e
		}
		s := groups[k]
		if s == nil {
			s = &group{}
			groups[k] = s
		}
		if len(s.q) == w {
			if w > 1 && s.q[0] != s.q[1] {
				s.changes--
			}
			s.q = s.q[1:]
		}
		if len(s.q) > 0 && s.q[len(s.q)-1] != x {
			s.changes++
		}
		s.q = append(s.q, x)
		out = append(out, al.Inputs{"ordinal": int64(i), "change_count": int64(s.changes), "window_count": int64(len(s.q))})
	}
	return wave12Finish(ctx, out)
}
func groupCoalesceIntervals(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave15Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["intervals"])
	if e != nil {
		return nil, e
	}
	type item struct {
		k       string
		s, e, i int64
	}
	items := make([]item, 0, len(rows))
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
		s, p := r["start"].(int64)
		z, q := r["end"].(int64)
		if !p || !q || s >= z {
			return nil, al.Reject(al.Invalid)
		}
		items = append(items, item{k, s, z, int64(i)})
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.k != b.k {
			return a.k < b.k
		}
		if a.s != b.s {
			return a.s < b.s
		}
		return a.i < b.i
	})
	out := make([]any, 0)
	for i := 0; i < len(items); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := items[i]
		ids := []int64{x.i}
		j := i + 1
		for j < len(items) && items[j].k == x.k && items[j].s <= x.e {
			x.e = max(x.e, items[j].e)
			ids = append(ids, items[j].i)
			j++
		}
		sort.Slice(ids, func(a, b int) bool { return ids[a] < ids[b] })
		ord := make([]any, len(ids))
		for k, v := range ids {
			ord[k] = v
		}
		out = append(out, al.Inputs{"key": x.k, "start": x.s, "end": x.e, "ordinals": ord})
		i = j
	}
	return wave12Finish(ctx, out)
}
