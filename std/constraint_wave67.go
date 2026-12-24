package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
)

func registerConstraintWave67(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"logic.solve_two_sat", al.Ports{"variable_count": al.Int, "clauses": al.Array}, w67TwoSAT},
		{"logic.infer_horn_least_model", al.Ports{"variable_count": al.Int, "clauses": al.Array}, w67Horn},
		{"logic.solve_boolean_xor_affine", al.Ports{"variable_count": al.Int, "equations": al.Records}, w67XOR},
		{"optimization.maximum_weight_cnf_satisfaction_int", al.Ports{"variable_count": al.Int, "clauses": al.Records}, w67MaxSAT},
		{"logic.audit_cnf_backbone", al.Ports{"variable_count": al.Int, "clauses": al.Array}, w67Backbone},
		{"logic.find_deletion_minimal_cnf_unsat_core", al.Ports{"variable_count": al.Int, "clauses": al.Array}, w67Core},
		{"logic.compile_ordered_reduced_cnf_decision_diagram", al.Ports{"variable_count": al.Int, "clauses": al.Array}, w67BDD},
		{"optimization.propagate_binary_arc_consistency_int", al.Ports{"domains": al.Array, "constraints": al.Records}, w67AC},
		{"optimization.filter_all_different_support_int", al.Ports{"domains": al.Array}, w67AllDiff},
		{"optimization.filter_extensional_table_support_int", al.Ports{"domains": al.Array, "tuples": al.Array}, w67Table},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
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
func w67Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w67N(in al.Inputs, cap int) (int, error) {
	v, ok := in["variable_count"].(int64)
	if !ok || v < 1 {
		return 0, al.Reject(al.Invalid)
	}
	if v > int64(cap) {
		return 0, al.Reject(al.Limit)
	}
	return int(v), nil
}

type w67Clause struct {
	p, m uint64
	lits []int
}

func w67Parse(v any, n, width int) (w67Clause, error) {
	a, e := w67Array(v, width)
	c := w67Clause{}
	if e != nil {
		return c, e
	}
	for _, x := range a {
		l, ok := x.(int64)
		if !ok || l == 0 || l < -int64(n) || l > int64(n) {
			return c, al.Reject(al.Invalid)
		}
		c.lits = append(c.lits, int(l))
		if l > 0 {
			c.p |= uint64(1) << (l - 1)
		} else {
			c.m |= uint64(1) << (-l - 1)
		}
	}
	return c, nil
}
func w67Clauses(v any, n, width, cap int) ([]w67Clause, error) {
	a, e := w67Array(v, cap)
	if e != nil {
		return nil, e
	}
	out := make([]w67Clause, len(a))
	for i, x := range a {
		out[i], e = w67Parse(x, n, width)
		if e != nil {
			return nil, e
		}
	}
	return out, nil
}
func (c w67Clause) truth(m uint64) bool { return c.p&m != 0 || c.m&^m != 0 }
func w67Truth(cs []w67Clause, m uint64) bool {
	for _, c := range cs {
		if !c.truth(m) {
			return false
		}
	}
	return true
}
func w67Bits(m uint64, n int) []any {
	a := make([]any, n)
	for i := range a {
		a[i] = m&(uint64(1)<<i) != 0
	}
	return a
}
func w67Mask(n int) uint64 { return ^uint64(0) >> (64 - n) }

