package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/bits"
	"sort"
)

func registerTestEngineeringWave83(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"design.audit_feasible_t_way_test_coverage_int", al.Ports{"level_counts": al.Array, "feasible_rows": al.Array, "strength": al.Int, "selected": al.Array}, w83Coverage},
		{"design.minimum_feasible_t_way_test_suite_int", al.Ports{"level_counts": al.Array, "feasible_rows": al.Array, "strength": al.Int}, w83MinCover},
		{"design.audit_unique_cause_mcdc_int", al.Ports{"variable_count": al.Int, "outputs": al.Array, "selected": al.Array}, w83MCDC},
		{"design.minimum_unique_cause_mcdc_suite_int", al.Ports{"variable_count": al.Int, "outputs": al.Array}, w83MinMCDC},
		{"logic.audit_saved_mealy_trace_int", al.Ports{"machine": al.Object, "word": al.Array, "observed": al.Array}, w83Trace},
		{"logic.shortest_mealy_state_distinguishing_word_int", al.Ports{"machine": al.Object, "left": al.Int, "right": al.Int}, w83Distinguish},
		{"logic.build_mealy_characterizing_suffix_suite_int", al.Ports{"machine": al.Object}, w83Characterize},
		{"logic.compare_mealy_output_languages_int", al.Ports{"left": al.Object, "right": al.Object}, w83Compare},
		{"logic.shortest_mealy_transition_cover_walk_int", al.Ports{"machine": al.Object}, w83TransitionCover},
		{"design.minimum_saved_mealy_transition_pair_suite_int", al.Ports{"machine": al.Object, "words": al.Array}, w83PairSuite},
		{"design.shrink_mealy_terminal_output_mismatch_word_int", al.Ports{"left": al.Object, "right": al.Object, "word": al.Array}, w83Shrink},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if e != nil {
				return nil, e
			}
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, al.Reject(al.Invalid)
			}
			if len(raw) > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			return v, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}
func w83A(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w83Ord(v any, n int) (int, bool) {
	i, ok := v.(int64)
	return int(i), ok && i >= 0 && i < int64(n)
}
func w83IDs(a []int) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = int64(x)
	}
	return o
}
func w83Int64s(a []int64) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x
	}
	return o
}
func w83Selection(v any, n int) ([]int, error) {
	a, e := w83A(v, n)
	if e != nil {
		return nil, e
	}
	out := []int{}
	seen := map[int]bool{}
	for _, x := range a {
		i, ok := w83Ord(x, n)
		if !ok || seen[i] {
			return nil, al.Reject(al.Invalid)
		}
		seen[i] = true
		out = append(out, i)
	}
	sort.Ints(out)
	return out, nil
}
func w83Combs(n, k int, fn func([]int) bool) bool {
	a := []int{}
	var rec func(int) bool
	rec = func(start int) bool {
		if len(a) == k {
			return fn(a)
		}
		for i := start; i <= n-(k-len(a)); i++ {
			a = append(a, i)
			if rec(i + 1) {
				return true
			}
			a = a[:len(a)-1]
		}
		return false
	}
	return rec(0)
}

type w83Projection struct {
	factors, levels [3]int
	strength        int
}
type w83Problem struct {
	rows  int
	keys  []w83Projection
	masks [][]uint64
}

