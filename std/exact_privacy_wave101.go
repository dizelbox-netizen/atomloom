package std

import (
	"context"
	"encoding/json"
	"math/big"
	"sort"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerPrivacyWave101(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"privacy.audit_equivalence_class_sizes_int", al.Ports{"sizes": al.Array, "minimum_size": al.Int}, p101K},
		{"privacy.audit_distinct_class_diversity_int", al.Ports{"histograms": al.Array, "minimum_distinct": al.Int}, p101L},
		{"privacy.audit_ordered_class_closeness_int", al.Ports{"histograms": al.Array, "positions": al.Array, "maximum_distance": al.Object}, p101T},
		{"privacy.minimum_cost_global_generalization_int", al.Ports{"rows": al.Array, "hierarchies": al.Array, "level_costs": al.Array, "minimum_size": al.Int}, p101General},
		{"privacy.partition_numeric_minimum_group_int", al.Ports{"rows": al.Array, "minimum_size": al.Int}, p101Partition},
		{"privacy.finite_vector_query_sensitivity_int", al.Ports{"outputs": al.Array, "adjacency": al.Records}, p101Sensitivity},
		{"privacy.finite_channel_maximum_likelihood_ratio_int", al.Ports{"weights": al.Array, "adjacency": al.Records}, p101Pure},
		{"privacy.finite_channel_hockey_stick_delta_int", al.Ports{"weights": al.Array, "adjacency": al.Records, "multiplier": al.Object}, p101Delta},
		{"privacy.independent_product_channel_delta_int", al.Ports{"channels": al.Array, "adjacency": al.Records, "multiplier": al.Object}, p101Product},
		{"privacy.finite_two_row_ratio_distribution_int", al.Ports{"left": al.Array, "right": al.Array}, p101Distribution},
		{"privacy.finite_channel_bayes_vulnerability_int", al.Ports{"weights": al.Array, "prior_weights": al.Array}, p101Bayes},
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
			b, e := json.Marshal(v)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			if len(b) > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			return v, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}
