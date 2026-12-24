package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

func registerRelationalWave124(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"schema.reduce_gyo_hypergraph_acyclicity", al.Ports{"edges": al.Array}, d124GYO},
		{"records.reduce_acyclic_join_tree_semijoins_int", al.Ports{"relations": al.Array, "parents": al.Array}, d124Semijoin},
		{"optimization.minimum_weighted_fractional_edge_cover_int", al.Ports{"edges": al.Array, "costs": al.Array}, d124Cover},
		{"storage.estimate_exact_equijoin_frequency_cardinality_int", al.Ports{"left": al.Records, "right": al.Records}, d124Hist},
		{"storage.model_merge_join_duplicate_buffer_cost_int", al.Ports{"left": al.Records, "right": al.Records, "memory_rows": al.Int}, d124Merge},
		{"storage.model_hash_partition_join_spill_int", al.Ports{"partitions": al.Records, "memory_rows": al.Int}, d124Hash},
		{"sql.audit_declared_composite_index_prefix", al.Ports{"index_fields": al.Array, "predicates": al.Records, "projected": al.Array}, d124Index},
		{"optimization.minimum_budgeted_workload_index_cost_int", al.Ports{"sizes": al.Array, "baseline": al.Array, "costs": al.Array, "budget": al.Int}, d124Portfolio},
		{"sql.evaluate_saved_three_valued_predicate", al.Ports{"rows": al.Records, "predicate": al.Object}, d124Predicate},
		{"sql.compare_null_aware_anti_join_predicates_int", al.Ports{"left": al.Array, "right": al.Array}, d124Anti},
		{"records.enumerate_minimal_positive_join_provenance_int", al.Ports{"relations": al.Array, "projected": al.Array}, d124Provenance},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func d124Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func d124Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func d124N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func d124Array(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func d124Ints(v any, min, max int, lo, hi int64) ([]int64, error) {
	a, e := d124Array(v, min, max)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		o[i], e = d124N(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func d124Row(v any, keys ...string) (al.Inputs, error) {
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
func d124ID(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 64 {
		return "", al.Reject(al.Limit)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_.:-", rune(c))) {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func d124IDs(v any, min, max int) ([]string, error) {
	a, e := d124Array(v, min, max)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	out := []string{}
	for _, x := range a {
		s, e := d124ID(x)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}
func d124Set(a []string) map[string]bool {
	o := map[string]bool{}
	for _, s := range a {
		o[s] = true
	}
	return o
}
func d124Keys(a map[string]bool) []string {
	o := []string{}
	for s := range a {
		o = append(o, s)
	}
	sort.Strings(o)
	return o
}
func d124Strings(a []string) []any {
	o := []any{}
	for _, s := range a {
		o = append(o, s)
	}
	return o
}
func d124Subset(a, b map[string]bool) bool {
	for s := range a {
		if !b[s] {
			return false
		}
	}
	return true
}
func d124Edges(v any, max int) ([]map[string]bool, error) {
	a, e := d124Array(v, 1, max)
	if e != nil {
		return nil, e
	}
	o := []map[string]bool{}
	for _, x := range a {
		s, e := d124IDs(x, 1, 8)
		if e != nil {
			return nil, e
		}
		o = append(o, d124Set(s))
	}
	return o, nil
}
func d124GYO(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 1); e != nil {
		return nil, e
	}
	edges, e := d124Edges(in["edges"], 32)
	if e != nil {
		return nil, e
	}
	live := make([]bool, len(edges))
	for i := range live {
		live[i] = true
	}
	steps := []any{}
	for {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		changed := false
		// Remove a contained edge first, deterministic index order, including empty containment.
		for i, a := range edges {
			if !live[i] {
				continue
			}
			for j, b := range edges {
				if i != j && live[j] && d124Subset(a, b) {
					live[i] = false
					steps = append(steps, al.Inputs{"kind": "edge", "edge": int64(i), "contained_in": int64(j)})
					changed = true
					break
				}
			}
			if changed {
				break
			}
		}
		if changed {
			continue
		}
		counts := map[string]int{}
		for i, a := range edges {
			if live[i] {
				for s := range a {
					counts[s]++
				}
			}
		}
		single := []string{}
		for s, n := range counts {
			if n == 1 {
				single = append(single, s)
			}
		}
		sort.Strings(single)
		if len(single) > 0 {
			s := single[0]
			for i, a := range edges {
				if live[i] && a[s] {
					delete(a, s)
					steps = append(steps, al.Inputs{"kind": "vertex", "edge": int64(i), "field": s})
					break
				}
			}
			continue
		}
		for i, a := range edges {
			if live[i] && len(a) == 0 {
				live[i] = false
				steps = append(steps, al.Inputs{"kind": "empty", "edge": int64(i)})
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	remain := []any{}
	for i, a := range edges {
		if live[i] {
			remain = append(remain, al.Inputs{"edge": int64(i), "fields": d124Strings(d124Keys(a))})
		}
	}
	return al.Inputs{"acyclic": len(remain) == 0, "steps": steps, "remaining": remain}, nil
}

type d124Relation struct {
	fields []string
	rows   [][]int64
}

func d124Relations(v any, maxRelations, maxRows int) ([]d124Relation, error) {
	a, e := d124Array(v, 1, maxRelations)
	if e != nil {
		return nil, e
	}
	out := []d124Relation{}
	for _, x := range a {
		m, e := d124Row(x, "fields", "rows")
		if e != nil {
			return nil, e
		}
		f, e := d124IDs(m["fields"], 1, 8)
		if e != nil {
			return nil, e
		}
		raw, e := d124Array(m["rows"], 0, maxRows)
		if e != nil {
			return nil, e
		}
		rows := [][]int64{}
		for _, y := range raw {
			r, e := d124Ints(y, len(f), len(f), -1000000000000000, 1000000000000000)
			if e != nil {
				return nil, e
			}
			rows = append(rows, r)
		}
		out = append(out, d124Relation{f, rows})
	}
	return out, nil
}
func d124Semijoin(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 2); e != nil {
		return nil, e
	}
	r, e := d124Relations(in["relations"], 16, 128)
	if e != nil {
		return nil, e
	}
	p, e := d124Ints(in["parents"], len(r), len(r), -1, int64(len(r)-1))
	if e != nil {
		return nil, e
	}
	root := -1
	children := make([][]int, len(r))
	for i, j := range p {
		if j == -1 {
			if root != -1 {
				return d124Err(al.Invalid)
			}
			root = i
		} else {
			if j == int64(i) {
				return d124Err(al.Invalid)
			}
			children[j] = append(children[j], i)
		}
	}
	if root < 0 {
		return d124Err(al.Invalid)
	}
	order := []int{root}
	for i := 0; i < len(order); i++ {
		order = append(order, children[order[i]]...)
		if len(order) > len(r) {
			return d124Err(al.Invalid)
		}
	}
	if len(order) != len(r) {
		return d124Err(al.Invalid)
	}
	fields := map[string]bool{}
	sets := []map[string]bool{}
	for _, a := range r {
		b := d124Set(a.fields)
		sets = append(sets, b)
		for s := range b {
			fields[s] = true
		}
	}
	for s := range fields {
		n, edges := 0, 0
		for i, b := range sets {
			if b[s] {
				n++
				if p[i] >= 0 && sets[p[i]][s] {
					edges++
				}
			}
		}
		if edges != n-1 {
			return d124Err(al.Invalid)
		}
	}
	active := make([][]int, len(r))
	for i, a := range r {
		for j := range a.rows {
			active[i] = append(active[i], j)
		}
	}
	reduce := func(a, b int) {
		out := []int{}
		pairs := [][2]int{}
		for i, s := range r[a].fields {
			for j, t := range r[b].fields {
				if s == t {
					pairs = append(pairs, [2]int{i, j})
				}
			}
		}
		for _, i := range active[a] {
			for _, j := range active[b] {
				ok := true
				for _, q := range pairs {
					if r[a].rows[i][q[0]] != r[b].rows[j][q[1]] {
						ok = false
						break
					}
				}
				if ok {
					out = append(out, i)
					break
				}
			}
		}
		active[a] = out
	}
	for i := len(order) - 1; i > 0; i-- {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		v := order[i]
		reduce(int(p[v]), v)
	}
	for _, v := range order[1:] {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		reduce(v, int(p[v]))
	}
	rows := []any{}
	empty := false
	for i, a := range active {
		ids := []any{}
		for _, j := range a {
			ids = append(ids, int64(j))
		}
		if len(a) == 0 {
			empty = true
		}
		rows = append(rows, al.Inputs{"relation": int64(i), "ordinals": ids})
	}
	return al.Inputs{"relations": rows, "join_empty": empty}, nil
}
func d124R(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func d124Cover(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 2); e != nil {
		return nil, e
	}
	edges, e := d124Edges(in["edges"], 5)
	if e != nil {
		return nil, e
	}
	cost, e := d124Ints(in["costs"], len(edges), len(edges), 1, 1000000)
	if e != nil {
		return nil, e
	}
	all := map[string]bool{}
	for _, a := range edges {
		for s := range a {
			all[s] = true
		}
	}
	if len(all) > 8 {
		return d124Err(al.Limit)
	}
	fields := d124Keys(all)
	n := len(edges)
	constraints := [][]int64{}
	rhs := []int64{}
	for _, s := range fields {
		row := make([]int64, n)
		for j, a := range edges {
			if a[s] {
				row[j] = 1
			}
		}
		constraints = append(constraints, row)
		rhs = append(rhs, 1)
	}
	for j := 0; j < n; j++ {
		row := make([]int64, n)
		row[j] = 1
		constraints = append(constraints, row)
		rhs = append(rhs, 0)
		constraints = append(constraints, append([]int64{}, row...))
		rhs = append(rhs, 1)
	}
	var best []*big.Rat
	var score *big.Rat
	var walk func(int, []int) error
	walk = func(start int, ids []int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(ids) == n {
			a := [][]*big.Rat{}
			b := []*big.Rat{}
			for _, i := range ids {
				row := []*big.Rat{}
				for _, v := range constraints[i] {
					row = append(row, d124R(v))
				}
				a = append(a, row)
				b = append(b, d124R(rhs[i]))
			}
			x, e := t68Solve(ctx, a, b)
			if e != nil {
				if al.CodeOf(e) == al.Invalid {
					return nil
				}
				return e
			}
			for _, v := range x {
				if v.Sign() < 0 || v.Cmp(d124R(1)) > 0 {
					return nil
				}
			}
			for i := range fields {
				z := d124R(0)
				for j, v := range constraints[i] {
					if v != 0 {
						z.Add(z, x[j])
					}
				}
				if z.Cmp(d124R(1)) < 0 {
					return nil
				}
			}
			z := d124R(0)
			for j, v := range x {
				z.Add(z, new(big.Rat).Mul(v, d124R(cost[j])))
			}
			better := best == nil || z.Cmp(score) < 0
			if !better && z.Cmp(score) == 0 {
				for j, v := range x {
					if c := v.Cmp(best[j]); c != 0 {
						better = c < 0
						break
					}
				}
			}
			if better {
				best, score = x, z
			}
			return nil
		}
		for j := start; j <= len(constraints)-(n-len(ids)); j++ {
			if e := walk(j+1, append(ids, j)); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(0, nil); e != nil {
		return nil, e
	}
	if best == nil {
		return d124Err(al.Invalid)
	}
	w, coverage := []any{}, []any{}
	for _, x := range best {
		w = append(w, x.RatString())
	}
	for _, s := range fields {
		z := d124R(0)
		for j, a := range edges {
			if a[s] {
				z.Add(z, best[j])
			}
		}
		coverage = append(coverage, al.Inputs{"field": s, "coverage": z.RatString()})
	}
	return al.Inputs{"weights": w, "cost": score.RatString(), "coverage": coverage}, nil
}

type d124HistData struct {
	counts      map[int64]int64
	null, total int64
}

func d124Histogram(v any) (d124HistData, error) {
	o := d124HistData{counts: map[int64]int64{}}
	a, e := d124Array(v, 0, 128)
	if e != nil {
		return o, e
	}
	seenNull := false
	for _, x := range a {
		m, e := d124Row(x, "key", "count")
		if e != nil {
			return o, e
		}
		c, e := d124N(m["count"], 1, 1000000000000)
		if e != nil {
			return o, e
		}
		o.total += c
		if m["key"] == nil {
			if seenNull {
				return o, al.Reject(al.Invalid)
			}
			seenNull = true
			o.null = c
			continue
		}
		k, e := d124N(m["key"], -1000000000000000, 1000000000000000)
		if e != nil {
			return o, e
		}
		if _, ok := o.counts[k]; ok {
			return o, al.Reject(al.Invalid)
		}
		o.counts[k] = c
	}
	return o, nil
}
func d124Mul(a, b int64) *big.Int { return new(big.Int).Mul(big.NewInt(a), big.NewInt(b)) }
func d124Hist(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 2); e != nil {
		return nil, e
	}
	l, e := d124Histogram(in["left"])
	if e != nil {
		return nil, e
	}
	r, e := d124Histogram(in["right"])
	if e != nil {
		return nil, e
	}
	z := new(big.Int)
	var ml, mr int64
	for k, a := range l.counts {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		if b, ok := r.counts[k]; ok {
			z.Add(z, d124Mul(a, b))
			ml += a
			mr += b
		}
	}
	return al.Inputs{"inner_rows": z.String(), "matched_left": ml, "matched_right": mr, "unmatched_left": l.total - ml, "unmatched_right": r.total - mr}, nil
}
func d124Merge(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 3); e != nil {
		return nil, e
	}
	l, e := d124Histogram(in["left"])
	if e != nil {
		return nil, e
	}
	r, e := d124Histogram(in["right"])
	if e != nil {
		return nil, e
	}
	mem, e := d124N(in["memory_rows"], 0, 1000000000000)
	if e != nil {
		return nil, e
	}
	keys := []int64{}
	for k := range l.counts {
		if r.counts[k] > 0 {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	rows := []any{}
	writes := int64(0)
	reads := new(big.Int)
	for _, k := range keys {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		a, b := l.counts[k], r.counts[k]
		side := "left"
		small, large := a, b
		if b < a {
			side = "right"
			small, large = b, a
		}
		spill := max(int64(0), small-mem)
		rd := d124Mul(spill, large)
		writes += spill
		reads.Add(reads, rd)
		rows = append(rows, al.Inputs{"key": k, "buffer_side": side, "buffer_rows": small, "spill_writes": spill, "spill_reads": rd.String()})
	}
	return al.Inputs{"groups": rows, "spill_writes": writes, "spill_reads": reads.String()}, nil
}
func d124Hash(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := d124Array(in["partitions"], 0, 128)
	if e != nil {
		return nil, e
	}
	mem, e := d124N(in["memory_rows"], 0, 1000000000000)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	var io int64
	for i, x := range a {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		m, e := d124Row(x, "left", "right")
		if e != nil {
			return nil, e
		}
		l, e := d124N(m["left"], 0, 1000000000000)
		if e != nil {
			return nil, e
		}
		r, e := d124N(m["right"], 0, 1000000000000)
		if e != nil {
			return nil, e
		}
		side := "left"
		if r < l {
			side = "right"
		}
		s := "resident"
		cost := int64(0)
		if l == 0 || r == 0 {
			s = "empty"
			side = "none"
		} else if min(l, r) > mem {
			s = "needs_repartition"
			cost = 2 * (l + r)
			io += cost
		}
		rows = append(rows, al.Inputs{"partition": int64(i), "build_side": side, "status": s, "modeled_extra_io_rows": cost})
	}
	return al.Inputs{"partitions": rows, "modeled_extra_io_rows": io}, nil
}
func d124Index(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 3); e != nil {
		return nil, e
	}
	fields, e := d124IDs(in["index_fields"], 1, 16)
	if e != nil {
		return nil, e
	}
	proj, e := d124IDs(in["projected"], 0, 64)
	if e != nil {
		return nil, e
	}
	raw, e := d124Array(in["predicates"], 0, 64)
	if e != nil {
		return nil, e
	}
	type pred struct{ field, op string }
	p := []pred{}
	by := map[string]int{}
	for i, x := range raw {
		m, e := d124Row(x, "field", "op")
		if e != nil {
			return nil, e
		}
		s, e := d124ID(m["field"])
		if e != nil {
			return nil, e
		}
		k, e := d124ID(m["op"])
		if e != nil {
			return nil, e
		}
		if k != "eq" && k != "range" {
			return d124Err(al.Invalid)
		}
		if _, ok := by[s]; ok {
			return d124Err(al.Invalid)
		}
		by[s] = i
		p = append(p, pred{s, k})
	}
	used := map[int]bool{}
	prefix := []any{}
	for _, s := range fields {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		i, ok := by[s]
		if !ok {
			break
		}
		used[i] = true
		prefix = append(prefix, int64(i))
		if p[i].op == "range" {
			break
		}
	}
	residual := []any{}
	fs := d124Set(fields)
	covered := true
	for i, q := range p {
		if !used[i] {
			residual = append(residual, int64(i))
		}
		covered = covered && fs[q.field]
	}
	for _, s := range proj {
		covered = covered && fs[s]
	}
	return al.Inputs{"prefix_predicates": prefix, "residual_predicates": residual, "covering": covered, "seek_prefix_length": int64(len(prefix))}, nil
}
func d124Portfolio(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 4); e != nil {
		return nil, e
	}
	sizes, e := d124Ints(in["sizes"], 0, 16, 0, 1000000000)
	if e != nil {
		return nil, e
	}
	baseline, e := d124Ints(in["baseline"], 1, 64, 0, 1000000000000)
	if e != nil {
		return nil, e
	}
	a, e := d124Array(in["costs"], len(baseline), len(baseline))
	if e != nil {
		return nil, e
	}
	cost := [][]int64{}
	for _, x := range a {
		v, e := d124Ints(x, len(sizes), len(sizes), 0, 1000000000000)
		if e != nil {
			return nil, e
		}
		cost = append(cost, v)
	}
	budget, e := d124N(in["budget"], 0, 16000000000)
	if e != nil {
		return nil, e
	}
	var best, bytesUsed int64
	var chosen int
	best = -1
	for mask := 0; mask < 1<<len(sizes); mask++ {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		var bytes, c int64
		for j, v := range sizes {
			if mask&(1<<j) != 0 {
				bytes += v
			}
		}
		if bytes > budget {
			continue
		}
		for i, b := range baseline {
			v := b
			for j, w := range cost[i] {
				if mask&(1<<j) != 0 {
					v = min(v, w)
				}
			}
			c += v
		}
		if best < 0 || c < best || c == best && bytes < bytesUsed {
			best, bytesUsed, chosen = c, bytes, mask
		}
	}
	ids, qs := []any{}, []any{}
	var base int64
	for j := range sizes {
		if chosen&(1<<j) != 0 {
			ids = append(ids, int64(j))
		}
	}
	for i, b := range baseline {
		base += b
		v := b
		for j, w := range cost[i] {
			if chosen&(1<<j) != 0 {
				v = min(v, w)
			}
		}
		qs = append(qs, v)
	}
	return al.Inputs{"selected": ids, "bytes": bytesUsed, "cost": best, "savings": base - best, "query_costs": qs}, nil
}

type d124Operand struct {
	field string
	value any
}
type d124Expr struct {
	op          string
	args        []*d124Expr
	left, right d124Operand
}

func d124Scalar(v any) bool {
	switch x := v.(type) {
	case nil, int64, bool:
		return true
	case string:
		return len(x) <= 256
	default:
		return false
	}
}
func d124Op(v any) (d124Operand, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 1 {
		return d124Operand{}, al.Reject(al.Invalid)
	}
	if x, ok := m["field"]; ok {
		s, e := d124ID(x)
		return d124Operand{field: s}, e
	}
	if x, ok := m["value"]; ok && d124Scalar(x) {
		return d124Operand{value: x}, nil
	}
	return d124Operand{}, al.Reject(al.Invalid)
}
func d124Parse(v any, depth int, count *int) (*d124Expr, error) {
	*count++
	if depth > 8 || *count > 64 {
		return nil, al.Reject(al.Limit)
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	op, e := d124ID(m["op"])
	if e != nil {
		return nil, e
	}
	z := &d124Expr{op: op}
	switch op {
	case "and", "or":
		if _, e := d124Row(m, "op", "args"); e != nil {
			return nil, e
		}
		a, e := d124Array(m["args"], 1, 8)
		if e != nil {
			return nil, e
		}
		for _, x := range a {
			p, e := d124Parse(x, depth+1, count)
			if e != nil {
				return nil, e
			}
			z.args = append(z.args, p)
		}
	case "not":
		if _, e := d124Row(m, "op", "arg"); e != nil {
			return nil, e
		}
		p, e := d124Parse(m["arg"], depth+1, count)
		if e != nil {
			return nil, e
		}
		z.args = []*d124Expr{p}
	case "is_null", "is_not_null":
		if _, e := d124Row(m, "op", "arg"); e != nil {
			return nil, e
		}
		z.left, e = d124Op(m["arg"])
		if e != nil {
			return nil, e
		}
	case "eq", "ne", "lt", "le", "gt", "ge":
		if _, e := d124Row(m, "op", "left", "right"); e != nil {
			return nil, e
		}
		z.left, e = d124Op(m["left"])
		if e != nil {
			return nil, e
		}
		z.right, e = d124Op(m["right"])
		if e != nil {
			return nil, e
		}
	default:
		return nil, al.Reject(al.Invalid)
	}
	return z, nil
}
func d124Value(o d124Operand, m al.Inputs) (any, error) {
	if o.field == "" {
		return o.value, nil
	}
	v, ok := m[o.field]
	if !ok || !d124Scalar(v) {
		return nil, al.Reject(al.Invalid)
	}
	return v, nil
}

// -1 unknown, 0 false, 1 true. Evaluate every referenced operand (no short circuit).
func d124Eval(z *d124Expr, m al.Inputs) (int, error) {
	switch z.op {
	case "and", "or":
		ans := 1
		if z.op == "or" {
			ans = 0
		}
		for _, a := range z.args {
			x, e := d124Eval(a, m)
			if e != nil {
				return 0, e
			}
			if z.op == "and" {
				if x == 0 || ans == 0 {
					ans = 0
				} else if x < 0 || ans < 0 {
					ans = -1
				}
			} else {
				if x == 1 || ans == 1 {
					ans = 1
				} else if x < 0 || ans < 0 {
					ans = -1
				}
			}
		}
		return ans, nil
	case "not":
		x, e := d124Eval(z.args[0], m)
		if e != nil || x < 0 {
			return x, e
		}
		return 1 - x, nil
	}
	a, e := d124Value(z.left, m)
	if e != nil {
		return 0, e
	}
	if z.op == "is_null" || z.op == "is_not_null" {
		if (a == nil) == (z.op == "is_null") {
			return 1, nil
		}
		return 0, nil
	}
	b, e := d124Value(z.right, m)
	if e != nil {
		return 0, e
	}
	if a == nil || b == nil {
		return -1, nil
	}
	cmp := 0
	switch x := a.(type) {
	case int64:
		y, ok := b.(int64)
		if !ok {
			return 0, al.Reject(al.Invalid)
		}
		if x < y {
			cmp = -1
		} else if x > y {
			cmp = 1
		}
	case string:
		y, ok := b.(string)
		if !ok {
			return 0, al.Reject(al.Invalid)
		}
		cmp = strings.Compare(x, y)
	case bool:
		y, ok := b.(bool)
		if !ok || z.op != "eq" && z.op != "ne" {
			return 0, al.Reject(al.Invalid)
		}
		if x != y {
			cmp = 1
		}
	default:
		return 0, al.Reject(al.Invalid)
	}
	ok := z.op == "eq" && cmp == 0 || z.op == "ne" && cmp != 0 || z.op == "lt" && cmp < 0 || z.op == "le" && cmp <= 0 || z.op == "gt" && cmp > 0 || z.op == "ge" && cmp >= 0
	if ok {
		return 1, nil
	}
	return 0, nil
}
func d124Predicate(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := d124Array(in["rows"], 0, 256)
	if e != nil {
		return nil, e
	}
	count := 0
	z, e := d124Parse(in["predicate"], 1, &count)
	if e != nil {
		return nil, e
	}
	truth, selected := []any{}, []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok {
			return d124Err(al.Invalid)
		}
		if len(m) > 64 {
			return d124Err(al.Limit)
		}
		v, e := d124Eval(z, m)
		if e != nil {
			return nil, e
		}
		s := "unknown"
		if v == 0 {
			s = "false"
		} else if v == 1 {
			s = "true"
			selected = append(selected, int64(i))
		}
		truth = append(truth, s)
	}
	return al.Inputs{"truth": truth, "selected": selected}, nil
}
func d124Anti(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := d124Array(in["left"], 0, 256)
	if e != nil {
		return nil, e
	}
	b, e := d124Array(in["right"], 0, 256)
	if e != nil {
		return nil, e
	}
	set := map[int64]bool{}
	null := false
	for _, x := range b {
		if x == nil {
			null = true
			continue
		}
		v, ok := x.(int64)
		if !ok {
			return d124Err(al.Invalid)
		}
		set[v] = true
	}
	rows, ni, ne := []any{}, []any{}, []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return d124Err(al.Canceled)
		}
		match := false
		if x != nil {
			v, ok := x.(int64)
			if !ok {
				return d124Err(al.Invalid)
			}
			match = set[v]
		}
		notIn, exists := "true", "true"
		if match {
			notIn, exists = "false", "false"
		} else if len(b) > 0 && (x == nil || null) {
			notIn = "unknown"
		}
		if notIn == "true" {
			ni = append(ni, int64(i))
		}
		if exists == "true" {
			ne = append(ne, int64(i))
		}
		rows = append(rows, al.Inputs{"not_in": notIn, "not_exists": exists})
	}
	return al.Inputs{"truth": rows, "not_in_selected": ni, "not_exists_selected": ne}, nil
}
func d124Provenance(ctx context.Context, in al.Inputs) (any, error) {
	if e := d124Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := d124Array(in["relations"], 1, 8)
	if e != nil {
		return nil, e
	}
	project, e := d124IDs(in["projected"], 0, 8)
	if e != nil {
		return nil, e
	}
	type tuple struct {
		values []int64
		token  string
	}
	type relation struct {
		fields []string
		rows   []tuple
	}
	rels := []relation{}
	all := map[string]bool{}
	work := 1
	for _, x := range raw {
		m, e := d124Row(x, "fields", "rows")
		if e != nil {
			return nil, e
		}
		f, e := d124IDs(m["fields"], 1, 8)
		if e != nil {
			return nil, e
		}
		for _, s := range f {
			all[s] = true
		}
		a, e := d124Array(m["rows"], 0, 32)
		if e != nil {
			return nil, e
		}
		if len(a) > 0 && work > 65536/len(a) {
			return d124Err(al.Limit)
		}
		work *= max(1, len(a))
		r := relation{fields: f}
		for _, y := range a {
			m, e := d124Row(y, "values", "token")
			if e != nil {
				return nil, e
			}
			v, e := d124Ints(m["values"], len(f), len(f), -1000000000000000, 1000000000000000)
			if e != nil {
				return nil, e
			}
			t, e := d124ID(m["token"])
			if e != nil {
				return nil, e
			}
			r.rows = append(r.rows, tuple{v, t})
		}
		rels = append(rels, r)
	}
	for _, s := range project {
		if !all[s] {
			return d124Err(al.Invalid)
		}
	}
	type result struct {
		values   []int64
		supports []map[string]bool
	}
	data := map[string]*result{}
	binding := map[string]int64{}
	tokens := map[string]int{}
	var walk func(int) error
	walk = func(i int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == len(rels) {
			v := []int64{}
			var key strings.Builder
			for _, s := range project {
				x := binding[s]
				v = append(v, x)
				key.WriteString(strconv.FormatInt(x, 10))
				key.WriteByte(',')
			}
			k := key.String()
			r := data[k]
			if r == nil {
				if len(data) >= 256 {
					return al.Reject(al.Limit)
				}
				r = &result{values: v}
				data[k] = r
			}
			support := map[string]bool{}
			for t, n := range tokens {
				if n > 0 {
					support[t] = true
				}
			}
			for _, s := range r.supports {
				if d124Subset(s, support) {
					return nil
				}
			}
			kept := []map[string]bool{}
			for _, s := range r.supports {
				if !d124Subset(support, s) {
					kept = append(kept, s)
				}
			}
			if len(kept) >= 128 {
				return al.Reject(al.Limit)
			}
			r.supports = append(kept, support)
			return nil
		}
		r := rels[i]
		for _, t := range r.rows {
			ok := true
			added := []string{}
			for j, s := range r.fields {
				if v, exists := binding[s]; exists {
					if v != t.values[j] {
						ok = false
						break
					}
				} else {
					binding[s] = t.values[j]
					added = append(added, s)
				}
			}
			if ok {
				tokens[t.token]++
				e := walk(i + 1)
				tokens[t.token]--
				if e != nil {
					return e
				}
			}
			for _, s := range added {
				delete(binding, s)
			}
		}
		return nil
	}
	if e := walk(0); e != nil {
		return nil, e
	}
	results := []*result{}
	for _, r := range data {
		results = append(results, r)
	}
	sort.Slice(results, func(i, j int) bool {
		a, b := results[i].values, results[j].values
		for k, x := range a {
			if x != b[k] {
				return x < b[k]
			}
		}
		return false
	})
	rows := []any{}
	for _, r := range results {
		vals := []any{}
		for _, v := range r.values {
			vals = append(vals, v)
		}
		sets := [][]string{}
		for _, s := range r.supports {
			sets = append(sets, d124Keys(s))
		}
		sort.Slice(sets, func(i, j int) bool {
			a, b := sets[i], sets[j]
			for k := 0; k < min(len(a), len(b)); k++ {
				if a[k] != b[k] {
					return a[k] < b[k]
				}
			}
			return len(a) < len(b)
		})
		ss := []any{}
		for _, s := range sets {
			ss = append(ss, d124Strings(s))
		}
		rows = append(rows, al.Inputs{"values": vals, "minimal_supports": ss})
	}
	return al.Inputs{"rows": rows}, nil
}