// enumeration order false-before-true, variable 1 most significant in lex order.
func w67Lex(i uint64, n int) uint64 { return bits.Reverse64(i) >> (64 - n) }
func w67Find(ctx context.Context, n int, cs []w67Clause) (bool, uint64, error) {
	for i := uint64(0); i < uint64(1)<<n; i++ {
		if i%128 == 0 && ctx.Err() != nil {
			return false, 0, al.Reject(al.Canceled)
		}
		m := w67Lex(i, n)
		if w67Truth(cs, m) {
			return true, m, nil
		}
	}
	return false, 0, nil
}
func w67TwoSAT(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w67N(in, 32)
	if e != nil {
		return nil, e
	}
	cs, e := w67Clauses(in["clauses"], n, 2, 256)
	if e != nil {
		return nil, e
	}
	// Node 2*(v-1) means false, following node true. Transitive closure.
	node := func(l int) int {
		if l < 0 {
			return 2 * (-l - 1)
		}
		return 2*(l-1) + 1
	}
	g := make([]uint64, 2*n)
	for i := range g {
		g[i] = uint64(1) << i
	}
	for _, c := range cs {
		if len(c.lits) == 0 {
			return al.Inputs{"satisfiable": false, "assignment": []any{}}, nil
		}
		a := node(c.lits[0])
		b := a
		if len(c.lits) == 2 {
			b = node(c.lits[1])
		}
		g[a^1] |= uint64(1) << b
		g[b^1] |= uint64(1) << a
	}
	close := func(g []uint64) bool {
		for k := range g {
			for i := range g {
				if g[i]&(uint64(1)<<k) != 0 {
					g[i] |= g[k]
				}
			}
		}
		for i := 0; i < 2*n; i += 2 {
			if g[i]&(uint64(1)<<(i+1)) != 0 && g[i+1]&(uint64(1)<<i) != 0 {
				return false
			}
		}
		return true
	}
	if !close(g) {
		return al.Inputs{"satisfiable": false, "assignment": []any{}}, nil
	}
	var m uint64
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		h := append([]uint64(nil), g...)
		h[2*i+1] |= uint64(1) << (2 * i)
		if close(h) {
			g = h
		} else {
			g[2*i] |= uint64(1) << (2*i + 1)
			if !close(g) {
				return nil, al.Reject(al.Invalid)
			}
			m |= uint64(1) << i
		}
	}
	return al.Inputs{"satisfiable": true, "assignment": w67Bits(m, n)}, nil
}
func w67Horn(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w67N(in, 64)
	if e != nil {
		return nil, e
	}
	cs, e := w67Clauses(in["clauses"], n, 128, 256)
	if e != nil {
		return nil, e
	}
	for _, c := range cs {
		if bits.OnesCount64(c.p) > 1 {
			return nil, al.Reject(al.Invalid)
		}
	}
	var m uint64
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		before := m
		for _, c := range cs {
			if c.m&^m == 0 {
				if c.p == 0 {
					return al.Inputs{"satisfiable": false, "least_model": []any{}}, nil
				}
				m |= c.p
			}
		}
		if before == m {
			break
		}
	}
	return al.Inputs{"satisfiable": true, "least_model": w67Bits(m, n)}, nil
}
func w67XOR(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w67N(in, 64)
	if e != nil {
		return nil, e
	}
	a, e := w67Array(in["equations"], 256)
	if e != nil {
		return nil, e
	}
	type row struct {
		m uint64
		b bool
	}
	rs := []row{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		vs, e := w67Array(r["variables"], 64)
		if e != nil {
			return nil, e
		}
		b, ok := r["rhs"].(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		var m uint64
		for _, v := range vs {
			i, ok := v.(int64)
			if !ok || i < 1 || i > int64(n) || m&(uint64(1)<<(i-1)) != 0 {
				return nil, al.Reject(al.Invalid)
			}
			m |= uint64(1) << (i - 1)
		}
		rs = append(rs, row{m, b})
	}
	pivot := make([]int, n)
	for i := range pivot {
		pivot[i] = -1
	}
	rank := 0
	for j := 0; j < n; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		bit := uint64(1) << j
		k := rank
		for k < len(rs) && rs[k].m&bit == 0 {
			k++
		}
		if k == len(rs) {
			continue
		}
		rs[k], rs[rank] = rs[rank], rs[k]
		for i := range rs {
			if i != rank && rs[i].m&bit != 0 {
				rs[i].m ^= rs[rank].m
				rs[i].b = rs[i].b != rs[rank].b
			}
		}
		pivot[j] = rank
		rank++
	}
	for _, r := range rs {
		if r.m == 0 && r.b {
			return al.Inputs{"consistent": false, "rank": int64(rank), "particular": []any{}, "free_variables": []any{}, "basis": []any{}}, nil
		}
	}
	var m uint64
	free, basis := []any{}, []any{}
	for j, p := range pivot {
		if p >= 0 && rs[p].b {
			m |= uint64(1) << j
		}
		if p < 0 {
			v := uint64(1) << j
			for k, p2 := range pivot {
				if p2 >= 0 && rs[p2].m&(uint64(1)<<j) != 0 {
					v |= uint64(1) << k
				}
			}
			free = append(free, int64(j+1))
			basis = append(basis, w67Bits(v, n))
		}
	}
	return al.Inputs{"consistent": true, "rank": int64(rank), "particular": w67Bits(m, n), "free_variables": free, "basis": basis}, nil
}
func w67MaxSAT(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w67N(in, 16)
	if e != nil {
		return nil, e
	}
	a, e := w67Array(in["clauses"], 64)
	if e != nil {
		return nil, e
	}
	cs := []w67Clause{}
	ws := []*big.Int{}
	total := new(big.Int)
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		c, e := w67Parse(r["literals"], n, 64)
		if e != nil {
			return nil, e
		}
		if (c.p|c.m)&^w67Mask(n) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		w, ok := r["weight"].(int64)
		if !ok || w < 0 {
			return nil, al.Reject(al.Invalid)
		}
		cs = append(cs, c)
		z := big.NewInt(w)
		ws = append(ws, z)
		total.Add(total, z)
	}
	best := big.NewInt(-1)
	sum := new(big.Int)
	var winner uint64
	for i := uint64(0); i < uint64(1)<<n; i++ {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := w67Lex(i, n)
		sum.SetInt64(0)
		for j, c := range cs {
			if c.truth(m) {
				sum.Add(sum, ws[j])
			}
		}
		if sum.Cmp(best) > 0 {
			best.Set(sum)
			winner = m
		}
	}
	satisfied := []any{}
	for j, c := range cs {
		if c.truth(winner) {
			satisfied = append(satisfied, int64(j))
		}
	}
	return al.Inputs{"assignment": w67Bits(winner, n), "satisfied_clause_indices": satisfied, "satisfied_weight": best.String(), "unsatisfied_weight": new(big.Int).Sub(total, best).String()}, nil
}
func w67Backbone(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w67N(in, 16)
	if e != nil {
		return nil, e
	}
	cs, e := w67Clauses(in["clauses"], n, 64, 64)
	if e != nil {
		return nil, e
	}
	var union, inter, count uint64
	inter = w67Mask(n)
	for i := uint64(0); i < uint64(1)<<n; i++ {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if w67Truth(cs, i) {
			union |= i
			inter &= i
			count++
		}
	}
	f := []any{}
	if count > 0 {
		for i := 0; i < n; i++ {
			b := uint64(1) << i
			if inter&b != 0 || union&b == 0 {
				f = append(f, al.Inputs{"variable": int64(i + 1), "value": inter&b != 0})
			}
		}
	}
	return al.Inputs{"satisfiable": count > 0, "forced": f}, nil
}
func w67Core(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w67N(in, 14)
	if e != nil {
		return nil, e
	}
	cs, e := w67Clauses(in["clauses"], n, 64, 32)
	if e != nil {
		return nil, e
	}
	sat, _, e := w67Find(ctx, n, cs)
	if e != nil {
		return nil, e
	}
	ids := []any{}
	if sat {
		return al.Inputs{"unsatisfiable": false, "clause_indices": ids}, nil
	}
	kept := make([]bool, len(cs))
	for i := range kept {
		kept[i] = true
	}
	for i := range cs {
		kept[i] = false
		trial := []w67Clause{}
		for j, c := range cs {
			if kept[j] {
				trial = append(trial, c)
			}
		}
		sat, _, e = w67Find(ctx, n, trial)
		if e != nil {
			return nil, e
		}
		if sat {
			kept[i] = true
		}
	}
	for i, k := range kept {
		if k {
			ids = append(ids, int64(i))
		}
	}
	return al.Inputs{"unsatisfiable": true, "clause_indices": ids}, nil
}
func w67BDD(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w67N(in, 14)
	if e != nil {
		return nil, e
	}
	cs, e := w67Clauses(in["clauses"], n, 64, 64)
	if e != nil {
		return nil, e
	}
	nodes := []any{}
	type key struct{ v, lo, hi int64 }
	seen := map[key]int64{}
	var build func(int, uint64) (int64, error)
	build = func(i int, m uint64) (int64, error) {
		if ctx.Err() != nil {
			return 0, al.Reject(al.Canceled)
		}
		if i == n {
			if w67Truth(cs, m) {
				return 1, nil
			}
			return 0, nil
		}
		lo, e := build(i+1, m)
		if e != nil {
			return 0, e
		}
		hi, e := build(i+1, m|uint64(1)<<i)
		if e != nil {
			return 0, e
		}
		if lo == hi {
			return lo, nil
		}
		k := key{int64(i + 1), lo, hi}
		if id, ok := seen[k]; ok {
			return id, nil
		}
		if len(nodes) >= 4096 {
			return 0, al.Reject(al.Limit)
		}
		id := int64(len(nodes) + 2)
		seen[k] = id
		nodes = append(nodes, al.Inputs{"id": id, "variable": k.v, "low": lo, "high": hi})
		return id, nil
	}
	root, e := build(0, 0)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"root": root, "nodes": nodes}, nil
}
func w67Domains(v any) ([][]int64, error) {
	a, e := w67Array(v, 16)
	if e != nil {
		return nil, e
	}
	if len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([][]int64, len(a))
	for i, x := range a {
		d, e := w67Array(x, 16)
		if e != nil {
			return nil, e
		}
		seen := map[int64]bool{}
		out[i] = []int64{}
		for _, v := range d {
			k, ok := v.(int64)
			if !ok || seen[k] {
				return nil, al.Reject(al.Invalid)
			}
			seen[k] = true
			out[i] = append(out[i], k)
		}
		sort.Slice(out[i], func(a, b int) bool { return out[i][a] < out[i][b] })
	}
	return out, nil
}
func w67Has(d []int64, v int64) bool {
	i := sort.Search(len(d), func(i int) bool { return d[i] >= v })
	return i < len(d) && d[i] == v
}
func w67DS(d [][]int64) []any {
	o := make([]any, len(d))
	for i, x := range d {
		a := make([]any, len(x))
		for j, v := range x {
			a[j] = v
		}
		o[i] = a
	}
	return o
}
func w67Tuple(v any, n int) ([]int64, error) {
	a, e := w67Array(v, n)
	if e != nil {
		return nil, e
	}
	if len(a) != n {
		return nil, al.Reject(al.Invalid)
	}
	o := make([]int64, n)
	for i, x := range a {
		k, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		o[i] = k
	}
	return o, nil
}
func w67AC(ctx context.Context, in al.Inputs) (any, error) {
	d, e := w67Domains(in["domains"])
	if e != nil {
		return nil, e
	}
	a, e := w67Array(in["constraints"], 120)
	if e != nil {
		return nil, e
	}
	type edge struct {
		i, j int
		p    map[[2]int64]bool
	}
	es := []edge{}
	seen := map[[2]int64]bool{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		i, I := r["left"].(int64)
		j, J := r["right"].(int64)
		if !I || !J || i < 0 || i >= j || j >= int64(len(d)) || seen[[2]int64{i, j}] {
			return nil, al.Reject(al.Invalid)
		}
		seen[[2]int64{i, j}] = true
		ps, e := w67Array(r["pairs"], 256)
		if e != nil {
			return nil, e
		}
		p := map[[2]int64]bool{}
		for _, v := range ps {
			t, e := w67Tuple(v, 2)
			if e != nil {
				return nil, e
			}
			k := [2]int64{t[0], t[1]}
			if p[k] {
				return nil, al.Reject(al.Invalid)
			}
			p[k] = true
		}
		es = append(es, edge{int(i), int(j), p})
	}
	for {
		change := false
		for _, r := range es {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for b := 0; b < 2; b++ {
				i, j := r.i, r.j
				if b == 1 {
					i, j = j, i
				}
				next := []int64{}
				for _, x := range d[i] {
					for _, y := range d[j] {
						key := [2]int64{x, y}
						if b == 1 {
							key = [2]int64{y, x}
						}
						if r.p[key] {
							next = append(next, x)
							break
						}
					}
				}
				if len(next) != len(d[i]) {
					change = true
					d[i] = next
				}
			}
		}
		if !change {
			break
		}
	}
	failed := false
	for _, x := range d {
		if len(x) == 0 {
			failed = true
		}
	}
	return al.Inputs{"domains": w67DS(d), "empty_domain": failed}, nil
}
func w67AllDiff(ctx context.Context, in al.Inputs) (any, error) {
	d, e := w67Domains(in["domains"])
	if e != nil {
		return nil, e
	}
	match := func(fix int, v int64) bool {
		owner := map[int64]int{}
		if fix >= 0 {
			owner[v] = fix
		}
		var aug func(int, map[int64]bool) bool
		aug = func(i int, seen map[int64]bool) bool {
			for _, x := range d[i] {
				if seen[x] {
					continue
				}
				seen[x] = true
				j, ok := owner[x]
				if !ok || j != fix && aug(j, seen) {
					owner[x] = i
					return true
				}
			}
			return false
		}
		for i := range d {
			if i != fix && !aug(i, map[int64]bool{}) {
				return false
			}
		}
		return true
	}
	feasible := match(-1, 0)
	out := make([][]int64, len(d))
	if feasible {
		for i, x := range d {
			for _, v := range x {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				if match(i, v) {
					out[i] = append(out[i], v)
				}
			}
		}
	}
	return al.Inputs{"feasible": feasible, "domains": w67DS(out)}, nil
}
func w67Table(ctx context.Context, in al.Inputs) (any, error) {
	d, e := w67Domains(in["domains"])
	if e != nil {
		return nil, e
	}
	a, e := w67Array(in["tuples"], 4096)
	if e != nil {
		return nil, e
	}
	support := make([]map[int64]bool, len(d))
	for i := range d {
		support[i] = map[int64]bool{}
	}
	count := int64(0)
	seen := map[[16]int64]bool{}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t, e := w67Tuple(x, len(d))
		if e != nil {
			return nil, e
		}
		var key [16]int64
		copy(key[:], t)
		if seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		good := true
		for i, v := range t {
			if !w67Has(d[i], v) {
				good = false
			}
		}
		if good {
			count++
			for i, v := range t {
				support[i][v] = true
			}
		}
	}
	out := make([][]int64, len(d))
	for i, x := range d {
		for _, v := range x {
			if support[i][v] {
				out[i] = append(out[i], v)
			}
		}
	}
	return al.Inputs{"feasible": count > 0, "compatible_tuple_count": count, "domains": w67DS(out)}, nil
}
