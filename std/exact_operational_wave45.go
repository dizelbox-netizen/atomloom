package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
)

func registerExactOperationalWave45(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_undirected_graph_bandwidth", al.Ports{"node_count": al.Int, "edges": al.Records}, w45Bandwidth},
		{"optimization.maximum_weight_disjoint_set_packing_int", al.Ports{"sets": al.Array, "weights": al.Array}, w45Packing},
		{"optimization.minimum_worst_scenario_assignment_int", al.Ports{"scenarios": al.Array}, w45Robust},
		{"optimization.maximum_fixed_cardinality_pair_dispersion_int", al.Ports{"distances": al.Array, "count": al.Int}, w45Dispersion},
		{"optimization.maximum_weight_degree_bounded_subgraph_int", al.Ports{"degrees": al.Array, "edges": al.Records}, w45Degree},
		{"optimization.minimum_unrelated_two_machine_weighted_completion_int", al.Ports{"jobs": al.Records}, w45Machines},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := op.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); e != nil {
			return e
		}
	}
	return nil
}

type w45Edge struct {
	a, b int
	w    int64
}

func w45Edges(raw []any, n int, weighted bool) ([]w45Edge, error) {
	es := []w45Edge{}
	seen := map[[2]int]bool{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		l := 2
		if weighted {
			l = 3
		}
		if !ok || len(r) != l {
			return nil, al.Reject(al.Invalid)
		}
		a, x := r["left"].(int64)
		b, y := r["right"].(int64)
		w := int64(0)
		if weighted {
			var z bool
			w, z = r["weight"].(int64)
			if !z {
				return nil, al.Reject(al.Invalid)
			}
		}
		if !x || !y || a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b {
			return nil, al.Reject(al.Invalid)
		}
		if a > b {
			a, b = b, a
		}
		k := [2]int{int(a), int(b)}
		if seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		es = append(es, w45Edge{int(a), int(b), w})
	}
	return es, nil
}
func w45Bandwidth(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["edges"].([]any)
	if n64 > 8 || len(raw) > 28 {
		return w44Limit()
	}
	if n64 < 0 {
		return w44Invalid()
	}
	n := int(n64)
	es, e := w45Edges(raw, n, false)
	if e != nil {
		return nil, e
	}
	best := n + 1
	order := []int{}
	pos := make([]int, n)
	e = w44Perm(ctx, n, func(p []int) {
		for j, v := range p {
			pos[v] = j
		}
		bw := 0
		for _, g := range es {
			d := pos[g.a] - pos[g.b]
			if d < 0 {
				d = -d
			}
			if d > bw {
				bw = d
			}
		}
		if bw < best {
			best = bw
			order = append([]int{}, p...)
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"bandwidth": int64(best), "order": w44Array(order)}, nil
}
func w45Indices(mask, n int) []any {
	r := []any{}
	for i := 0; i < n; i++ {
		if mask&(1<<i) != 0 {
			r = append(r, int64(i))
		}
	}
	return r
}
func w45Packing(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["sets"].([]any)
	weights := in["weights"].([]any)
	n := len(raw)
	if n > 16 || len(weights) > 16 {
		return w44Limit()
	}
	if len(weights) != n {
		return w44Invalid()
	}
	masks := make([]uint64, n)
	ws := make([]int64, n)
	for i, v := range raw {
		a, ok := v.([]any)
		if !ok {
			return w44Invalid()
		}
		if len(a) > 64 {
			return w44Limit()
		}
		if len(a) == 0 {
			return w44Invalid()
		}
		w, ok := weights[i].(int64)
		if !ok {
			return w44Invalid()
		}
		ws[i] = w
		for _, z := range a {
			j, ok := z.(int64)
			if !ok || j < 0 || j >= 64 || masks[i]&(uint64(1)<<uint(j)) != 0 {
				return w44Invalid()
			}
			masks[i] |= uint64(1) << uint(j)
		}
	}
	best := new(big.Int)
	chosen := 0
	for m := 1; m < 1<<n; m++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var used uint64
		ok := true
		s := new(big.Int)
		for j, b := range masks {
			if m&(1<<j) != 0 {
				if used&b != 0 {
					ok = false
					break
				}
				used |= b
				s.Add(s, big.NewInt(ws[j]))
			}
		}
		if ok && s.Cmp(best) > 0 {
			best = s
			chosen = m
		}
	}
	return al.Inputs{"weight": best.String(), "indices": w45Indices(chosen, n)}, nil
}
func w45Matrix(v any, n int) ([][]int64, error) {
	raw, ok := v.([]any)
	if !ok || len(raw) != n {
		return nil, al.Reject(al.Invalid)
	}
	m := make([][]int64, n)
	for i, v := range raw {
		row, ok := v.([]any)
		if !ok || len(row) != n {
			return nil, al.Reject(al.Invalid)
		}
		m[i] = make([]int64, n)
		for j, z := range row {
			q, ok := z.(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			m[i][j] = q
		}
	}
	return m, nil
}
func w45Robust(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["scenarios"].([]any)
	if len(raw) > 8 {
		return w44Limit()
	}
	if len(raw) == 0 {
		return w44Invalid()
	}
	a, ok := raw[0].([]any)
	if !ok {
		return w44Invalid()
	}
	n := len(a)
	if n > 7 {
		return w44Limit()
	}
	ms := [][][]int64{}
	for _, v := range raw {
		m, e := w45Matrix(v, n)
		if e != nil {
			return nil, e
		}
		ms = append(ms, m)
	}
	var best *big.Int
	assignment := []int{}
	e := w44Perm(ctx, n, func(p []int) {
		var worst *big.Int
		for _, m := range ms {
			s := new(big.Int)
			for i, j := range p {
				s.Add(s, big.NewInt(m[i][j]))
			}
			if worst == nil || s.Cmp(worst) > 0 {
				worst = s
			}
		}
		if best == nil || worst.Cmp(best) < 0 {
			best = worst
			assignment = append([]int{}, p...)
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"worst_cost": best.String(), "assignment": w44Array(assignment)}, nil
}
func w45Dispersion(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["distances"].([]any)
	n := len(raw)
	k := in["count"].(int64)
	if n > 16 {
		return w44Limit()
	}
	if k < 0 || k > int64(n) {
		return w44Invalid()
	}
	d, e := w45Matrix(raw, n)
	if e != nil {
		return nil, e
	}
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if d[i][j] < 0 || d[i][j] != d[j][i] || (i == j && d[i][j] != 0) {
				return w44Invalid()
			}
		}
	}
	var best *big.Int
	chosen := 0
	for m := 0; m < 1<<n; m++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if bits.OnesCount(uint(m)) != int(k) {
			continue
		}
		s := new(big.Int)
		for i := 0; i < n; i++ {
			if m&(1<<i) == 0 {
				continue
			}
			for j := i + 1; j < n; j++ {
				if m&(1<<j) != 0 {
					s.Add(s, big.NewInt(d[i][j]))
				}
			}
		}
		if best == nil || s.Cmp(best) > 0 {
			best = s
			chosen = m
		}
	}
	return al.Inputs{"dispersion": best.String(), "indices": w45Indices(chosen, n)}, nil
}
func w45Degree(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["degrees"].([]any)
	edges := in["edges"].([]any)
	n := len(raw)
	if n > 16 || len(edges) > 16 {
		return w44Limit()
	}
	cap := make([]int, n)
	for i, v := range raw {
		q, ok := v.(int64)
		if !ok || q < 0 || q > int64(n-1) {
			return w44Invalid()
		}
		cap[i] = int(q)
	}
	es, e := w45Edges(edges, n, true)
	if e != nil {
		return nil, e
	}
	best := new(big.Int)
	chosen := 0
	for m := 1; m < 1<<len(es); m++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		deg := make([]int, n)
		ok := true
		s := new(big.Int)
		for j, g := range es {
			if m&(1<<j) == 0 {
				continue
			}
			deg[g.a]++
			deg[g.b]++
			if deg[g.a] > cap[g.a] || deg[g.b] > cap[g.b] {
				ok = false
				break
			}
			s.Add(s, big.NewInt(g.w))
		}
		if ok && s.Cmp(best) > 0 {
			best = s
			chosen = m
		}
	}
	return al.Inputs{"weight": best.String(), "edge_indices": w45Indices(chosen, len(es))}, nil
}
func w45Machines(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["jobs"].([]any)
	n := len(raw)
	if n > 7 {
		return w44Limit()
	}
	type job struct{ a, b, w int64 }
	jobs := []job{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return w44Invalid()
		}
		a, x := r["duration_a"].(int64)
		b, y := r["duration_b"].(int64)
		w, z := r["weight"].(int64)
		if !x || !y || !z || a <= 0 || b <= 0 || w < 0 {
			return w44Invalid()
		}
		jobs = append(jobs, job{a, b, w})
	}
	var best *big.Int
	order := []int{}
	split := 0
	e := w44Perm(ctx, n, func(p []int) {
		for k := 0; k <= n; k++ {
			s := new(big.Int)
			clock := new(big.Int)
			for i, j := range p {
				if i == k {
					clock.SetInt64(0)
				}
				d := jobs[j].a
				if i >= k {
					d = jobs[j].b
				}
				clock.Add(clock, big.NewInt(d))
				s.Add(s, new(big.Int).Mul(clock, big.NewInt(jobs[j].w)))
			}
			if best == nil || s.Cmp(best) < 0 {
				best = s
				order = append([]int{}, p...)
				split = k
			}
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"weighted_completion": best.String(), "machine_a": w44Array(order[:split]), "machine_b": w44Array(order[split:])}, nil
}