func w83ProblemLoad(ctx context.Context, in al.Inputs, cap int) (w83Problem, error) {
	p := w83Problem{}
	a, e := w83A(in["level_counts"], 8)
	if e != nil {
		return p, e
	}
	if len(a) == 0 {
		return p, al.Reject(al.Invalid)
	}
	levels := []int{}
	for _, x := range a {
		n, ok := x.(int64)
		if !ok || n < 1 || n > 8 {
			return p, al.Reject(al.Invalid)
		}
		levels = append(levels, int(n))
	}
	k, K := in["strength"].(int64)
	if !K || k < 1 || k > 3 || k > int64(len(levels)) {
		return p, al.Reject(al.Invalid)
	}
	raw, e := w83A(in["feasible_rows"], cap)
	if e != nil {
		return p, e
	}
	rows := [][]int{}
	seen := map[[8]int]bool{}
	for _, x := range raw {
		r, e := w83A(x, 8)
		if e != nil {
			return p, e
		}
		if len(r) != len(levels) {
			return p, al.Reject(al.Invalid)
		}
		v := []int{}
		var key [8]int
		for j, x := range r {
			i, ok := w83Ord(x, levels[j])
			if !ok {
				return p, al.Reject(al.Invalid)
			}
			v = append(v, i)
			key[j] = i
		}
		if seen[key] {
			return p, al.Reject(al.Invalid)
		}
		seen[key] = true
		rows = append(rows, v)
	}
	keys := map[w83Projection]bool{}
	projs := make([][]w83Projection, len(rows))
	for i, r := range rows {
		if ctx.Err() != nil {
			return p, al.Reject(al.Canceled)
		}
		w83Combs(len(levels), int(k), func(ids []int) bool {
			q := w83Projection{strength: int(k)}
			for j, f := range ids {
				q.factors[j] = f
				q.levels[j] = r[f]
			}
			keys[q] = true
			projs[i] = append(projs[i], q)
			return false
		})
	}
	if len(keys) > 8192 {
		return p, al.Reject(al.Limit)
	}
	for q := range keys {
		p.keys = append(p.keys, q)
	}
	sort.Slice(p.keys, func(i, j int) bool {
		a, b := p.keys[i], p.keys[j]
		for t := 0; t < a.strength; t++ {
			if a.factors[t] != b.factors[t] {
				return a.factors[t] < b.factors[t]
			}
		}
		for t := 0; t < a.strength; t++ {
			if a.levels[t] != b.levels[t] {
				return a.levels[t] < b.levels[t]
			}
		}
		return false
	})
	idx := map[w83Projection]int{}
	for i, q := range p.keys {
		idx[q] = i
	}
	words := (len(p.keys) + 63) / 64
	p.rows = len(rows)
	p.masks = make([][]uint64, len(rows))
	for i, a := range projs {
		m := make([]uint64, words)
		for _, q := range a {
			j := idx[q]
			m[j/64] |= uint64(1) << (j % 64)
		}
		p.masks[i] = m
	}
	return p, nil
}
func w83MaskCount(m []uint64) int {
	n := 0
	for _, x := range m {
		n += bits.OnesCount64(x)
	}
	return n
}
func w83UnionMasks(masks [][]uint64, ids []int, words int) []uint64 {
	out := make([]uint64, words)
	for _, j := range ids {
		for k, v := range masks[j] {
			out[k] |= v
		}
	}
	return out
}
func w83MinimumCover(ctx context.Context, masks [][]uint64, universe int) ([]int, error) {
	if universe == 0 {
		return []int{}, nil
	}
	visits := 0
	limit := false
	var best []int
	for k := 1; k <= len(masks); k++ {
		w83Combs(len(masks), k, func(ids []int) bool {
			if ctx.Err() != nil {
				return true
			}
			visits++
			if visits > 500000 {
				limit = true
				return true
			}
			if w83MaskCount(w83UnionMasks(masks, ids, (universe+63)/64)) == universe {
				best = append([]int{}, ids...)
				return true
			}
			return false
		})
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if limit {
			return nil, al.Reject(al.Limit)
		}
		if best != nil {
			return best, nil
		}
	}
	return nil, al.Reject(al.Invalid)
}
func w83Coverage(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w83ProblemLoad(ctx, in, 128)
	if e != nil {
		return nil, e
	}
	ids, e := w83Selection(in["selected"], p.rows)
	if e != nil {
		return nil, e
	}
	m := w83UnionMasks(p.masks, ids, (len(p.keys)+63)/64)
	out := []any{}
	for i, k := range p.keys {
		if m[i/64]&(uint64(1)<<(i%64)) == 0 {
			out = append(out, al.Inputs{"factors": w83IDs(k.factors[:k.strength]), "levels": w83IDs(k.levels[:k.strength])})
		}
	}
	return al.Inputs{"complete": len(out) == 0, "feasible_interactions": int64(len(p.keys)), "covered_interactions": int64(w83MaskCount(m)), "missing": out}, nil
}
func w83MinCover(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w83ProblemLoad(ctx, in, 24)
	if e != nil {
		return nil, e
	}
	ids, e := w83MinimumCover(ctx, p.masks, len(p.keys))
	if e != nil {
		return nil, e
	}
	return al.Inputs{"selected": w83IDs(ids), "test_count": int64(len(ids)), "feasible_interactions": int64(len(p.keys))}, nil
}
func w83BoolTable(in al.Inputs, cap int) (int, []bool, error) {
	n, N := in["variable_count"].(int64)
	if !N || n < 1 || n > int64(cap) {
		return 0, nil, al.Reject(al.Invalid)
	}
	a, e := w83A(in["outputs"], 1<<n)
	if e != nil {
		return 0, nil, e
	}
	if len(a) != 1<<n {
		return 0, nil, al.Reject(al.Invalid)
	}
	o := []bool{}
	for _, v := range a {
		b, ok := v.(bool)
		if !ok {
			return 0, nil, al.Reject(al.Invalid)
		}
		o = append(o, b)
	}
	return int(n), o, nil
}
func w83Pairs(n int, table []bool, ids []int) ([]any, []any) {
	seen := map[int]bool{}
	for _, i := range ids {
		seen[i] = true
	}
	out, missing := []any{}, []any{}
	for k := 0; k < n; k++ {
		bit := 1 << k
		found := false
		for _, i := range ids {
			j := i | bit
			if i&bit == 0 && seen[j] && table[i] != table[j] {
				out = append(out, al.Inputs{"variable": int64(k), "low": int64(i), "high": int64(j)})
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, int64(k))
		}
	}
	return out, missing
}
func w83MCDC(ctx context.Context, in al.Inputs) (any, error) {
	n, table, e := w83BoolTable(in, 8)
	if e != nil {
		return nil, e
	}
	ids, e := w83Selection(in["selected"], len(table))
	if e != nil {
		return nil, e
	}
	p, m := w83Pairs(n, table, ids)
	return al.Inputs{"complete": len(m) == 0, "pairs": p, "missing_variables": m}, nil
}
func w83MinMCDC(ctx context.Context, in al.Inputs) (any, error) {
	n, table, e := w83BoolTable(in, 4)
	if e != nil {
		return nil, e
	}
	all := make([]int, len(table))
	for i := range all {
		all[i] = i
	}
	_, missing := w83Pairs(n, table, all)
	if len(missing) > 0 {
		return al.Inputs{"feasible": false, "selected": []any{}, "pairs": []any{}, "missing_variables": missing}, nil
	}
	var best []int
	for k := 1; k <= len(table); k++ {
		w83Combs(len(table), k, func(ids []int) bool {
			if ctx.Err() != nil {
				return true
			}
			_, m := w83Pairs(n, table, ids)
			if len(m) == 0 {
				best = append([]int{}, ids...)
				return true
			}
			return false
		})
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if best != nil {
			break
		}
	}
	p, _ := w83Pairs(n, table, best)
	return al.Inputs{"feasible": true, "selected": w83IDs(best), "pairs": p, "missing_variables": []any{}}, nil
}

