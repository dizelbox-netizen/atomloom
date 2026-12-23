package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"slices"
	"sort"
)

func registerDataTransformWave32(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.rollup_grouping_sets_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "groupings": al.Array, "value_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: rollupGroupingSets},
		{Descriptor: al.Spec{Name: "records.group_ratio_of_sums_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupRatioOfSums},
		{Descriptor: al.Spec{Name: "records.merge_group_distinct_states", Version: "1.0.0", Inputs: al.Ports{"states": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: mergeGroupDistinctStates},
		{Descriptor: al.Spec{Name: "records.build_group_histogram_states_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "edges": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: buildGroupHistogramStates},
		{Descriptor: al.Spec{Name: "records.merge_group_histogram_states_int", Version: "1.0.0", Inputs: al.Ports{"tables": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: mergeGroupHistogramStates},
		{Descriptor: al.Spec{Name: "records.coarsen_group_histogram_states_int", Version: "1.0.0", Inputs: al.Ports{"table": al.Object, "edges": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: coarsenGroupHistogramStates},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave32Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave32Scalar(v any) (string, error) {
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
func rollupGroupingSets(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave32Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	field, e := wave12Text(in["value_field"])
	if e != nil {
		return nil, e
	}
	raw, ok := in["groupings"].([]any)
	if !ok || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 16 {
		return nil, al.Reject(al.Limit)
	}
	type grouping struct {
		fields []string
		wire   []any
	}
	groupings := make([]grouping, 0, len(raw))
	seen := map[string]bool{}
	work := 0
	for _, v := range raw {
		a, ok := v.([]any)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(a) > 8 {
			return nil, al.Reject(al.Limit)
		}
		fs := make([]string, 0, len(a))
		names := map[string]bool{}
		for _, x := range a {
			f, e := wave12Text(x)
			if e != nil {
				return nil, e
			}
			if names[f] {
				return nil, al.Reject(al.Conflict)
			}
			names[f] = true
			fs = append(fs, f)
		}
		b, _ := json.Marshal(fs)
		if seen[string(b)] {
			return nil, al.Reject(al.Conflict)
		}
		seen[string(b)] = true
		groupings = append(groupings, grouping{fs, a})
		work += len(rows) * (len(fs) + 1)
	}
	if work > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0)
	for _, gs := range groupings {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		type group struct {
			key []any
			n   int64
			sum *big.Int
		}
		m := map[string]*group{}
		order := make([]string, 0)
		if len(gs.fields) == 0 && len(rows) == 0 {
			m["[]"] = &group{[]any{}, 0, new(big.Int)}
			order = append(order, "[]")
		}
		for _, raw := range rows {
			r := raw.(al.Inputs)
			v, p := r[field].(int64)
			if !p {
				return nil, al.Reject(al.Invalid)
			}
			key := make([]any, 0, len(gs.fields))
			for _, f := range gs.fields {
				x, p := r[f]
				if !p {
					return nil, al.Reject(al.Invalid)
				}
				if _, e := wave32Scalar(x); e != nil {
					return nil, e
				}
				key = append(key, x)
			}
			b, e := json.Marshal(key)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			k := string(b)
			g := m[k]
			if g == nil {
				g = &group{key, 0, new(big.Int)}
				m[k] = g
				order = append(order, k)
			}
			g.n++
			g.sum.Add(g.sum, big.NewInt(v))
		}
		for _, k := range order {
			if len(out) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			g := m[k]
			out = append(out, al.Inputs{"fields": gs.wire, "key": g.key, "count": g.n, "sum": g.sum.String()})
		}
	}
	return wave12Finish(ctx, out)
}
func groupRatioOfSums(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave32Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	type group struct {
		n, d  *big.Int
		count int64
	}
	m := map[string]*group{}
	order := make([]string, 0)
	for _, raw := range rows {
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
		n, p := r["numerator"].(int64)
		d, q := r["denominator"].(int64)
		if !p || !q || d < 0 {
			return nil, al.Reject(al.Invalid)
		}
		g := m[k]
		if g == nil {
			g = &group{new(big.Int), new(big.Int), 0}
			m[k] = g
			order = append(order, k)
		}
		g.n.Add(g.n, big.NewInt(n))
		g.d.Add(g.d, big.NewInt(d))
		g.count++
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		g := m[k]
		var ratio any
		if g.d.Sign() != 0 {
			r := new(big.Rat).SetFrac(g.n, g.d)
			ratio = al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
		}
		out = append(out, al.Inputs{"key": k, "count": g.count, "numerator_sum": g.n.String(), "denominator_sum": g.d.String(), "ratio": ratio})
	}
	return wave12Finish(ctx, out)
}
func mergeGroupDistinctStates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave32Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["states"])
	if e != nil {
		return nil, e
	}
	type group struct {
		values []any
		seen   map[string]bool
	}
	m := map[string]*group{}
	order := make([]string, 0)
	refs := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		a, ok := r["values"].([]any)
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
		g := m[k]
		if g == nil {
			g = &group{[]any{}, map[string]bool{}}
			m[k] = g
			order = append(order, k)
		}
		seen := map[string]bool{}
		for _, v := range a {
			w, e := wave32Scalar(v)
			if e != nil {
				return nil, e
			}
			if seen[w] {
				return nil, al.Reject(al.Conflict)
			}
			seen[w] = true
			if !g.seen[w] {
				if len(g.values) == 4096 {
					return nil, al.Reject(al.Limit)
				}
				g.seen[w] = true
				g.values = append(g.values, v)
			}
		}
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		out = append(out, al.Inputs{"key": k, "values": m[k].values})
	}
	return wave12Finish(ctx, out)
}

type wave32Hist struct {
	key    string
	counts []int64
	total  int64
}
type wave32Table struct {
	edges  []int64
	states []*wave32Hist
}

func wave32Edges(raw any) ([]int64, error) {
	a, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 64 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, 0, len(a))
	for _, raw := range a {
		x, ok := raw.(int64)
		if !ok || len(out) > 0 && x <= out[len(out)-1] {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, x)
	}
	return out, nil
}
func wave32Ints(a []int64) []any {
	out := make([]any, len(a))
	for i, x := range a {
		out[i] = x
	}
	return out
}
func wave32TableFinish(ctx context.Context, t wave32Table) (any, error) {
	if len(t.states) > 4096 || len(t.states)*(len(t.edges)+1) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(t.states))
	for _, s := range t.states {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		out = append(out, al.Inputs{"key": s.key, "counts": wave32Ints(s.counts), "total": s.total})
	}
	return wave12Finish(ctx, al.Inputs{"edges": wave32Ints(t.edges), "states": out})
}
func wave32ReadTable(ctx context.Context, raw any) (wave32Table, error) {
	r, ok := raw.(al.Inputs)
	if !ok || len(r) != 2 {
		return wave32Table{}, al.Reject(al.Invalid)
	}
	edges, e := wave32Edges(r["edges"])
	if e != nil {
		return wave32Table{}, e
	}
	rows, e := wave12Rows(r["states"])
	if e != nil {
		return wave32Table{}, e
	}
	if len(rows)*(len(edges)+1) > 32768 {
		return wave32Table{}, al.Reject(al.Limit)
	}
	t := wave32Table{edges: edges}
	seen := map[string]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return wave32Table{}, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return wave32Table{}, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return wave32Table{}, e
		}
		a, p := r["counts"].([]any)
		n, q := r["total"].(int64)
		if !p || !q || n < 0 || len(a) != len(edges)+1 || seen[k] {
			return wave32Table{}, al.Reject(al.Invalid)
		}
		seen[k] = true
		counts := make([]int64, len(a))
		sum := int64(0)
		for i, v := range a {
			x, ok := v.(int64)
			if !ok || x < 0 || x > n-sum {
				return wave32Table{}, al.Reject(al.Invalid)
			}
			counts[i] = x
			sum += x
		}
		if sum != n {
			return wave32Table{}, al.Reject(al.Invalid)
		}
		t.states = append(t.states, &wave32Hist{k, counts, n})
	}
	return t, nil
}
func buildGroupHistogramStates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave32Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	edges, e := wave32Edges(in["edges"])
	if e != nil {
		return nil, e
	}
	out := wave32Table{edges: edges}
	m := map[string]*wave32Hist{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		v, p := r["value"].(int64)
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		g := m[k]
		if g == nil {
			if (len(out.states)+1)*(len(edges)+1) > 32768 {
				return nil, al.Reject(al.Limit)
			}
			g = &wave32Hist{k, make([]int64, len(edges)+1), 0}
			m[k] = g
			out.states = append(out.states, g)
		}
		i := sort.Search(len(edges), func(i int) bool { return edges[i] > v })
		g.counts[i]++
		g.total++
	}
	return wave32TableFinish(ctx, out)
}
func mergeGroupHistogramStates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave32Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, p := in["tables"].([]any)
	if !p || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 32 {
		return nil, al.Reject(al.Limit)
	}
	out := wave32Table{}
	m := map[string]*wave32Hist{}
	for i, raw := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t, e := wave32ReadTable(ctx, raw)
		if e != nil {
			return nil, e
		}
		if i == 0 {
			out.edges = t.edges
		} else if !slices.Equal(out.edges, t.edges) {
			return nil, al.Reject(al.Conflict)
		}
		for _, s := range t.states {
			g := m[s.key]
			if g == nil {
				if len(out.states) == 4096 || (len(out.states)+1)*(len(t.edges)+1) > 32768 {
					return nil, al.Reject(al.Limit)
				}
				m[s.key] = s
				out.states = append(out.states, s)
				continue
			}
			if s.total > math.MaxInt64-g.total {
				return nil, al.Reject(al.Limit)
			}
			g.total += s.total
			for j, n := range s.counts {
				g.counts[j] += n
			}
		}
	}
	return wave32TableFinish(ctx, out)
}
func coarsenGroupHistogramStates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave32Start(ctx, in, 2); e != nil {
		return nil, e
	}
	t, e := wave32ReadTable(ctx, in["table"])
	if e != nil {
		return nil, e
	}
	edges, e := wave32Edges(in["edges"])
	if e != nil {
		return nil, e
	}
	old := map[int64]bool{}
	for _, x := range t.edges {
		old[x] = true
	}
	for _, x := range edges {
		if !old[x] {
			return nil, al.Reject(al.Invalid)
		}
	}
	mapping := make([]int, len(t.edges)+1)
	for i, x := range t.edges {
		mapping[i+1] = sort.Search(len(edges), func(j int) bool { return edges[j] > x })
	}
	out := wave32Table{edges: edges}
	for _, s := range t.states {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		counts := make([]int64, len(edges)+1)
		for i, n := range s.counts {
			counts[mapping[i]] += n
		}
		out.states = append(out.states, &wave32Hist{s.key, counts, s.total})
	}
	return wave32TableFinish(ctx, out)
}
