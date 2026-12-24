package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerIdentityWave125(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"records.optimal_weighted_bipartite_link_support_int", al.Ports{"left_count": al.Int, "right_count": al.Int, "edges": al.Records}, i125Matching},
		{"records.maximum_weight_multisource_identity_partition_int", al.Ports{"sources": al.Array, "pairs": al.Records, "cannot_link": al.Records}, i125Partition},
		{"records.minimum_weight_identity_constraint_deletion_int", al.Ports{"node_count": al.Int, "evidence": al.Records}, i125Repair},
		{"records.minimum_cost_temporal_track_cover_int", al.Ports{"nodes": al.Records, "links": al.Records}, i125Track},
		{"records.audit_labeled_blocking_pass_coverage", al.Ports{"truth": al.Records, "passes": al.Array, "left_count": al.Int, "right_count": al.Int}, i125Blocking},
		{"metrics.discrete_unknown_state_transition_bounds_int", al.Ports{"states": al.Array}, i125Transitions},
		{"metrics.transition_budget_held_presence_duration_bounds_int", al.Ports{"ticks": al.Array, "states": al.Array, "end": al.Int, "budget": al.Int}, i125Duration},
		{"metrics.matched_comparable_bilateral_price_indices_int", al.Ports{"before": al.Records, "after": al.Records, "before_tick": al.Int, "after_tick": al.Int}, i125Price},
		{"metrics.partial_label_rand_agreement_bounds_int", al.Ports{"predicted": al.Array, "known": al.Array}, i125Rand},
		{"records.maximum_budgeted_source_family_evidence_coverage_int", al.Ports{"candidates": al.Records, "requirements": al.Records, "budget": al.Int}, i125Coverage},
		{"metrics.finite_capture_overlap_population_compatibility_int", al.Ports{"first": al.Int, "second": al.Int, "overlap": al.Int, "maximum_population": al.Int, "alpha_numerator": al.Int, "alpha_denominator": al.Int}, i125Capture},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func i125Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func i125Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func i125N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func i125Array(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func i125Ints(v any, min, max int, lo, hi int64) ([]int64, error) {
	a, e := i125Array(v, min, max)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		o[i], e = i125N(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func i125Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func i125ID(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 64 {
		return "", al.Reject(al.Limit)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == ':' || c == '-') {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func i125Wire(a []int64) []any {
	o := []any{}
	for _, v := range a {
		o = append(o, v)
	}
	return o
}
func i125Ratio(a, b int64) any {
	if b == 0 {
		return nil
	}
	return new(big.Rat).SetFrac64(a, b).RatString()
}

type i125Edge struct {
	a, b int
	w    int64
}

func i125Edges(v any, na, nb, max int, weighted bool, undirected bool) ([]i125Edge, error) {
	raw, e := i125Array(v, 0, max)
	if e != nil {
		return nil, e
	}
	seen := map[[2]int]bool{}
	out := []i125Edge{}
	for _, x := range raw {
		keys := []string{"left", "right"}
		if weighted {
			keys = append(keys, "weight")
		}
		m, e := i125Row(x, keys...)
		if e != nil {
			return nil, e
		}
		a, e := i125N(m["left"], 0, int64(na-1))
		if e != nil {
			return nil, e
		}
		b, e := i125N(m["right"], 0, int64(nb-1))
		if e != nil {
			return nil, e
		}
		if undirected && a >= b {
			return nil, al.Reject(al.Invalid)
		}
		k := [2]int{int(a), int(b)}
		if seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		w := int64(0)
		if weighted {
			w, e = i125N(m["weight"], -1000000000, 1000000000)
			if e != nil {
				return nil, e
			}
		}
		out = append(out, i125Edge{int(a), int(b), w})
	}
	return out, nil
}
func i125Matching(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 3); e != nil {
		return nil, e
	}
	l, e := i125N(in["left_count"], 1, 8)
	if e != nil {
		return nil, e
	}
	r, e := i125N(in["right_count"], 1, 8)
	if e != nil {
		return nil, e
	}
	es, e := i125Edges(in["edges"], int(l), int(r), 64, true, false)
	if e != nil {
		return nil, e
	}
	by := make([][]int, l)
	for i, x := range es {
		by[x.a] = append(by[x.a], i)
	}
	type cell struct{ value, count int64 }
	dp := make([][]cell, l+1)
	for i := range dp {
		dp[i] = make([]cell, 1<<r)
	}
	for m := range dp[l] {
		dp[l][m] = cell{0, 1}
	}
	for i := int(l) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return i125Err(al.Canceled)
		}
		for mask := range dp[i] {
			best := dp[i+1][mask]
			for _, j := range by[i] {
				x := es[j]
				if mask&(1<<x.b) != 0 {
					continue
				}
				q := dp[i+1][mask|1<<x.b]
				q.value += x.w
				if q.value > best.value {
					best = q
				} else if q.value == best.value {
					best.count += q.count
				}
			}
			dp[i][mask] = best
		}
	}
	ways := make([]int64, 1<<r)
	ways[0] = 1
	support := make([]int64, len(es))
	unmatched := make([]int64, l)
	for i := 0; i < int(l); i++ {
		if ctx.Err() != nil {
			return i125Err(al.Canceled)
		}
		next := make([]int64, len(ways))
		for mask, w := range ways {
			if w == 0 {
				continue
			}
			best := dp[i][mask].value
			if dp[i+1][mask].value == best {
				next[mask] += w
				unmatched[i] += w * dp[i+1][mask].count
			}
			for _, j := range by[i] {
				x := es[j]
				newMask := mask | 1<<x.b
				if newMask == mask {
					continue
				}
				q := dp[i+1][newMask]
				if q.value+x.w == best {
					next[newMask] += w
					support[j] += w * q.count
				}
			}
		}
		ways = next
	}
	total := dp[0][0].count
	rows, u := []any{}, []any{}
	for i, x := range es {
		rows = append(rows, al.Inputs{"left": int64(x.a), "right": int64(x.b), "possible": support[i] > 0, "necessary": support[i] == total, "optimal_count": support[i]})
	}
	for _, n := range unmatched {
		u = append(u, n)
	}
	return al.Inputs{"score": dp[0][0].value, "optimal_count": total, "edges": rows, "left_unmatched_counts": u}, nil
}
func i125Enumerate(ctx context.Context, n int, visit func([]int64)) error {
	a := make([]int64, n)
	var walk func(int, int64) error
	walk = func(i int, m int64) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			visit(a)
			return nil
		}
		for j := int64(0); j <= m+1; j++ {
			a[i] = j
			if e := walk(i+1, max(m, j)); e != nil {
				return e
			}
		}
		return nil
	}
	return walk(1, 0)
}
func i125Partition(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 3); e != nil {
		return nil, e
	}
	raw, e := i125Array(in["sources"], 1, 9)
	if e != nil {
		return nil, e
	}
	src := []string{}
	for _, x := range raw {
		s, e := i125ID(x)
		if e != nil {
			return nil, e
		}
		src = append(src, s)
	}
	n := len(src)
	pairs, e := i125Edges(in["pairs"], n, n, 36, true, true)
	if e != nil {
		return nil, e
	}
	cannot, e := i125Edges(in["cannot_link"], n, n, 36, false, true)
	if e != nil {
		return nil, e
	}
	best := int64(-1 << 62)
	count := int64(0)
	var chosen []int64
	support := make([][]int64, n)
	for i := range support {
		support[i] = make([]int64, n)
	}
	e = i125Enumerate(ctx, n, func(a []int64) {
		for i := range a {
			for j := 0; j < i; j++ {
				if a[i] == a[j] && src[i] == src[j] {
					return
				}
			}
		}
		for _, x := range cannot {
			if a[x.a] == a[x.b] {
				return
			}
		}
		var score int64
		for _, x := range pairs {
			if a[x.a] == a[x.b] {
				score += x.w
			}
		}
		if score < best {
			return
		}
		if score > best {
			best = score
			count = 0
			chosen = append([]int64{}, a...)
			for i := range support {
				clear(support[i])
			}
		}
		count++
		for i := range a {
			for j := 0; j < i; j++ {
				if a[i] == a[j] {
					support[j][i]++
				}
			}
		}
	})
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			rows = append(rows, al.Inputs{"left": int64(i), "right": int64(j), "possible": support[i][j] > 0, "necessary": support[i][j] == count})
		}
	}
	return al.Inputs{"score": best, "optimal_count": count, "partition": i125Wire(chosen), "pairs": rows}, nil
}
func i125Repair(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 2); e != nil {
		return nil, e
	}
	n, e := i125N(in["node_count"], 1, 8)
	if e != nil {
		return nil, e
	}
	raw, e := i125Array(in["evidence"], 0, 64)
	if e != nil {
		return nil, e
	}
	type ev struct {
		a, b, w int64
		same    bool
	}
	data := []ev{}
	for _, x := range raw {
		m, e := i125Row(x, "left", "right", "same", "cost")
		if e != nil {
			return nil, e
		}
		a, e := i125N(m["left"], 0, n-1)
		if e != nil {
			return nil, e
		}
		b, e := i125N(m["right"], 0, n-1)
		if e != nil {
			return nil, e
		}
		w, e := i125N(m["cost"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		s, ok := m["same"].(bool)
		if !ok || a >= b {
			return i125Err(al.Invalid)
		}
		data = append(data, ev{a, b, w, s})
	}
	best := int64(-1)
	count := int64(0)
	var chosen []int64
	var deleted []any
	e = i125Enumerate(ctx, int(n), func(a []int64) {
		var cost int64
		ids := []any{}
		for i, x := range data {
			if (a[x.a] == a[x.b]) != x.same {
				cost += x.w
				ids = append(ids, int64(i))
			}
		}
		if best < 0 || cost < best {
			best = cost
			count = 0
			chosen = append([]int64{}, a...)
			deleted = ids
		}
		if cost == best {
			count++
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"minimum_deleted_cost": best, "optimal_count": count, "partition": i125Wire(chosen), "deleted_ordinals": deleted}, nil
}
func i125Track(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := i125Array(in["nodes"], 1, 10)
	if e != nil {
		return nil, e
	}
	n := len(raw)
	ticks, start, end := []int64{}, []int64{}, []int64{}
	var base int64
	for _, x := range raw {
		m, e := i125Row(x, "tick", "start_cost", "end_cost")
		if e != nil {
			return nil, e
		}
		t, e := i125N(m["tick"], -1000000000000000, 1000000000000000)
		if e != nil {
			return nil, e
		}
		s, e := i125N(m["start_cost"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		z, e := i125N(m["end_cost"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		ticks = append(ticks, t)
		start = append(start, s)
		end = append(end, z)
		base += s + z
	}
	links, e := i125Edges(in["links"], n, n, 90, true, false)
	if e != nil {
		return nil, e
	}
	by := make([][]i125Edge, n)
	for _, x := range links {
		if ticks[x.a] >= ticks[x.b] || x.w < 0 {
			return i125Err(al.Invalid)
		}
		by[x.a] = append(by[x.a], x)
	}
	for i := range by {
		sort.Slice(by[i], func(a, b int) bool { return by[i][a].b < by[i][b].b })
	}
	dp := make([][]int64, n+1)
	for i := range dp {
		dp[i] = make([]int64, 1<<n)
	}
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return i125Err(al.Canceled)
		}
		for mask := range dp[i] {
			best := dp[i+1][mask]
			for _, x := range by[i] {
				if mask&(1<<x.b) == 0 {
					best = min(best, x.w-end[i]-start[x.b]+dp[i+1][mask|1<<x.b])
				}
			}
			dp[i][mask] = best
		}
	}
	next, prev := make([]int, n), make([]int, n)
	for i := range next {
		next[i] = -1
		prev[i] = -1
	}
	mask := 0
	for i := 0; i < n; i++ {
		if dp[i][mask] == dp[i+1][mask] {
			continue
		}
		for _, x := range by[i] {
			if mask&(1<<x.b) == 0 && dp[i][mask] == x.w-end[i]-start[x.b]+dp[i+1][mask|1<<x.b] {
				next[i] = x.b
				prev[x.b] = i
				mask |= 1 << x.b
				break
			}
		}
	}
	tracks := []any{}
	for i := range prev {
		if prev[i] != -1 {
			continue
		}
		a := []any{}
		for j := i; j != -1; j = next[j] {
			a = append(a, int64(j))
		}
		tracks = append(tracks, a)
	}
	return al.Inputs{"cost": base + dp[0][0], "tracks": tracks}, nil
}
func i125Blocking(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 4); e != nil {
		return nil, e
	}
	l, e := i125N(in["left_count"], 1, 128)
	if e != nil {
		return nil, e
	}
	r, e := i125N(in["right_count"], 1, 128)
	if e != nil {
		return nil, e
	}
	truth, e := i125Edges(in["truth"], int(l), int(r), 512, false, false)
	if e != nil {
		return nil, e
	}
	raw, e := i125Array(in["passes"], 1, 16)
	if e != nil {
		return nil, e
	}
	T, U := map[[2]int]bool{}, map[[2]int]bool{}
	for _, x := range truth {
		T[[2]int{x.a, x.b}] = true
	}
	rows := []any{}
	covered := int64(0)
	for i, x := range raw {
		if ctx.Err() != nil {
			return i125Err(al.Canceled)
		}
		a, e := i125Edges(x, int(l), int(r), 512, false, false)
		if e != nil {
			return nil, e
		}
		var tp, fresh, newtp int64
		for _, v := range a {
			k := [2]int{v.a, v.b}
			if T[k] {
				tp++
			}
			if !U[k] {
				U[k] = true
				fresh++
				if T[k] {
					newtp++
					covered++
				}
			}
		}
		rows = append(rows, al.Inputs{"pass": int64(i), "candidates": int64(len(a)), "truth_hits": tp, "new_candidates": fresh, "new_truth_hits": newtp, "cumulative_truth_recall": i125Ratio(covered, int64(len(T)))})
	}
	return al.Inputs{"passes": rows, "union_candidates": int64(len(U)), "truth_hits": covered, "declared_truth_recall": i125Ratio(covered, int64(len(T))), "declared_truth_fraction": i125Ratio(covered, int64(len(U)))}, nil
}
func i125States(v any, min, max int) ([]int64, error) {
	a, e := i125Array(v, min, max)
	if e != nil {
		return nil, e
	}
	out := []int64{}
	for _, x := range a {
		if x == nil {
			out = append(out, -1)
		} else {
			n, e := i125N(x, 0, 1)
			if e != nil {
				return nil, e
			}
			out = append(out, n)
		}
	}
	return out, nil
}
func i125Transitions(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := i125States(in["states"], 1, 128)
	if e != nil {
		return nil, e
	}
	type cell struct {
		ok   bool
		cost int64
		path []int64
	}
	run := func(maximize bool) (cell, error) {
		dp := [2]cell{}
		for j := int64(0); j < 2; j++ {
			if a[0] < 0 || a[0] == j {
				dp[j] = cell{true, 0, []int64{j}}
			}
		}
		for _, x := range a[1:] {
			if ctx.Err() != nil {
				return cell{}, al.Reject(al.Canceled)
			}
			next := [2]cell{}
			for j := int64(0); j < 2; j++ {
				if x >= 0 && x != j {
					continue
				}
				for k, q := range dp {
					if !q.ok {
						continue
					}
					v := q.cost
					if int64(k) != j {
						v++
					}
					if !next[j].ok || maximize && v > next[j].cost || !maximize && v < next[j].cost {
						next[j] = cell{true, v, append(append([]int64{}, q.path...), j)}
					}
				}
			}
			dp = next
		}
		if !dp[0].ok || dp[1].ok && (maximize && dp[1].cost > dp[0].cost || !maximize && dp[1].cost < dp[0].cost) {
			return dp[1], nil
		}
		return dp[0], nil
	}
	lo, e := run(false)
	if e != nil {
		return nil, e
	}
	hi, e := run(true)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"minimum": lo.cost, "maximum": hi.cost, "minimum_completion": i125Wire(lo.path), "maximum_completion": i125Wire(hi.path)}, nil
}
func i125Duration(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := i125States(in["states"], 1, 128)
	if e != nil {
		return nil, e
	}
	t, e := i125Ints(in["ticks"], len(a), len(a), -1000000000000000, 1000000000000000)
	if e != nil {
		return nil, e
	}
	end, e := i125N(in["end"], -1000000000000000, 1000000000000000)
	if e != nil {
		return nil, e
	}
	budget, e := i125N(in["budget"], 0, 127)
	if e != nil {
		return nil, e
	}
	if end <= t[len(t)-1] {
		return i125Err(al.Invalid)
	}
	dur := []int64{}
	for i, x := range t {
		z := end
		if i+1 < len(t) {
			z = t[i+1]
		}
		if z <= x {
			return i125Err(al.Invalid)
		}
		dur = append(dur, z-x)
	}
	type span struct {
		ok     bool
		lo, hi int64
	}
	dp := make([][2]span, budget+1)
	for j := int64(0); j < 2; j++ {
		if a[0] < 0 || a[0] == j {
			dp[0][j] = span{true, j * dur[0], j * dur[0]}
		}
	}
	for i, x := range a[1:] {
		if ctx.Err() != nil {
			return i125Err(al.Canceled)
		}
		next := make([][2]span, budget+1)
		for k, row := range dp {
			for prior, q := range row {
				if !q.ok {
					continue
				}
				for j := int64(0); j < 2; j++ {
					if x >= 0 && x != j {
						continue
					}
					z := k
					if int64(prior) != j {
						z++
					}
					if z > int(budget) {
						continue
					}
					v := next[z][j]
					l, h := q.lo+j*dur[i+1], q.hi+j*dur[i+1]
					if !v.ok {
						v = span{true, l, h}
					} else {
						v.lo = min(v.lo, l)
						v.hi = max(v.hi, h)
					}
					next[z][j] = v
				}
			}
		}
		dp = next
	}
	lo, hi := int64(0), int64(0)
	ok := false
	for _, row := range dp {
		for _, q := range row {
			if q.ok {
				if !ok {
					lo, hi = q.lo, q.hi
					ok = true
				} else {
					lo = min(lo, q.lo)
					hi = max(hi, q.hi)
				}
			}
		}
	}
	if !ok {
		return al.Inputs{"feasible": false, "minimum_present_ticks": nil, "maximum_present_ticks": nil}, nil
	}
	return al.Inputs{"feasible": true, "minimum_present_ticks": lo, "maximum_present_ticks": hi}, nil
}

type i125PriceRow struct {
	currency, unit  string
	price, quantity int64
}

func i125Prices(v any, tick int64) (map[string]i125PriceRow, error) {
	raw, e := i125Array(v, 0, 128)
	if e != nil {
		return nil, e
	}
	o := map[string]i125PriceRow{}
	for _, x := range raw {
		m, e := i125Row(x, "id", "tick", "currency", "unit", "price", "quantity")
		if e != nil {
			return nil, e
		}
		id, e := i125ID(m["id"])
		if e != nil {
			return nil, e
		}
		t, e := i125N(m["tick"], -1000000000000000, 1000000000000000)
		if e != nil {
			return nil, e
		}
		if t != tick {
			return nil, al.Reject(al.Invalid)
		}
		c, e := i125ID(m["currency"])
		if e != nil {
			return nil, e
		}
		u, e := i125ID(m["unit"])
		if e != nil {
			return nil, e
		}
		p, e := i125N(m["price"], 1, 1000000000000)
		if e != nil {
			return nil, e
		}
		q, e := i125N(m["quantity"], 1, 1000000000000)
		if e != nil {
			return nil, e
		}
		if _, ok := o[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		o[id] = i125PriceRow{c, u, p, q}
	}
	return o, nil
}
func i125Price(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 4); e != nil {
		return nil, e
	}
	bt, e := i125N(in["before_tick"], -1000000000000000, 1000000000000000)
	if e != nil {
		return nil, e
	}
	at, e := i125N(in["after_tick"], -1000000000000000, 1000000000000000)
	if e != nil {
		return nil, e
	}
	if at <= bt {
		return i125Err(al.Invalid)
	}
	a, e := i125Prices(in["before"], bt)
	if e != nil {
		return nil, e
	}
	b, e := i125Prices(in["after"], at)
	if e != nil {
		return nil, e
	}
	type accum struct {
		v   [4]*big.Int
		ids []string
	}
	groups := map[string]*accum{}
	onlyA, onlyB, bad := []string{}, []string{}, []string{}
	for id, x := range a {
		if ctx.Err() != nil {
			return i125Err(al.Canceled)
		}
		y, ok := b[id]
		if !ok {
			onlyA = append(onlyA, id)
			continue
		}
		if x.currency != y.currency || x.unit != y.unit {
			bad = append(bad, id)
			continue
		}
		g := groups[x.currency]
		if g == nil {
			g = &accum{}
			for j := range g.v {
				g.v[j] = new(big.Int)
			}
			groups[x.currency] = g
		}
		g.ids = append(g.ids, id)
		p := [4][2]int64{{x.price, x.quantity}, {y.price, x.quantity}, {x.price, y.quantity}, {y.price, y.quantity}}
		for j, z := range p {
			g.v[j].Add(g.v[j], new(big.Int).Mul(big.NewInt(z[0]), big.NewInt(z[1])))
		}
	}
	for id := range b {
		if _, ok := a[id]; !ok {
			onlyB = append(onlyB, id)
		}
	}
	wire := func(a []string) []any {
		sort.Strings(a)
		o := []any{}
		for _, s := range a {
			o = append(o, s)
		}
		return o
	}
	curr := []string{}
	for c := range groups {
		curr = append(curr, c)
	}
	sort.Strings(curr)
	out := []any{}
	for _, c := range curr {
		g := groups[c]
		l := new(big.Rat).SetFrac(g.v[1], g.v[0])
		p := new(big.Rat).SetFrac(g.v[3], g.v[2])
		out = append(out, al.Inputs{"currency": c, "matched_ids": wire(g.ids), "laspeyres": l.RatString(), "paasche": p.RatString(), "fisher_squared": new(big.Rat).Mul(l, p).RatString()})
	}
	return al.Inputs{"groups": out, "before_only": wire(onlyA), "after_only": wire(onlyB), "incompatible": wire(bad)}, nil
}
func i125Rand(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := i125Array(in["predicted"], 1, 9)
	if e != nil {
		return nil, e
	}
	n := len(raw)
	known, e := i125Array(in["known"], n, n)
	if e != nil {
		return nil, e
	}
	p := []string{}
	for _, v := range raw {
		s, e := i125ID(v)
		if e != nil {
			return nil, e
		}
		p = append(p, s)
	}
	k := make([]string, n)
	for i, v := range known {
		if v == nil {
			continue
		}
		s, e := i125ID(v)
		if e != nil {
			return nil, e
		}
		k[i] = s
	}
	lo, hi := int64(-1), int64(-1)
	count := int64(0)
	var a, b []int64
	e = i125Enumerate(ctx, n, func(x []int64) {
		for i := range x {
			if k[i] == "" {
				continue
			}
			for j := 0; j < i; j++ {
				if k[j] != "" && (k[i] == k[j]) != (x[i] == x[j]) {
					return
				}
			}
		}
		var z int64
		for i := range x {
			for j := 0; j < i; j++ {
				if (p[i] == p[j]) == (x[i] == x[j]) {
					z++
				}
			}
		}
		if lo < 0 || z < lo {
			lo = z
			a = append([]int64{}, x...)
		}
		if z > hi {
			hi = z
			b = append([]int64{}, x...)
		}
		count++
	})
	if e != nil {
		return nil, e
	}
	pairs := int64(n * (n - 1) / 2)
	return al.Inputs{"completion_count": count, "pair_count": pairs, "minimum_agreement": lo, "maximum_agreement": hi, "minimum_rand": i125Ratio(lo, pairs), "maximum_rand": i125Ratio(hi, pairs), "minimum_partition": i125Wire(a), "maximum_partition": i125Wire(b)}, nil
}
func i125Coverage(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 3); e != nil {
		return nil, e
	}
	raw, e := i125Array(in["candidates"], 0, 16)
	if e != nil {
		return nil, e
	}
	req, e := i125Array(in["requirements"], 1, 16)
	if e != nil {
		return nil, e
	}
	budget, e := i125N(in["budget"], 0, 16000000000)
	if e != nil {
		return nil, e
	}
	type need struct {
		id          string
		weight, min int64
	}
	needs := []need{}
	ids := map[string]int{}
	for i, x := range req {
		m, e := i125Row(x, "field", "weight", "min_families")
		if e != nil {
			return nil, e
		}
		s, e := i125ID(m["field"])
		if e != nil {
			return nil, e
		}
		w, e := i125N(m["weight"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		n, e := i125N(m["min_families"], 1, 16)
		if e != nil {
			return nil, e
		}
		if _, ok := ids[s]; ok {
			return i125Err(al.Invalid)
		}
		ids[s] = i
		needs = append(needs, need{s, w, n})
	}
	type cand struct {
		family int
		fields []int
		cost   int64
	}
	a := []cand{}
	families := map[string]int{}
	for _, x := range raw {
		m, e := i125Row(x, "family", "fields", "cost")
		if e != nil {
			return nil, e
		}
		f, e := i125ID(m["family"])
		if e != nil {
			return nil, e
		}
		j, ok := families[f]
		if !ok {
			j = len(families)
			families[f] = j
		}
		c, e := i125N(m["cost"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		v, e := i125Array(m["fields"], 0, 16)
		if e != nil {
			return nil, e
		}
		seen := map[int]bool{}
		fields := []int{}
		for _, y := range v {
			s, e := i125ID(y)
			if e != nil {
				return nil, e
			}
			k, ok := ids[s]
			if !ok || seen[k] {
				return i125Err(al.Invalid)
			}
			seen[k] = true
			fields = append(fields, k)
		}
		a = append(a, cand{j, fields, c})
	}
	calc := func(mask int) (int64, int64, []int64) {
		sets := make([]int, len(needs))
		var cost, score int64
		for j, x := range a {
			if mask&(1<<j) != 0 {
				cost += x.cost
				for _, k := range x.fields {
					sets[k] |= 1 << x.family
				}
			}
		}
		counts := []int64{}
		for j, s := range sets {
			n := int64(0)
			for x := s; x > 0; x >>= 1 {
				n += int64(x & 1)
			}
			counts = append(counts, n)
			if n >= needs[j].min {
				score += needs[j].weight
			}
		}
		return cost, score, counts
	}
	best, cost := int64(-1), int64(0)
	chosen := 0
	var counts []int64
	for mask := 0; mask < 1<<len(a); mask++ {
		if ctx.Err() != nil {
			return i125Err(al.Canceled)
		}
		c, s, z := calc(mask)
		if c <= budget && (s > best || s == best && c < cost) {
			best, cost, chosen, counts = s, c, mask, z
		}
	}
	out, selected := []any{}, []any{}
	for j, q := range needs {
		out = append(out, al.Inputs{"field": q.id, "families": counts[j], "covered": counts[j] >= q.min})
	}
	for j := range a {
		if chosen&(1<<j) != 0 {
			selected = append(selected, int64(j))
		}
	}
	return al.Inputs{"score": best, "cost": cost, "selected": selected, "requirements": out}, nil
}
func i125Capture(ctx context.Context, in al.Inputs) (any, error) {
	if e := i125Start(ctx, in, 6); e != nil {
		return nil, e
	}
	a, e := i125N(in["first"], 1, 128)
	if e != nil {
		return nil, e
	}
	b, e := i125N(in["second"], 1, 128)
	if e != nil {
		return nil, e
	}
	o, e := i125N(in["overlap"], 0, min(a, b))
	if e != nil {
		return nil, e
	}
	maxN, e := i125N(in["maximum_population"], a+b-o, 512)
	if e != nil {
		return nil, e
	}
	den, e := i125N(in["alpha_denominator"], 2, 1000000)
	if e != nil {
		return nil, e
	}
	num, e := i125N(in["alpha_numerator"], 1, den-1)
	if e != nil {
		return nil, e
	}
	result := []any{}
	if o == 0 {
		return al.Inputs{"status": "abstain_zero_overlap", "compatible_populations": result}, nil
	}
	threshold := new(big.Rat).SetFrac64(num, 2*den)
	for n := a + b - o; n <= maxN; n++ {
		if ctx.Err() != nil {
			return i125Err(al.Canceled)
		}
		d := new(big.Int).Binomial(n, b)
		lower, upper := new(big.Int), new(big.Int)
		for k := max(int64(0), a+b-n); k <= min(a, b); k++ {
			w := new(big.Int).Mul(new(big.Int).Binomial(a, k), new(big.Int).Binomial(n-a, b-k))
			if k <= o {
				lower.Add(lower, w)
			}
			if k >= o {
				upper.Add(upper, w)
			}
		}
		if new(big.Rat).SetFrac(lower, d).Cmp(threshold) >= 0 && new(big.Rat).SetFrac(upper, d).Cmp(threshold) >= 0 {
			result = append(result, n)
		}
	}
	status := "compatible_set"
	if len(result) == 0 {
		status = "empty_compatible_set"
	}
	return al.Inputs{"status": status, "compatible_populations": result}, nil
}