type w83Machine struct {
	start, n, a int
	next        [][]int
	out         [][]int64
}

func w83MachineLoad(v any) (w83Machine, error) {
	m := w83Machine{}
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 3 {
		return m, al.Reject(al.Invalid)
	}
	a, e := w83A(r["transitions"], 16)
	if e != nil {
		return m, e
	}
	b, e := w83A(r["outputs"], 16)
	if e != nil {
		return m, e
	}
	if len(a) == 0 || len(a) != len(b) {
		return m, al.Reject(al.Invalid)
	}
	m.n = len(a)
	s, S := w83Ord(r["start"], m.n)
	if !S {
		return m, al.Reject(al.Invalid)
	}
	m.start = s
	for i, x := range a {
		row, e := w83A(x, 8)
		if e != nil {
			return m, e
		}
		out, e := w83A(b[i], 8)
		if e != nil {
			return m, e
		}
		if len(row) == 0 || len(row) != len(out) || i > 0 && len(row) != m.a {
			return m, al.Reject(al.Invalid)
		}
		m.a = len(row)
		rr := []int{}
		oo := []int64{}
		for j, v := range row {
			k, K := w83Ord(v, m.n)
			z, Z := out[j].(int64)
			if !K || !Z {
				return m, al.Reject(al.Invalid)
			}
			rr = append(rr, k)
			oo = append(oo, z)
		}
		m.next = append(m.next, rr)
		m.out = append(m.out, oo)
	}
	return m, nil
}
func w83Word(v any, m w83Machine, cap int) ([]int, error) {
	a, e := w83A(v, cap)
	if e != nil {
		return nil, e
	}
	o := []int{}
	for _, x := range a {
		i, I := w83Ord(x, m.a)
		if !I {
			return nil, al.Reject(al.Invalid)
		}
		o = append(o, i)
	}
	return o, nil
}
func w83Run(m w83Machine, s int, w []int) ([]int64, int, []int) {
	o := []int64{}
	edges := []int{}
	for _, a := range w {
		o = append(o, m.out[s][a])
		edges = append(edges, s*m.a+a)
		s = m.next[s][a]
	}
	return o, s, edges
}
func w83Trace(ctx context.Context, in al.Inputs) (any, error) {
	m, e := w83MachineLoad(in["machine"])
	if e != nil {
		return nil, e
	}
	w, e := w83Word(in["word"], m, 256)
	if e != nil {
		return nil, e
	}
	a, e := w83A(in["observed"], 256)
	if e != nil {
		return nil, e
	}
	if len(a) != len(w) {
		return nil, al.Reject(al.Invalid)
	}
	expected, end, edges := w83Run(m, m.start, w)
	bad := []any{}
	for i, x := range a {
		v, V := x.(int64)
		if !V {
			return nil, al.Reject(al.Invalid)
		}
		if v != expected[i] {
			bad = append(bad, al.Inputs{"position": int64(i), "expected": expected[i], "observed": v})
		}
	}
	return al.Inputs{"conforms": len(bad) == 0, "expected": w83Int64s(expected), "end_state": int64(end), "transitions": w83IDs(edges), "mismatches": bad}, nil
}

