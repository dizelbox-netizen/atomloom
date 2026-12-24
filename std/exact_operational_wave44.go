package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalWave44(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_weighted_feedback_arc_order_int", al.Ports{"node_count": al.Int, "arcs": al.Records}, al.Object, w44Feedback},
		{"optimization.maximum_weight_capacity_interval_subset_int", al.Ports{"intervals": al.Records, "capacity": al.Int}, al.Object, w44Intervals},
		{"sequence.shortest_contiguous_token_superstring_int", al.Ports{"strings": al.Array}, al.Object, w44Super},
		{"optimization.minimum_setup_weighted_completion_int", al.Ports{"jobs": al.Records, "initial_setup": al.Array, "setup": al.Array}, al.Object, w44Setup},
		{"optimization.minimum_graph_label_disagreement_int", al.Ports{"unary": al.Array, "edges": al.Records}, al.Object, w44Labels},
		{"optimization.minimum_hamiltonian_path_cost_int", al.Ports{"costs": al.Array, "start": al.Int, "end": al.Int}, al.Object, w44Hamiltonian},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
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
func w44Invalid() (any, error) { return nil, al.Reject(al.Invalid) }
func w44Limit() (any, error)   { return nil, al.Reject(al.Limit) }
func w44Array(v []int) []any {
	r := make([]any, len(v))
	for i, x := range v {
		r[i] = int64(x)
	}
	return r
}
func w44I64Array(v []int64) []any {
	r := make([]any, len(v))
	for i, x := range v {
		r[i] = x
	}
	return r
}

// Every leaf callback sees an independent lexicographic permutation only until return.
func w44Perm(ctx context.Context, n int, visit func([]int)) error {
	p := make([]int, n)
	var rec func(int, int) error
	rec = func(k, mask int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if k == n {
			visit(p)
			return nil
		}
		for i := 0; i < n; i++ {
			if mask&(1<<i) == 0 {
				p[k] = i
				if e := rec(k+1, mask|1<<i); e != nil {
					return e
				}
			}
		}
		return nil
	}
	return rec(0, 0)
}
func w44Feedback(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["arcs"].([]any)
	if n64 > 8 || len(raw) > 56 {
		return w44Limit()
	}
	if n64 < 0 {
		return w44Invalid()
	}
	n := int(n64)
	type edge struct {
		a, b int
		w    int64
	}
	es := []edge{}
	seen := map[[2]int]bool{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return w44Invalid()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		w, z := r["weight"].(int64)
		if !x || !y || !z || a < 0 || b < 0 || a >= n64 || b >= n64 || a == b || w < 0 || seen[[2]int{int(a), int(b)}] {
			return w44Invalid()
		}
		seen[[2]int{int(a), int(b)}] = true
		es = append(es, edge{int(a), int(b), w})
	}
	pos := make([]int, n)
	var best *big.Int
	order := []int{}
	e := w44Perm(ctx, n, func(p []int) {
		for i, x := range p {
			pos[x] = i
		}
		sum := new(big.Int)
		for _, a := range es {
			if pos[a.a] > pos[a.b] {
				sum.Add(sum, big.NewInt(a.w))
			}
		}
		if best == nil || sum.Cmp(best) < 0 {
			best = sum
			order = append([]int{}, p...)
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"cost": best.String(), "order": w44Array(order)}, nil
}
func w44Intervals(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["intervals"].([]any)
	capacity := in["capacity"].(int64)
	if len(raw) > 16 || capacity > 16 {
		return w44Limit()
	}
	if capacity <= 0 {
		return w44Invalid()
	}
	type interval struct{ s, e, w int64 }
	a := []interval{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return w44Invalid()
		}
		s, x := r["start"].(int64)
		e, y := r["end"].(int64)
		w, z := r["weight"].(int64)
		if !x || !y || !z || s >= e {
			return w44Invalid()
		}
		a = append(a, interval{s, e, w})
	}
	cover := make([]uint, len(a))
	for i, x := range a {
		for j, y := range a {
			if y.s <= x.s && x.s < y.e {
				cover[i] |= 1 << j
			}
		}
	}
	best := new(big.Int)
	pick := []int{}
	for mask := uint(1); mask < 1<<len(a); mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		good := true
		for _, m := range cover {
			if bits.OnesCount(mask&m) > int(capacity) {
				good = false
				break
			}
		}
		if !good {
			continue
		}
		sum := new(big.Int)
		p := []int{}
		for i, x := range a {
			if mask&(1<<i) != 0 {
				sum.Add(sum, big.NewInt(x.w))
				p = append(p, i)
			}
		}
		cmp := sum.Cmp(best)
		if cmp > 0 || cmp == 0 && slices.Compare(p, pick) < 0 {
			best = sum
			pick = p
		}
	}
	return al.Inputs{"weight": best.String(), "indices": w44Array(pick)}, nil
}
func w44Contains(hay, needle []int64) bool {
	for i := 0; i+len(needle) <= len(hay); i++ {
		if slices.Equal(hay[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}
func w44Super(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["strings"].([]any)
	if len(raw) > 8 {
		return w44Limit()
	}
	a := [][]int64{}
	for _, v := range raw {
		r, ok := v.([]any)
		if !ok {
			return w44Invalid()
		}
		if len(r) > 8 {
			return w44Limit()
		}
		s := []int64{}
		for _, x := range r {
			z, ok := x.(int64)
			if !ok {
				return w44Invalid()
			}
			s = append(s, z)
		}
		a = append(a, s)
	}
	kept := [][]int64{}
	for i, s := range a {
		redundant := len(s) == 0
		for j, t := range a {
			if i != j && (len(t) > len(s) || len(t) == len(s) && j < i) && w44Contains(t, s) {
				redundant = true
				break
			}
		}
		if !redundant {
			kept = append(kept, s)
		}
	}
	var best []int64
	e := w44Perm(ctx, len(kept), func(p []int) {
		s := []int64{}
		for _, i := range p {
			t := kept[i]
			if w44Contains(s, t) {
				continue
			}
			k := min(len(s), len(t))
			for k > 0 && !slices.Equal(s[len(s)-k:], t[:k]) {
				k--
			}
			s = append(s, t[k:]...)
		}
		if best == nil || len(s) < len(best) || len(s) == len(best) && slices.Compare(s, best) < 0 {
			best = append([]int64{}, s...)
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"length": int64(len(best)), "tokens": w44I64Array(best)}, nil
}

// Rectangular matrix; nil entries are allowed only when nilOK.
func w44Matrix(raw []any, rows, cols int, nilOK, nonnegative bool) ([][]*big.Int, bool) {
	if len(raw) != rows {
		return nil, false
	}
	a := make([][]*big.Int, rows)
	for i, v := range raw {
		row, ok := v.([]any)
		if !ok || len(row) != cols {
			return nil, false
		}
		a[i] = make([]*big.Int, cols)
		for j, x := range row {
			if x == nil && nilOK {
				continue
			}
			z, ok := x.(int64)
			if !ok || nonnegative && z < 0 {
				return nil, false
			}
			a[i][j] = big.NewInt(z)
		}
	}
	return a, true
}
func w44Setup(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["jobs"].([]any)
	n := len(raw)
	if n > 8 {
		return w44Limit()
	}
	type job struct{ d, w int64 }
	jobs := []job{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return w44Invalid()
		}
		d, x := r["duration"].(int64)
		w, y := r["weight"].(int64)
		if !x || !y || d <= 0 || w < 0 {
			return w44Invalid()
		}
		jobs = append(jobs, job{d, w})
	}
	init := in["initial_setup"].([]any)
	if len(init) != n {
		return w44Invalid()
	}
	start := make([]*big.Int, n)
	for i, x := range init {
		v, ok := x.(int64)
		if !ok || v < 0 {
			return w44Invalid()
		}
		start[i] = big.NewInt(v)
	}
	setup, ok := w44Matrix(in["setup"].([]any), n, n, false, true)
	if !ok {
		return w44Invalid()
	}
	var best *big.Int
	order := []int{}
	e := w44Perm(ctx, n, func(p []int) {
		elapsed, sum := new(big.Int), new(big.Int)
		prev := -1
		for _, i := range p {
			if prev < 0 {
				elapsed.Add(elapsed, start[i])
			} else {
				elapsed.Add(elapsed, setup[prev][i])
			}
			elapsed.Add(elapsed, big.NewInt(jobs[i].d))
			sum.Add(sum, new(big.Int).Mul(elapsed, big.NewInt(jobs[i].w)))
			prev = i
		}
		if best == nil || sum.Cmp(best) < 0 {
			best = sum
			order = append([]int{}, p...)
		}
	})
	if e != nil {
		return nil, e
	}
	return al.Inputs{"weighted_completion": best.String(), "order": w44Array(order)}, nil
}
func w44Labels(ctx context.Context, in al.Inputs) (any, error) {
	raw, edges := in["unary"].([]any), in["edges"].([]any)
	n := len(raw)
	if n > 8 || len(edges) > 28 {
		return w44Limit()
	}
	k := 0
	if n > 0 {
		r, ok := raw[0].([]any)
		if !ok || len(r) == 0 {
			return w44Invalid()
		}
		k = len(r)
		if k > 4 {
			return w44Limit()
		}
	}
	unary, ok := w44Matrix(raw, n, k, true, false)
	if !ok {
		return w44Invalid()
	}
	type edge struct {
		a int
		w int64
	}
	adj := make([][]edge, n)
	seen := map[[2]int]bool{}
	for _, v := range edges {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return w44Invalid()
		}
		a, x := r["left"].(int64)
		b, y := r["right"].(int64)
		w, z := r["weight"].(int64)
		if !x || !y || !z || a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b || w < 0 {
			return w44Invalid()
		}
		lo, hi := int(min(a, b)), int(max(a, b))
		key := [2]int{lo, hi}
		if seen[key] {
			return w44Invalid()
		}
		seen[key] = true
		adj[hi] = append(adj[hi], edge{lo, w})
	}
	p := make([]int, n)
	var best *big.Int
	labels := []int{}
	var rec func(int, *big.Int) error
	rec = func(i int, cost *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == n {
			if best == nil || cost.Cmp(best) < 0 {
				best = new(big.Int).Set(cost)
				labels = append([]int{}, p...)
			}
			return nil
		}
		for j, u := range unary[i] {
			if u == nil {
				continue
			}
			p[i] = j
			s := new(big.Int).Add(cost, u)
			for _, e := range adj[i] {
				if p[e.a] != j {
					s.Add(s, big.NewInt(e.w))
				}
			}
			if e := rec(i+1, s); e != nil {
				return e
			}
		}
		return nil
	}
	if e := rec(0, new(big.Int)); e != nil {
		return nil, e
	}
	if best == nil {
		return al.Inputs{"feasible": false, "cost": nil, "labels": nil}, nil
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "labels": w44Array(labels)}, nil
}
func w44Hamiltonian(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["costs"].([]any)
	n := len(raw)
	if n > 9 {
		return w44Limit()
	}
	s, t := in["start"].(int64), in["end"].(int64)
	if n == 0 || s < 0 || t < 0 || s >= int64(n) || t >= int64(n) || n > 1 && s == t {
		return w44Invalid()
	}
	costs, ok := w44Matrix(raw, n, n, true, false)
	if !ok {
		return w44Invalid()
	}
	p := make([]int, n)
	p[0] = int(s)
	var best *big.Int
	order := []int{}
	var rec func(int, int, *big.Int) error
	rec = func(k, mask int, cost *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if k == n {
			if best == nil || cost.Cmp(best) < 0 {
				best = new(big.Int).Set(cost)
				order = append([]int{}, p...)
			}
			return nil
		}
		for i := 0; i < n; i++ {
			if mask&(1<<i) != 0 || (i == int(t)) != (k == n-1) || costs[p[k-1]][i] == nil {
				continue
			}
			p[k] = i
			if e := rec(k+1, mask|1<<i, new(big.Int).Add(cost, costs[p[k-1]][i])); e != nil {
				return e
			}
		}
		return nil
	}
	if e := rec(1, 1<<int(s), new(big.Int)); e != nil {
		return nil, e
	}
	if best == nil {
		return al.Inputs{"feasible": false, "cost": nil, "order": nil}, nil
	}
	return al.Inputs{"feasible": true, "cost": best.String(), "order": w44Array(order)}, nil
}
