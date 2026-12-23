package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

func registerDataTransformWave21(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.select_keyset_page", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "key_fields": al.Array, "key_kinds": al.Array, "cursor": al.Array, "limit": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: selectKeysetPage},
		{Descriptor: al.Spec{Name: "records.build_scalar_postings", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: buildScalarPostings},
		{Descriptor: al.Spec{Name: "records.query_posting_quorum", Version: "1.0.0", Inputs: al.Ports{"postings": al.Array, "universe_count": al.Int, "quorum": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: queryPostingQuorum},
		{Descriptor: al.Spec{Name: "records.match_grouped_scalar_patterns", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "value_field": al.String, "pattern": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: matchGroupedScalarPatterns},
		{Descriptor: al.Spec{Name: "records.enumerate_group_windows", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "width": al.Int, "stride": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: enumerateGroupWindows},
		{Descriptor: al.Spec{Name: "records.group_transition_matrix", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "value_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: groupTransitionMatrix},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave21Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave21Scalar(v any) (string, error) {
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
func selectKeysetPage(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave21Start(ctx, in, 5); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	rf, p := in["key_fields"].([]any)
	rk, q := in["key_kinds"].([]any)
	cursor, z := in["cursor"].([]any)
	limit, ok := in["limit"].(int64)
	if !p || !q || !z || !ok || limit < 1 || limit > 4096 || len(rf) == 0 || len(rf) != len(rk) || len(cursor) != 0 && len(cursor) != len(rf) {
		return nil, al.Reject(al.Invalid)
	}
	if len(rf) > 8 {
		return nil, al.Reject(al.Limit)
	}
	fields, kinds := make([]string, len(rf)), make([]string, len(rf))
	seen := map[string]bool{}
	for i, v := range rf {
		f, e := wave12Text(v)
		if e != nil {
			return nil, e
		}
		k, ok := rk[i].(string)
		if !ok || (k != "string" && k != "int64") || seen[f] {
			return nil, al.Reject(al.Invalid)
		}
		seen[f] = true
		fields[i] = f
		kinds[i] = k
	}
	valid := func(v any, i int) bool {
		if kinds[i] == "int64" {
			_, ok := v.(int64)
			return ok
		}
		_, e := wave12Text(v)
		return e == nil
	}
	compare := func(a, b []any) int {
		for i, v := range a {
			if kinds[i] == "int64" {
				x, y := v.(int64), b[i].(int64)
				if x < y {
					return -1
				}
				if x > y {
					return 1
				}
			} else {
				x, y := v.(string), b[i].(string)
				if x < y {
					return -1
				}
				if x > y {
					return 1
				}
			}
		}
		return 0
	}
	for i, v := range cursor {
		if !valid(v, i) {
			return nil, al.Reject(al.Invalid)
		}
	}
	out := make([]any, 0)
	var prev, last []any
	more := false
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		tuple := make([]any, len(fields))
		for i, f := range fields {
			v, p := r[f]
			if !p || !valid(v, i) {
				return nil, al.Reject(al.Invalid)
			}
			tuple[i] = v
		}
		if prev != nil && compare(prev, tuple) >= 0 {
			return nil, al.Reject(al.Conflict)
		}
		prev = tuple
		if len(cursor) > 0 && compare(tuple, cursor) <= 0 {
			continue
		}
		if int64(len(out)) == limit {
			more = true
			continue
		}
		out = append(out, r)
		last = tuple
	}
	var next any
	if more {
		next = last
	}
	return wave12Finish(ctx, al.Inputs{"rows": out, "has_more": more, "next_cursor": next})
}
func buildScalarPostings(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave21Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	f, e := wave12Text(in["field"])
	if e != nil {
		return nil, e
	}
	idx := map[string]int{}
	out := make([]any, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		v, p := r[f]
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		wire, e := wave21Scalar(v)
		if e != nil {
			return nil, e
		}
		j, p := idx[wire]
		if !p {
			idx[wire] = len(out)
			out = append(out, al.Inputs{"value": v, "ordinals": []any{int64(i)}})
		} else {
			g := out[j].(al.Inputs)
			g["ordinals"] = append(g["ordinals"].([]any), int64(i))
		}
	}
	return wave12Finish(ctx, out)
}
func queryPostingQuorum(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave21Start(ctx, in, 3); e != nil {
		return nil, e
	}
	lists, ok := in["postings"].([]any)
	n, p := in["universe_count"].(int64)
	q, z := in["quorum"].(int64)
	if !ok || !p || !z || n < 0 || n > 4096 || len(lists) == 0 || q < 1 || q > int64(len(lists)) {
		return nil, al.Reject(al.Invalid)
	}
	if len(lists) > 32 {
		return nil, al.Reject(al.Limit)
	}
	support := make([][]any, int(n))
	refs := 0
	for i, raw := range lists {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, ok := raw.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(a) > 4096 {
			return nil, al.Reject(al.Limit)
		}
		refs += len(a)
		if refs > 32768 {
			return nil, al.Reject(al.Limit)
		}
		prev := int64(-1)
		for _, v := range a {
			x, ok := v.(int64)
			if !ok || x < 0 || x >= n || x <= prev {
				return nil, al.Reject(al.Invalid)
			}
			prev = x
			support[x] = append(support[x], int64(i))
		}
	}
	out := make([]any, 0)
	for i, s := range support {
		if int64(len(s)) >= q {
			out = append(out, al.Inputs{"ordinal": int64(i), "support_count": int64(len(s)), "posting_ordinals": s})
		}
	}
	return wave12Finish(ctx, out)
}

type wave21Item struct {
	i    int64
	v    any
	wire string
}

func wave21Groups(ctx context.Context, in al.Inputs, n int, values bool) (map[string][]wave21Item, []string, error) {
	if e := wave21Start(ctx, in, n); e != nil {
		return nil, nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, nil, e
	}
	g, e := wave12Text(in["group_field"])
	if e != nil {
		return nil, nil, e
	}
	f := ""
	if values {
		f, e = wave12Text(in["value_field"])
		if e != nil {
			return nil, nil, e
		}
	}
	groups := map[string][]wave21Item{}
	order := make([]string, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r[g])
		if e != nil {
			return nil, nil, e
		}
		var v any
		wire := ""
		if values {
			var p bool
			v, p = r[f]
			if !p {
				return nil, nil, al.Reject(al.Invalid)
			}
			wire, e = wave21Scalar(v)
			if e != nil {
				return nil, nil, e
			}
		}
		if _, p := groups[k]; !p {
			order = append(order, k)
		}
		groups[k] = append(groups[k], wave21Item{int64(i), v, wire})
	}
	return groups, order, nil
}
func wave21Ordinals(items []wave21Item) []any {
	out := make([]any, len(items))
	for i, x := range items {
		out[i] = x.i
	}
	return out
}
func wave21WindowSort(out []any) {
	sort.Slice(out, func(i, j int) bool {
		return out[i].(al.Inputs)["ordinals"].([]any)[0].(int64) < out[j].(al.Inputs)["ordinals"].([]any)[0].(int64)
	})
}
func matchGroupedScalarPatterns(ctx context.Context, in al.Inputs) (any, error) {
	groups, order, e := wave21Groups(ctx, in, 4, true)
	if e != nil {
		return nil, e
	}
	raw, ok := in["pattern"].([]any)
	if !ok || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 16 {
		return nil, al.Reject(al.Limit)
	}
	pattern := make([]string, len(raw))
	for i, v := range raw {
		s, e := wave21Scalar(v)
		if e != nil {
			return nil, e
		}
		pattern[i] = s
	}
	out := make([]any, 0)
	refs := 0
	for _, k := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[k]
		for i := 0; i+len(pattern) <= len(g); i++ {
			matched := true
			for j, w := range pattern {
				if g[i+j].wire != w {
					matched = false
					break
				}
			}
			if matched {
				refs += len(pattern)
				if refs > 32768 {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"key": k, "ordinals": wave21Ordinals(g[i : i+len(pattern)])})
			}
		}
	}
	wave21WindowSort(out)
	return wave12Finish(ctx, out)
}
func enumerateGroupWindows(ctx context.Context, in al.Inputs) (any, error) {
	groups, order, e := wave21Groups(ctx, in, 4, false)
	if e != nil {
		return nil, e
	}
	width, p := in["width"].(int64)
	stride, q := in["stride"].(int64)
	if !p || !q || width < 1 || width > 4096 || stride < 1 || stride > 4096 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	refs := 0
	for _, k := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[k]
		for i := 0; i+int(width) <= len(g); i += int(stride) {
			refs += int(width)
			if refs > 32768 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"key": k, "ordinals": wave21Ordinals(g[i : i+int(width)])})
		}
	}
	wave21WindowSort(out)
	return wave12Finish(ctx, out)
}
func groupTransitionMatrix(ctx context.Context, in al.Inputs) (any, error) {
	groups, order, e := wave21Groups(ctx, in, 3, true)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	type key struct{ a, b string }
	for _, k := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[k]
		counts := map[key]int64{}
		den := map[string]int64{}
		values := map[string]any{}
		pairs := make([]key, 0)
		for i := 1; i < len(g); i++ {
			a, b := g[i-1], g[i]
			p := key{a.wire, b.wire}
			if _, ok := counts[p]; !ok {
				pairs = append(pairs, p)
			}
			counts[p]++
			den[a.wire]++
			values[a.wire] = a.v
			values[b.wire] = b.v
		}
		for _, p := range pairs {
			out = append(out, al.Inputs{"key": k, "from": values[p.a], "to": values[p.b], "count": counts[p], "outgoing_count": den[p.a]})
		}
	}
	return wave12Finish(ctx, out)
}