func p101Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func p101Int(o al.Inputs, k string, lo, hi int64) (int64, bool) {
	v, ok := o[k].(int64)
	return v, ok && v >= lo && v <= hi
}
func p101Rows(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func p101Ints(v any, min, max int, lo int64) ([]int64, error) {
	a, e := p101Rows(v, min, max)
	if e != nil {
		return nil, e
	}
	out := []int64{}
	for _, v := range a {
		x, ok := v.(int64)
		if !ok || x < lo {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, x)
	}
	return out, nil
}
func p101Matrix(v any, minR, maxR, minC, maxC int, lo int64) ([][]int64, error) {
	a, e := p101Rows(v, minR, maxR)
	if e != nil {
		return nil, e
	}
	out := [][]int64{}
	for _, v := range a {
		r, e := p101Ints(v, minC, maxC, lo)
		if e != nil {
			return nil, e
		}
		if len(out) > 0 && len(r) != len(out[0]) {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, r)
	}
	return out, nil
}
func p101I(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func p101R(v any, min int64) (*big.Rat, bool) {
	o, ok := v.(al.Inputs)
	if !ok || len(o) != 2 {
		return nil, false
	}
	n, N := p101Int(o, "numerator", 0, 1<<63-1)
	d, D := p101Int(o, "denominator", 1, 1<<63-1)
	if !N || !D {
		return nil, false
	}
	x := new(big.Rat).SetFrac64(n, d)
	return x, x.Cmp(p101I(min)) >= 0
}
func p101Sum(a []int64) *big.Int {
	n := new(big.Int)
	for _, v := range a {
		n.Add(n, big.NewInt(v))
	}
	return n
}
func p101Any(a []int64) []any {
	out := []any{}
	for _, v := range a {
		out = append(out, v)
	}
	return out
}
func p101K(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Ints(in["sizes"], 1, 256, 1)
	if e != nil {
		return nil, e
	}
	k, K := p101Int(in, "minimum_size", 1, 1<<63-1)
	if !K {
		return p101Err(al.Invalid)
	}
	smallest := a[0]
	below := []any{}
	count := new(big.Int)
	for i, v := range a {
		smallest = min(smallest, v)
		if v < k {
			below = append(below, int64(i))
			count.Add(count, big.NewInt(v))
		}
	}
	return al.Inputs{"population": p101Sum(a).String(), "smallest_class": smallest, "below_class_ordinals": below, "records_below": count.String(), "satisfied": len(below) == 0}, nil
}
func p101Hist(v any) ([][]int64, error) {
	a, e := p101Matrix(v, 1, 128, 1, 32, 0)
	if e != nil {
		return nil, e
	}
	for _, r := range a {
		if p101Sum(r).Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	return a, nil
}
func p101L(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Hist(in["histograms"])
	if e != nil {
		return nil, e
	}
	k, K := p101Int(in, "minimum_distinct", 1, int64(len(a[0])))
	if !K {
		return p101Err(al.Invalid)
	}
	out := []any{}
	all := true
	for i, r := range a {
		d := int64(0)
		for _, v := range r {
			if v > 0 {
				d++
			}
		}
		ok := d >= k
		all = all && ok
		out = append(out, al.Inputs{"ordinal": int64(i), "distinct": d, "satisfied": ok})
	}
	return al.Inputs{"classes": out, "all_satisfied": all}, nil
}
func p101T(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Hist(in["histograms"])
	if e != nil {
		return nil, e
	}
	m := len(a[0])
	pos, e := p101Ints(in["positions"], m, m, -1<<63)
	if e != nil {
		return nil, e
	}
	for i := 1; i < len(pos); i++ {
		if pos[i] <= pos[i-1] {
			return p101Err(al.Invalid)
		}
	}
	th, T := p101R(in["maximum_distance"], 0)
	if !T {
		return p101Err(al.Invalid)
	}
	global := make([]*big.Int, m)
	for i := range global {
		global[i] = new(big.Int)
	}
	total := new(big.Int)
	for _, r := range a {
		for i, v := range r {
			global[i].Add(global[i], big.NewInt(v))
			total.Add(total, big.NewInt(v))
		}
	}
	out := []any{}
	all := true
	for i, r := range a {
		if ctx.Err() != nil {
			return p101Err(al.Canceled)
		}
		local := p101Sum(r)
		lc, gc := new(big.Int), new(big.Int)
		dist := p101I(0)
		for j := 0; j < m-1; j++ {
			lc.Add(lc, big.NewInt(r[j]))
			gc.Add(gc, global[j])
			x := new(big.Rat).SetFrac(lc, local)
			x.Sub(x, new(big.Rat).SetFrac(gc, total))
			x.Abs(x)
			gap := new(big.Int).Sub(big.NewInt(pos[j+1]), big.NewInt(pos[j]))
			dist.Add(dist, x.Mul(x, new(big.Rat).SetInt(gap)))
		}
		ok := dist.Cmp(th) <= 0
		all = all && ok
		out = append(out, al.Inputs{"ordinal": int64(i), "distance": dist.RatString(), "satisfied": ok})
	}
	return al.Inputs{"classes": out, "all_satisfied": all}, nil
}
func p101General(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := p101Matrix(in["rows"], 1, 64, 1, 4, 0)
	if e != nil {
		return nil, e
	}
	d := len(rows[0])
	k, K := p101Int(in, "minimum_size", 1, int64(len(rows)))
	if !K {
		return p101Err(al.Invalid)
	}
	raw, e := p101Rows(in["hierarchies"], d, d)
	if e != nil {
		return nil, e
	}
	costRaw, e := p101Rows(in["level_costs"], d, d)
	if e != nil {
		return nil, e
	}
	hier := [][][]int64{}
	costs := [][]int64{}
	for i, v := range raw {
		a, e := p101Matrix(v, 1, 5, 1, 16, 0)
		if e != nil {
			return nil, e
		}
		n := len(a[0])
		for j, x := range a[0] {
			if x != int64(j) {
				return p101Err(al.Invalid)
			}
		}
		for l := 1; l < len(a); l++ {
			mapTo := map[int64]int64{}
			for j, x := range a[l-1] {
				y := a[l][j]
				if z, ok := mapTo[x]; ok && z != y {
					return p101Err(al.Invalid)
				}
				mapTo[x] = y
			}
		}
		for _, r := range rows {
			if r[i] >= int64(n) {
				return p101Err(al.Invalid)
			}
		}
		c, e := p101Ints(costRaw[i], len(a), len(a), 0)
		if e != nil {
			return nil, e
		}
		hier = append(hier, a)
		costs = append(costs, c)
	}
	levels := make([]int, d)
	var bestCost *big.Int
	var best any
	var walk func(int) error
	walk = func(i int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i < d {
			for j := range hier[i] {
				levels[i] = j
				if e := walk(i + 1); e != nil {
					return e
				}
			}
			return nil
		}
		cost := new(big.Int)
		for j, l := range levels {
			cost.Add(cost, big.NewInt(costs[j][l]))
		}
		if bestCost != nil && cost.Cmp(bestCost) >= 0 {
			return nil
		}
		groups := map[string]int{}
		out := []any{}
		for _, r := range rows {
			a := []any{}
			key := []string{}
			for j, v := range r {
				x := hier[j][levels[j]][v]
				a = append(a, x)
				key = append(key, strconv.FormatInt(x, 10))
			}
			groups[strings.Join(key, ",")]++
			out = append(out, a)
		}
		sizes := []int64{}
		for _, v := range groups {
			if int64(v) < k {
				return nil
			}
			sizes = append(sizes, int64(v))
		}
		sort.Slice(sizes, func(i, j int) bool { return sizes[i] < sizes[j] })
		lev := []any{}
		for _, l := range levels {
			lev = append(lev, int64(l))
		}
		bestCost = cost
		best = al.Inputs{"levels": lev, "cost": cost.String(), "generalized_rows": out, "class_sizes": p101Any(sizes)}
		return nil
	}
	if e := walk(0); e != nil {
		return nil, e
	}
	return al.Inputs{"feasible": best != nil, "plan": best}, nil
}
func p101Bounds(rows [][]int64, ids []int) ([]int64, []int64) {
	lo := append([]int64{}, rows[ids[0]]...)
	hi := append([]int64{}, lo...)
	for _, i := range ids[1:] {
		for j, v := range rows[i] {
			lo[j] = min(lo[j], v)
			hi[j] = max(hi[j], v)
		}
	}
	return lo, hi
}
func p101Partition(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Matrix(in["rows"], 1, 128, 1, 8, -1<<63)
	if e != nil {
		return nil, e
	}
	k, K := p101Int(in, "minimum_size", 1, int64(len(a)))
	if !K {
		return p101Err(al.Invalid)
	}
	ids := []int{}
	for i := range a {
		ids = append(ids, i)
	}
	gl, gh := p101Bounds(a, ids)
	d := len(gl)
	widths := make([]*big.Int, d)
	for i := range gl {
		widths[i] = new(big.Int).Sub(big.NewInt(gh[i]), big.NewInt(gl[i]))
	}
	out := []any{}
	var walk func([]int) error
	walk = func(ids []int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		lo, hi := p101Bounds(a, ids)
		order := []int{}
		score := make([]*big.Rat, d)
		for i, w := range widths {
			score[i] = p101I(0)
			if w.Sign() > 0 {
				score[i].SetFrac(new(big.Int).Sub(big.NewInt(hi[i]), big.NewInt(lo[i])), w)
			}
			order = append(order, i)
		}
		sort.Slice(order, func(i, j int) bool {
			x, y := order[i], order[j]
			c := score[x].Cmp(score[y])
			if c != 0 {
				return c > 0
			}
			return x < y
		})
		for _, dim := range order {
			if score[dim].Sign() == 0 {
				continue
			}
			sorted := append([]int{}, ids...)
			sort.Slice(sorted, func(i, j int) bool {
				x, y := sorted[i], sorted[j]
				if a[x][dim] != a[y][dim] {
					return a[x][dim] < a[y][dim]
				}
				return x < y
			})
			at, balance := -1, len(ids)+1
			for j := int(k); j <= len(ids)-int(k); j++ {
				if a[sorted[j-1]][dim] == a[sorted[j]][dim] {
					continue
				}
				b := 2*j - len(ids)
				if b < 0 {
					b = -b
				}
				if b < balance {
					balance = b
					at = j
				}
			}
			if at >= 0 {
				if e := walk(sorted[:at]); e != nil {
					return e
				}
				return walk(sorted[at:])
			}
		}
		sorted := append([]int{}, ids...)
		sort.Ints(sorted)
		members := []any{}
		for _, i := range sorted {
			members = append(members, int64(i))
		}
		out = append(out, al.Inputs{"ordinals": members, "minimum": p101Any(lo), "maximum": p101Any(hi)})
		return nil
	}
	if e := walk(ids); e != nil {
		return nil, e
	}
	return al.Inputs{"groups": out}, nil
}

type p101Edge struct{ l, r int }

func p101Edges(v any, n int) ([]p101Edge, error) {
	raw, e := p101Rows(v, 0, 128)
	if e != nil {
		return nil, e
	}
	out := []p101Edge{}
	seen := map[[2]int]bool{}
	for _, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		l, L := p101Int(o, "left", 0, int64(n-1))
		r, R := p101Int(o, "right", 0, int64(n-1))
		if !L || !R || l == r {
			return nil, al.Reject(al.Invalid)
		}
		key := [2]int{int(min(l, r)), int(max(l, r))}
		if seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		out = append(out, p101Edge{int(l), int(r)})
	}
	return out, nil
}
func p101Sensitivity(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Matrix(in["outputs"], 1, 32, 1, 16, -1<<63)
	if e != nil {
		return nil, e
	}
	edges, e := p101Edges(in["adjacency"], len(a))
	if e != nil {
		return nil, e
	}
	l1, li := new(big.Int), new(big.Int)
	var w1, wi any
	for i, p := range edges {
		if ctx.Err() != nil {
			return p101Err(al.Canceled)
		}
		sum, maxi := new(big.Int), new(big.Int)
		for j, x := range a[p.l] {
			v := new(big.Int).Sub(big.NewInt(x), big.NewInt(a[p.r][j]))
			v.Abs(v)
			sum.Add(sum, v)
			if v.Cmp(maxi) > 0 {
				maxi = v
			}
		}
		if w1 == nil || sum.Cmp(l1) > 0 {
			l1 = sum
			w1 = int64(i)
		}
		if wi == nil || maxi.Cmp(li) > 0 {
			li = maxi
			wi = int64(i)
		}
	}
	return al.Inputs{"l1": l1.String(), "linfinity": li.String(), "l1_edge": w1, "linfinity_edge": wi}, nil
}
func p101Normalize(a []int64) ([]*big.Rat, error) {
	total := p101Sum(a)
	if total.Sign() <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	r := []*big.Rat{}
	for _, x := range a {
		r = append(r, new(big.Rat).SetFrac(big.NewInt(x), total))
	}
	return r, nil
}
func p101Channel(v any, maxWidth int) ([][]*big.Rat, error) {
	a, e := p101Matrix(v, 1, 16, 1, maxWidth, 0)
	if e != nil {
		return nil, e
	}
	out := [][]*big.Rat{}
	for _, r := range a {
		p, e := p101Normalize(r)
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, nil
}
func p101Directions(e p101Edge) [][2]int { return [][2]int{{e.l, e.r}, {e.r, e.l}} }
func p101Pure(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Channel(in["weights"], 16)
	if e != nil {
		return nil, e
	}
	edges, e := p101Edges(in["adjacency"], len(a))
	if e != nil {
		return nil, e
	}
	best := p101I(1)
	var witness any
	for i, edge := range edges {
		if ctx.Err() != nil {
			return p101Err(al.Canceled)
		}
		for _, d := range p101Directions(edge) {
			for j, x := range a[d[0]] {
				y := a[d[1]][j]
				if x.Sign() == 0 && y.Sign() == 0 {
					continue
				}
				w := al.Inputs{"edge": int64(i), "from": int64(d[0]), "to": int64(d[1]), "outcome": int64(j)}
				if y.Sign() == 0 {
					return al.Inputs{"unbounded": true, "maximum_ratio": nil, "witness": w}, nil
				}
				v := new(big.Rat).Quo(x, y)
				if v.Cmp(best) > 0 || witness == nil && v.Cmp(best) == 0 {
					best = v
					witness = w
				}
			}
		}
	}
	return al.Inputs{"unbounded": false, "maximum_ratio": best.RatString(), "witness": witness}, nil
}
func p101DeltaCalc(ctx context.Context, a [][]*big.Rat, edges []p101Edge, lambda *big.Rat) (al.Inputs, error) {
	best := p101I(0)
	var witness any
	for i, edge := range edges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, d := range p101Directions(edge) {
			z := p101I(0)
			events := []any{}
			for j, x := range a[d[0]] {
				diff := new(big.Rat).Sub(x, new(big.Rat).Mul(lambda, a[d[1]][j]))
				if diff.Sign() > 0 {
					z.Add(z, diff)
					events = append(events, int64(j))
				}
			}
			if witness == nil || z.Cmp(best) > 0 {
				best = z
				witness = al.Inputs{"edge": int64(i), "from": int64(d[0]), "to": int64(d[1]), "outcomes": events}
			}
		}
	}
	return al.Inputs{"delta": best.RatString(), "witness": witness}, nil
}
func p101Delta(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Channel(in["weights"], 16)
	if e != nil {
		return nil, e
	}
	edges, e := p101Edges(in["adjacency"], len(a))
	if e != nil {
		return nil, e
	}
	r, R := p101R(in["multiplier"], 1)
	if !R {
		return p101Err(al.Invalid)
	}
	return p101DeltaCalc(ctx, a, edges, r)
}
func p101Product(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := p101Rows(in["channels"], 2, 3)
	if e != nil {
		return nil, e
	}
	var a [][]*big.Rat
	shape := []any{}
	for _, v := range raw {
		b, e := p101Channel(v, 8)
		if e != nil {
			return nil, e
		}
		shape = append(shape, int64(len(b[0])))
		if a == nil {
			a = b
			continue
		}
		if len(a) != len(b) {
			return p101Err(al.Invalid)
		}
		for i, r := range a {
			if ctx.Err() != nil {
				return p101Err(al.Canceled)
			}
			out := []*big.Rat{}
			for _, x := range r {
				for _, y := range b[i] {
					out = append(out, new(big.Rat).Mul(x, y))
				}
			}
			a[i] = out
		}
	}
	edges, e := p101Edges(in["adjacency"], len(a))
	if e != nil {
		return nil, e
	}
	r, R := p101R(in["multiplier"], 1)
	if !R {
		return p101Err(al.Invalid)
	}
	out, e := p101DeltaCalc(ctx, a, edges, r)
	if e != nil {
		return nil, e
	}
	out["outcome_shape"] = shape
	return out, nil
}
func p101Distribution(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Ints(in["left"], 1, 64, 0)
	if e != nil {
		return nil, e
	}
	b, e := p101Ints(in["right"], len(a), len(a), 0)
	if e != nil {
		return nil, e
	}
	p, e := p101Normalize(a)
	if e != nil {
		return nil, e
	}
	q, e := p101Normalize(b)
	if e != nil {
		return nil, e
	}
	type entry struct {
		ratio       *big.Rat
		left, right *big.Rat
	}
	m := map[string]*entry{}
	for i, x := range p {
		y := q[i]
		if x.Sign() == 0 && y.Sign() == 0 {
			continue
		}
		key := "infinite"
		var v *big.Rat
		if y.Sign() > 0 {
			v = new(big.Rat).Quo(x, y)
			key = v.RatString()
		}
		if m[key] == nil {
			m[key] = &entry{v, p101I(0), p101I(0)}
		}
		m[key].left.Add(m[key].left, x)
		m[key].right.Add(m[key].right, y)
	}
	entries := []*entry{}
	for _, v := range m {
		entries = append(entries, v)
	}
	sort.Slice(entries, func(i, j int) bool {
		x, y := entries[i].ratio, entries[j].ratio
		if x == nil {
			return false
		}
		if y == nil {
			return true
		}
		return x.Cmp(y) < 0
	})
	out := []any{}
	for _, v := range entries {
		key := "infinite"
		if v.ratio != nil {
			key = v.ratio.RatString()
		}
		out = append(out, al.Inputs{"ratio": key, "left_mass": v.left.RatString(), "right_mass": v.right.RatString()})
	}
	return al.Inputs{"distribution": out}, nil
}
func p101Bayes(ctx context.Context, in al.Inputs) (any, error) {
	a, e := p101Channel(in["weights"], 16)
	if e != nil {
		return nil, e
	}
	b, e := p101Ints(in["prior_weights"], len(a), len(a), 0)
	if e != nil {
		return nil, e
	}
	prior, e := p101Normalize(b)
	if e != nil {
		return nil, e
	}
	maxPrior := p101I(0)
	for _, v := range prior {
		if v.Cmp(maxPrior) > 0 {
			maxPrior = v
		}
	}
	post := p101I(0)
	for j := range a[0] {
		if ctx.Err() != nil {
			return p101Err(al.Canceled)
		}
		best := p101I(0)
		for i, r := range a {
			v := new(big.Rat).Mul(prior[i], r[j])
			if v.Cmp(best) > 0 {
				best = v
			}
		}
		post.Add(post, best)
	}
	return al.Inputs{"prior_vulnerability": maxPrior.RatString(), "posterior_vulnerability": post.RatString(), "gain_ratio": new(big.Rat).Quo(post, maxPrior).RatString()}, nil
}