type w83Pair struct{ a, b int }
type w83Path struct {
	p    w83Pair
	word []int
}

func w83Different(ctx context.Context, a, b w83Machine, x, y int) ([]int, bool, error) {
	start := w83Pair{x, y}
	seen := map[w83Pair]bool{start: true}
	q := []w83Path{{start, []int{}}}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, false, al.Reject(al.Canceled)
		}
		p := q[i]
		for s := 0; s < a.a; s++ {
			w := append(append([]int{}, p.word...), s)
			if a.out[p.p.a][s] != b.out[p.p.b][s] {
				return w, true, nil
			}
			n := w83Pair{a.next[p.p.a][s], b.next[p.p.b][s]}
			if !seen[n] {
				seen[n] = true
				q = append(q, w83Path{n, w})
			}
		}
	}
	return []int{}, false, nil
}
func w83Distinguish(ctx context.Context, in al.Inputs) (any, error) {
	m, e := w83MachineLoad(in["machine"])
	if e != nil {
		return nil, e
	}
	a, A := w83Ord(in["left"], m.n)
	b, B := w83Ord(in["right"], m.n)
	if !A || !B {
		return nil, al.Reject(al.Invalid)
	}
	w, ok, e := w83Different(ctx, m, m, a, b)
	if e != nil {
		return nil, e
	}
	x, _, _ := w83Run(m, a, w)
	y, _, _ := w83Run(m, b, w)
	return al.Inputs{"distinguishable": ok, "word": w83IDs(w), "left_outputs": w83Int64s(x), "right_outputs": w83Int64s(y)}, nil
}
func w83Compare(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w83MachineLoad(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := w83MachineLoad(in["right"])
	if e != nil {
		return nil, e
	}
	if a.a != b.a {
		return nil, al.Reject(al.Invalid)
	}
	w, ok, e := w83Different(ctx, a, b, a.start, b.start)
	if e != nil {
		return nil, e
	}
	x, _, _ := w83Run(a, a.start, w)
	y, _, _ := w83Run(b, b.start, w)
	return al.Inputs{"equivalent": !ok, "word": w83IDs(w), "left_outputs": w83Int64s(x), "right_outputs": w83Int64s(y)}, nil
}
func w83WordLess(a, b []int) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	for i, v := range a {
		if v != b[i] {
			return v < b[i]
		}
	}
	return false
}
func w83Characterize(ctx context.Context, in al.Inputs) (any, error) {
	m, e := w83MachineLoad(in["machine"])
	if e != nil {
		return nil, e
	}
	words := [][]int{}
	same := []any{}
	for a := 0; a < m.n; a++ {
		for b := a + 1; b < m.n; b++ {
			w, ok, e := w83Different(ctx, m, m, a, b)
			if e != nil {
				return nil, e
			}
			if !ok {
				same = append(same, w83IDs([]int{a, b}))
				continue
			}
			duplicate := false
			for _, v := range words {
				if !w83WordLess(v, w) && !w83WordLess(w, v) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				words = append(words, w)
			}
		}
	}
	sort.Slice(words, func(i, j int) bool { return w83WordLess(words[i], words[j]) })
	out := []any{}
	for _, w := range words {
		out = append(out, w83IDs(w))
	}
	return al.Inputs{"words": out, "indistinguishable_pairs": same}, nil
}
func w83TransitionCover(ctx context.Context, in al.Inputs) (any, error) {
	m, e := w83MachineLoad(in["machine"])
	if e != nil {
		return nil, e
	}
	if m.n*m.a > 16 {
		return nil, al.Reject(al.Limit)
	}
	reach := map[int]bool{m.start: true}
	todo := []int{m.start}
	var required uint32
	for i := 0; i < len(todo); i++ {
		s := todo[i]
		for a, n := range m.next[s] {
			required |= uint32(1) << (s*m.a + a)
			if !reach[n] {
				reach[n] = true
				todo = append(todo, n)
			}
		}
	}
	type state struct {
		s    int
		mask uint32
	}
	type entry struct {
		x           state
		prev, input int
	}
	start := state{m.start, 0}
	seen := map[state]bool{start: true}
	q := []entry{{start, -1, -1}}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := q[i]
		if p.x.mask == required {
			w := []int{}
			for j := i; q[j].prev >= 0; j = q[j].prev {
				w = append(w, q[j].input)
			}
			for a, b := 0, len(w)-1; a < b; a, b = a+1, b-1 {
				w[a], w[b] = w[b], w[a]
			}
			_, end, edges := w83Run(m, m.start, w)
			return al.Inputs{"feasible": true, "word": w83IDs(w), "transitions": w83IDs(edges), "end_state": int64(end), "required_count": int64(bits.OnesCount32(required))}, nil
		}
		for a, n := range m.next[p.x.s] {
			x := state{n, p.x.mask | uint32(1)<<(p.x.s*m.a+a)}
			if !seen[x] {
				if len(q) >= 200000 {
					return nil, al.Reject(al.Limit)
				}
				seen[x] = true
				q = append(q, entry{x, i, a})
			}
		}
	}
	return al.Inputs{"feasible": false, "word": []any{}, "transitions": []any{}, "end_state": nil, "required_count": int64(bits.OnesCount32(required))}, nil
}
func w83PairSuite(ctx context.Context, in al.Inputs) (any, error) {
	m, e := w83MachineLoad(in["machine"])
	if e != nil {
		return nil, e
	}
	a, e := w83A(in["words"], 20)
	if e != nil {
		return nil, e
	}
	type pair [2]int
	keys := map[pair]int{}
	ps := [][]pair{}
	for _, x := range a {
		w, e := w83Word(x, m, 128)
		if e != nil {
			return nil, e
		}
		_, _, edges := w83Run(m, m.start, w)
		p := []pair{}
		for i := 1; i < len(edges); i++ {
			k := pair{edges[i-1], edges[i]}
			if _, ok := keys[k]; !ok {
				keys[k] = len(keys)
			}
			p = append(p, k)
		}
		ps = append(ps, p)
	}
	masks := make([][]uint64, len(ps))
	for i, p := range ps {
		v := make([]uint64, (len(keys)+63)/64)
		for _, k := range p {
			j := keys[k]
			v[j/64] |= uint64(1) << (j % 64)
		}
		masks[i] = v
	}
	ids, e := w83MinimumCover(ctx, masks, len(keys))
	if e != nil {
		return nil, e
	}
	return al.Inputs{"selected": w83IDs(ids), "test_count": int64(len(ids)), "observed_transition_pairs": int64(len(keys))}, nil
}
func w83Shrink(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w83MachineLoad(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := w83MachineLoad(in["right"])
	if e != nil {
		return nil, e
	}
	if a.a != b.a {
		return nil, al.Reject(al.Invalid)
	}
	w, e := w83Word(in["word"], a, 16)
	if e != nil {
		return nil, e
	}
	mismatch := func(w []int) bool {
		x, _, _ := w83Run(a, a.start, w)
		y, _, _ := w83Run(b, b.start, w)
		return len(w) > 0 && x[len(w)-1] != y[len(w)-1]
	}
	if !mismatch(w) {
		return nil, al.Reject(al.Invalid)
	}
	var best, word []int
	for k := 1; k <= len(w); k++ {
		w83Combs(len(w), k, func(ids []int) bool {
			if ctx.Err() != nil {
				return true
			}
			s := []int{}
			for _, i := range ids {
				s = append(s, w[i])
			}
			if mismatch(s) {
				best = append([]int{}, ids...)
				word = s
				return true
			}
			return false
		})
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if best != nil {
			break
		}
	}
	x, _, _ := w83Run(a, a.start, word)
	y, _, _ := w83Run(b, b.start, word)
	return al.Inputs{"shrunk": len(word) < len(w), "selected": w83IDs(best), "word": w83IDs(word), "left_outputs": w83Int64s(x), "right_outputs": w83Int64s(y)}, nil
}
