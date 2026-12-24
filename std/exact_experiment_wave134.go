package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExperimentWave134(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"design.audit_crossover_period_carryover_balance_int", al.Ports{"treatments": al.Int, "sequences": al.Records}, x134Crossover},
		{"design.minimum_cost_crossover_sequence_allocation_int", al.Ports{"treatments": al.Int, "candidates": al.Records, "subjects": al.Int, "period_target": al.Array, "carryover_target": al.Array}, x134Allocate},
		{"metrics.balanced_split_plot_error_strata_int", al.Ports{"observations": al.Array}, x134Split},
		{"design.incomplete_block_treatment_information_int", al.Ports{"treatments": al.Int, "blocks": al.Array, "contrasts": al.Array}, x134Block},
		{"design.finite_mahalanobis_rerandomization_distribution_int", al.Ports{"covariates": al.Array, "assignments": al.Array, "threshold": al.Object}, x134Rerandom},
		{"metrics.declared_joint_max_t_tail_masses_int", al.Ports{"statistics": al.Array, "observed": al.Int}, x134MaxT},
		{"metrics.closed_testing_complete_intersection_masses_int", al.Ports{"hypotheses": al.Int, "intersections": al.Records}, x134Closed},
		{"metrics.declared_graphical_alpha_recycling_trace_int", al.Ports{"masses": al.Array, "alpha": al.Array, "transitions": al.Array}, x134Recycle},
		{"probability.finite_binary_play_winner_urn_distribution_int", al.Ports{"initial": al.Array, "success_probabilities": al.Array, "steps": al.Int}, x134Urn},
		{"probability.finite_multiarm_staged_selection_mass_int", al.Ports{"probabilities": al.Array, "stages": al.Records}, x134Multi},
		{"design.minimum_cost_contrast_estimability_augmentation_int", al.Ports{"existing": al.Array, "candidates": al.Records, "contrasts": al.Array}, x134Augment},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func x134Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func x134N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func x134A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func x134Ints(v any, lo, hi int, min, max int64) ([]int64, error) {
	a, e := x134A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		o[i], e = x134N(x, min, max)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func x134Row(v any, keys ...string) (al.Inputs, error) {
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
func x134R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func x134Q(a, b int64) *big.Rat      { return new(big.Rat).SetFrac64(a, b) }
func x134Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func x134Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func x134Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func x134Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func x134Sq(a *big.Rat) *big.Rat     { return x134Mul(a, a) }
func x134Zeros(n int) []*big.Rat {
	o := make([]*big.Rat, n)
	for i := range o {
		o[i] = x134R(0)
	}
	return o
}
func x134Wire(a []*big.Rat) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x.RatString()
	}
	return o
}
func x134IntWire(a []int64) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x
	}
	return o
}
func x134Mat(n, m int) [][]int64 {
	o := make([][]int64, n)
	for i := range o {
		o[i] = make([]int64, m)
	}
	return o
}
func x134RatMat(n, m int) [][]*big.Rat {
	o := make([][]*big.Rat, n)
	for i := range o {
		o[i] = x134Zeros(m)
	}
	return o
}
func x134MatWire(a [][]int64) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x134IntWire(x)
	}
	return o
}
func x134RatWire(a [][]*big.Rat) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x134Wire(x)
	}
	return o
}
func x134Fraction(v any, prob bool) (*big.Rat, error) {
	r, e := x134Row(v, "numerator", "denominator")
	if e != nil {
		return nil, e
	}
	n, e := x134N(r["numerator"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	d, e := x134N(r["denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	if prob && n > d {
		return nil, al.Reject(al.Invalid)
	}
	return x134Q(n, d), nil
}
func x134Crossover(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 2); e != nil {
		return nil, e
	}
	n, e := x134N(in["treatments"], 2, 8)
	if e != nil {
		return nil, e
	}
	a, e := x134A(in["sequences"], 1, 128)
	if e != nil {
		return nil, e
	}
	var p [][]int64
	carry := x134Mat(int(n), int(n))
	total := int64(0)
	for _, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := x134Row(x, "sequence", "count")
		if e != nil {
			return nil, e
		}
		l, h := 1, 8
		if p != nil {
			l, h = len(p), len(p)
		}
		s, e := x134Ints(r["sequence"], l, h, 0, n-1)
		if e != nil {
			return nil, e
		}
		co, e := x134N(r["count"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		if p == nil {
			p = x134Mat(len(s), int(n))
		}
		total += co
		for i, v := range s {
			p[i][v] += co
			if i > 0 {
				carry[s[i-1]][v] += co
			}
		}
	}
	pb, cb := true, true
	for _, r := range p {
		for _, v := range r {
			pb = pb && v == r[0]
		}
	}
	for _, r := range carry {
		for _, v := range r {
			cb = cb && v == carry[0][0]
		}
	}
	return map[string]any{"subjects": total, "period_counts": x134MatWire(p), "carryover_counts": x134MatWire(carry), "period_uniform": pb, "ordered_carryover_uniform": cb}, nil
}
func x134Allocate(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 5); e != nil {
		return nil, e
	}
	n, e := x134N(in["treatments"], 2, 8)
	if e != nil {
		return nil, e
	}
	sub, e := x134N(in["subjects"], 0, 64)
	if e != nil {
		return nil, e
	}
	a, e := x134A(in["period_target"], 1, 8)
	if e != nil {
		return nil, e
	}
	p := make([][]int64, len(a))
	for i, x := range a {
		p[i], e = x134Ints(x, int(n), int(n), 0, sub)
		if e != nil {
			return nil, e
		}
	}
	a, e = x134A(in["carryover_target"], int(n), int(n))
	if e != nil {
		return nil, e
	}
	q := make([][]int64, len(a))
	for i, x := range a {
		q[i], e = x134Ints(x, int(n), int(n), 0, sub*8)
		if e != nil {
			return nil, e
		}
	}
	a, e = x134A(in["candidates"], 1, 16)
	if e != nil {
		return nil, e
	}
	type candidate struct {
		s         []int64
		cap, cost int64
	}
	cs := []candidate{}
	for _, x := range a {
		r, e := x134Row(x, "sequence", "maximum", "cost")
		if e != nil {
			return nil, e
		}
		s, e := x134Ints(r["sequence"], len(p), len(p), 0, n-1)
		if e != nil {
			return nil, e
		}
		cap, e := x134N(r["maximum"], 0, 64)
		if e != nil {
			return nil, e
		}
		co, e := x134N(r["cost"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		cs = append(cs, candidate{s, cap, co})
	}
	var best int64 = -1
	var witness []int64
	work := 0
	var walk func(int, int64, int64, []int64) error
	walk = func(i int, left, co int64, w []int64) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		work++
		if work > 200000 {
			return al.Reject(al.Limit)
		}
		if best >= 0 && co >= best {
			return nil
		}
		if i == len(cs) {
			if left != 0 {
				return nil
			}
			for _, m := range [][][]int64{p, q} {
				for _, r := range m {
					for _, v := range r {
						if v != 0 {
							return nil
						}
					}
				}
			}
			best = co
			witness = append([]int64{}, w...)
			return nil
		}
		x := cs[i]
		cap := x.cap
		if cap > left {
			cap = left
		}
		for k := int64(0); k <= cap; k++ {
			ok := true
			for j, v := range x.s {
				p[j][v] -= k
				if p[j][v] < 0 {
					ok = false
				}
				if j > 0 {
					q[x.s[j-1]][v] -= k
					if q[x.s[j-1]][v] < 0 {
						ok = false
					}
				}
			}
			if ok {
				if e := walk(i+1, left-k, co+k*x.cost, append(w, k)); e != nil {
					return e
				}
			}
			for j, v := range x.s {
				p[j][v] += k
				if j > 0 {
					q[x.s[j-1]][v] += k
				}
			}
		}
		return nil
	}
	if e := walk(0, sub, 0, nil); e != nil {
		return nil, e
	}
	if best < 0 {
		return map[string]any{"found": false, "cost": nil, "counts": nil}, nil
	}
	return map[string]any{"found": true, "cost": best, "counts": x134IntWire(witness)}, nil
}
func x134Split(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := x134A(in["observations"], 2, 8)
	if e != nil {
		return nil, e
	}
	A, R, B := len(a), 0, 0
	v := [][][]int64{}
	for _, x := range a {
		l, h := 2, 8
		if R > 0 {
			l, h = R, R
		}
		b, e := x134A(x, l, h)
		if e != nil {
			return nil, e
		}
		R = len(b)
		m := [][]int64{}
		for _, z := range b {
			l, h := 2, 8
			if B > 0 {
				l, h = B, B
			}
			r, e := x134Ints(z, l, h, -1000000, 1000000)
			if e != nil {
				return nil, e
			}
			B = len(r)
			m = append(m, r)
		}
		v = append(v, m)
	}
	sa, sb := make([]int64, A), make([]int64, B)
	sab, sp := x134Mat(A, B), x134Mat(A, R)
	tot := int64(0)
	sq := x134R(0)
	for i, m := range v {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, r := range m {
			for k, z := range r {
				tot += z
				sa[i] += z
				sb[k] += z
				sab[i][k] += z
				sp[i][j] += z
				sq.Add(sq, x134Sq(x134R(z)))
			}
		}
	}
	N := int64(A * R * B)
	corr := x134Div(x134Sq(x134R(tot)), x134R(N))
	sum := func(a []int64, den int) *big.Rat {
		s := x134R(0)
		for _, v := range a {
			s.Add(s, x134Div(x134Sq(x134R(v)), x134R(int64(den))))
		}
		return s
	}
	ssa := x134Sub(sum(sa, R*B), corr)
	ssb := x134Sub(sum(sb, A*R), corr)
	wp, ab := x134R(0), x134R(0)
	for i := 0; i < A; i++ {
		wp.Add(wp, sum(sp[i], B))
		ab.Add(ab, sum(sab[i], R))
	}
	wpe := x134Sub(x134Sub(wp, corr), ssa)
	ssab := x134Sub(x134Sub(x134Sub(ab, corr), ssa), ssb)
	sube := x134Sub(x134Sub(x134Sub(sq, wp), ssb), ssab)
	ss := []*big.Rat{ssa, wpe, ssb, ssab, sube}
	df := []int64{int64(A - 1), int64(A * (R - 1)), int64(B - 1), int64((A - 1) * (B - 1)), int64(A * (R - 1) * (B - 1))}
	ms := []*big.Rat{}
	for i, x := range ss {
		ms = append(ms, x134Div(x, x134R(df[i])))
	}
	f := []any{nil, nil, nil}
	if ms[1].Sign() != 0 {
		f[0] = x134Div(ms[0], ms[1]).RatString()
	}
	if ms[4].Sign() != 0 {
		f[1] = x134Div(ms[2], ms[4]).RatString()
		f[2] = x134Div(ms[3], ms[4]).RatString()
	}
	return map[string]any{"sum_squares": x134Wire(ss), "degrees_of_freedom": x134IntWire(df), "mean_squares": x134Wire(ms), "f_ratios": f}, nil
}
func x134Solve(c context.Context, A [][]*big.Rat, b []*big.Rat) ([]*big.Rat, bool, error) {
	n := len(b)
	m := x134RatMat(n, n+1)
	for i := range m {
		for j := 0; j < n; j++ {
			m[i][j].Set(A[i][j])
		}
		m[i][n].Set(b[i])
	}
	for j := 0; j < n; j++ {
		if c.Err() != nil {
			return nil, false, al.Reject(al.Canceled)
		}
		k := j
		for k < n && m[k][j].Sign() == 0 {
			k++
		}
		if k == n {
			return nil, false, nil
		}
		m[k], m[j] = m[j], m[k]
		p := new(big.Rat).Set(m[j][j])
		for z := j; z <= n; z++ {
			m[j][z].Quo(m[j][z], p)
		}
		for i := 0; i < n; i++ {
			if i == j {
				continue
			}
			f := new(big.Rat).Set(m[i][j])
			for z := j; z <= n; z++ {
				m[i][z].Sub(m[i][z], x134Mul(f, m[j][z]))
			}
		}
	}
	o := make([]*big.Rat, n)
	for i := range o {
		o[i] = m[i][n]
	}
	return o, true, nil
}
func x134Block(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 3); e != nil {
		return nil, e
	}
	n64, e := x134N(in["treatments"], 2, 8)
	if e != nil {
		return nil, e
	}
	n := int(n64)
	a, e := x134A(in["blocks"], 1, 64)
	if e != nil {
		return nil, e
	}
	C := x134RatMat(n, n)
	adj := make([][]int, n)
	for _, x := range a {
		b, e := x134Ints(x, 1, 16, 0, n64-1)
		if e != nil {
			return nil, e
		}
		v := make([]int64, n)
		for _, j := range b {
			v[j]++
		}
		for i, ni := range v {
			C[i][i].Add(C[i][i], x134R(ni))
			for j, nj := range v {
				C[i][j].Sub(C[i][j], x134Q(ni*nj, int64(len(b))))
				if i != j && ni > 0 && nj > 0 {
					adj[i] = append(adj[i], j)
				}
			}
		}
	}
	groups := [][]int{}
	seen := make([]bool, n)
	for i := range seen {
		if seen[i] {
			continue
		}
		q := []int{i}
		seen[i] = true
		for j := 0; j < len(q); j++ {
			for _, k := range adj[q[j]] {
				if !seen[k] {
					seen[k] = true
					q = append(q, k)
				}
			}
		}
		sort.Ints(q)
		groups = append(groups, q)
	}
	a, e = x134A(in["contrasts"], 1, 64)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for _, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, e := x134Ints(x, n, n, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		ok := true
		for _, g := range groups {
			s := int64(0)
			for _, i := range g {
				s += v[i]
			}
			if s != 0 {
				ok = false
			}
		}
		var result any
		if ok {
			q := x134R(0)
			for _, g := range groups {
				ids := g[1:]
				if len(ids) == 0 {
					continue
				}
				mm := x134RatMat(len(ids), len(ids))
				b := x134Zeros(len(ids))
				for i, j := range ids {
					b[i] = x134R(v[j])
					for k, l := range ids {
						mm[i][k].Set(C[j][l])
					}
				}
				z, ok, e := x134Solve(c, mm, b)
				if e != nil {
					return nil, e
				}
				if !ok {
					return nil, al.Reject(al.Invalid)
				}
				for i, v := range z {
					q.Add(q, x134Mul(b[i], v))
				}
			}
			result = q.RatString()
		}
		rows = append(rows, map[string]any{"estimable": ok, "variance_multiplier": result})
	}
	gs := []any{}
	for _, g := range groups {
		v := []any{}
		for _, i := range g {
			v = append(v, int64(i))
		}
		gs = append(gs, v)
	}
	return map[string]any{"information": x134RatWire(C), "components": gs, "contrasts": rows}, nil
}
func x134Matrix(v any, min, max, d int) ([][]int64, error) {
	a, e := x134A(v, min, max)
	if e != nil {
		return nil, e
	}
	out := [][]int64{}
	for _, x := range a {
		l, h := d, d
		if d == 0 {
			l, h = 1, 6
		}
		row, e := x134Ints(x, l, h, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		d = len(row)
		out = append(out, row)
	}
	return out, nil
}
func x134Rerandom(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 3); e != nil {
		return nil, e
	}
	x, e := x134Matrix(in["covariates"], 2, 16, 0)
	if e != nil {
		return nil, e
	}
	d := len(x[0])
	if d > 4 {
		return nil, al.Reject(al.Limit)
	}
	a, e := x134A(in["assignments"], 2, 1024)
	if e != nil {
		return nil, e
	}
	threshold, e := x134Fraction(in["threshold"], false)
	if e != nil {
		return nil, e
	}
	diff := [][]*big.Rat{}
	mean := x134Zeros(d)
	k0 := int64(-1)
	seen := map[uint32]bool{}
	for _, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		z, e := x134Ints(v, len(x), len(x), 0, 1)
		if e != nil {
			return nil, e
		}
		k := int64(0)
		mask := uint32(0)
		s, t := make([]int64, d), make([]int64, d)
		for i, b := range z {
			k += b
			if b != 0 {
				mask |= 1 << uint(i)
			}
			for j, v := range x[i] {
				if b == 1 {
					s[j] += v
				} else {
					t[j] += v
				}
			}
		}
		if k == 0 || k == int64(len(x)) || k0 >= 0 && k != k0 || seen[mask] {
			return nil, al.Reject(al.Invalid)
		}
		k0 = k
		seen[mask] = true
		v0 := x134Zeros(d)
		for j := range v0 {
			v0[j] = x134Sub(x134Q(s[j], k), x134Q(t[j], int64(len(x))-k))
			mean[j].Add(mean[j], v0[j])
		}
		diff = append(diff, v0)
	}
	N := x134R(int64(len(diff)))
	for i := range mean {
		mean[i].Quo(mean[i], N)
	}
	cov := x134RatMat(d, d)
	for _, v := range diff {
		for j := range v {
			v[j].Sub(v[j], mean[j])
		}
		for i := range v {
			for j := range v {
				cov[i][j].Add(cov[i][j], x134Div(x134Mul(v[i], v[j]), N))
			}
		}
	}
	rows := []any{}
	accepted := []any{}
	var lo, hi *big.Rat
	for i, v := range diff {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		z, ok, e := x134Solve(c, cov, v)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		q := x134R(0)
		for j, x := range z {
			q.Add(q, x134Mul(v[j], x))
		}
		rows = append(rows, q.RatString())
		if q.Cmp(threshold) <= 0 {
			accepted = append(accepted, int64(i))
		}
		if lo == nil || q.Cmp(lo) < 0 {
			lo = q
		}
		if hi == nil || q.Cmp(hi) > 0 {
			hi = q
		}
	}
	return map[string]any{"mean_difference": x134Wire(mean), "covariance": x134RatWire(cov), "distances_squared": rows, "accepted": accepted, "accepted_mass": x134Q(int64(len(accepted)), int64(len(a))).RatString(), "minimum": lo.RatString(), "maximum": hi.RatString()}, nil
}
func x134MaxT(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 2); e != nil {
		return nil, e
	}
	a, e := x134A(in["statistics"], 1, 4096)
	if e != nil {
		return nil, e
	}
	m := [][]int64{}
	max := []int64{}
	d := 0
	abs := func(x int64) int64 {
		if x < 0 {
			return -x
		}
		return x
	}
	for _, x := range a {
		l, h := 1, 32
		if d > 0 {
			l, h = d, d
		}
		r, e := x134Ints(x, l, h, -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		d = len(r)
		z := int64(0)
		for _, x := range r {
			if abs(x) > z {
				z = abs(x)
			}
		}
		max = append(max, z)
		m = append(m, r)
	}
	i, e := x134N(in["observed"], 0, int64(len(a)-1))
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for j, x := range m[i] {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, adj := int64(0), int64(0)
		for k, r := range m {
			if abs(r[j]) >= abs(x) {
				raw++
			}
			if max[k] >= abs(x) {
				adj++
			}
		}
		rows = append(rows, map[string]any{"observed_absolute": abs(x), "raw_mass": x134Q(raw, int64(len(m))).RatString(), "max_t_mass": x134Q(adj, int64(len(m))).RatString()})
	}
	return map[string]any{"assignments": int64(len(m)), "rows": rows}, nil
}
func x134Closed(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 2); e != nil {
		return nil, e
	}
	n, e := x134N(in["hypotheses"], 1, 8)
	if e != nil {
		return nil, e
	}
	limit := 1 << uint(n)
	a, e := x134A(in["intersections"], limit-1, limit-1)
	if e != nil {
		return nil, e
	}
	m := make([]*big.Rat, limit)
	for _, x := range a {
		r, e := x134Row(x, "mask", "mass")
		if e != nil {
			return nil, e
		}
		i, e := x134N(r["mask"], 1, int64(limit-1))
		if e != nil {
			return nil, e
		}
		if m[i] != nil {
			return nil, al.Reject(al.Invalid)
		}
		m[i], e = x134Fraction(r["mass"], true)
		if e != nil {
			return nil, e
		}
	}
	out := []any{}
	for i := int64(0); i < n; i++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var best *big.Rat
		w := []any{}
		for j := 1; j < limit; j++ {
			if j&(1<<uint(i)) == 0 {
				continue
			}
			if best == nil || m[j].Cmp(best) > 0 {
				best = m[j]
				w = []any{int64(j)}
			} else if m[j].Cmp(best) == 0 {
				w = append(w, int64(j))
			}
		}
		out = append(out, map[string]any{"hypothesis": i, "adjusted_mass": best.RatString(), "maximizing_masks": w})
	}
	return map[string]any{"rows": out}, nil
}
func x134Recycle(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 3); e != nil {
		return nil, e
	}
	a, e := x134A(in["masses"], 1, 8)
	if e != nil {
		return nil, e
	}
	n := len(a)
	p := x134Zeros(n)
	for i, x := range a {
		p[i], e = x134Fraction(x, true)
		if e != nil {
			return nil, e
		}
	}
	a, e = x134A(in["alpha"], n, n)
	if e != nil {
		return nil, e
	}
	alpha := x134Zeros(n)
	initial := x134R(0)
	for i, x := range a {
		alpha[i], e = x134Fraction(x, true)
		if e != nil {
			return nil, e
		}
		initial.Add(initial, alpha[i])
	}
	if initial.Cmp(x134R(1)) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	a, e = x134A(in["transitions"], n, n)
	if e != nil {
		return nil, e
	}
	g := x134RatMat(n, n)
	for i, x := range a {
		r, e := x134A(x, n, n)
		if e != nil {
			return nil, e
		}
		s := x134R(0)
		for j, v := range r {
			g[i][j], e = x134Fraction(v, true)
			if e != nil {
				return nil, e
			}
			if i == j && g[i][j].Sign() != 0 {
				return nil, al.Reject(al.Invalid)
			}
			s.Add(s, g[i][j])
		}
		if s.Cmp(x134R(1)) > 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	removed := make([]bool, n)
	rejected := []any{}
	trace := []any{}
	discard := x134R(0)
	for {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := -1
		for j, x := range p {
			if !removed[j] && x.Cmp(alpha[j]) <= 0 {
				i = j
				break
			}
		}
		if i < 0 {
			break
		}
		before := new(big.Rat).Set(alpha[i])
		removed[i] = true
		rejected = append(rejected, int64(i))
		trans := x134Zeros(n)
		left := new(big.Rat).Set(before)
		for j := 0; j < n; j++ {
			if removed[j] {
				continue
			}
			trans[j] = x134Mul(before, g[i][j])
			alpha[j].Add(alpha[j], trans[j])
			left.Sub(left, trans[j])
		}
		alpha[i] = x134R(0)
		discard.Add(discard, left)
		next := x134RatMat(n, n)
		for j := 0; j < n; j++ {
			if removed[j] {
				continue
			}
			for k := 0; k < n; k++ {
				if k == j || removed[k] {
					continue
				}
				den := x134Sub(x134R(1), x134Mul(g[j][i], g[i][j]))
				if den.Sign() != 0 {
					next[j][k] = x134Div(x134Add(g[j][k], x134Mul(g[j][i], g[i][k])), den)
				}
			}
		}
		g = next
		trace = append(trace, map[string]any{"rejected": int64(i), "alpha_before": before.RatString(), "transferred": x134Wire(trans), "discarded": left.RatString(), "alpha_after": x134Wire(alpha), "transition_after": x134RatWire(g)})
	}
	remaining := x134R(0)
	for _, x := range alpha {
		remaining.Add(remaining, x)
	}
	return map[string]any{"rejected": rejected, "trace": trace, "final_alpha": x134Wire(alpha), "initial_total": initial.RatString(), "remaining_total": remaining.RatString(), "discarded_total": discard.RatString()}, nil
}
func x134Urn(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 3); e != nil {
		return nil, e
	}
	init, e := x134Ints(in["initial"], 2, 2, 1, 1000000)
	if e != nil {
		return nil, e
	}
	a, e := x134A(in["success_probabilities"], 2, 2)
	if e != nil {
		return nil, e
	}
	p := x134Zeros(2)
	for i, x := range a {
		p[i], e = x134Fraction(x, true)
		if e != nil {
			return nil, e
		}
	}
	n, e := x134N(in["steps"], 0, 16)
	if e != nil {
		return nil, e
	}
	type state [3]int64
	dp := map[state]*big.Rat{{}: x134R(1)}
	for t := int64(0); t < n; t++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := map[state]*big.Rat{}
		for k, m := range dp {
			if c.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			A := init[0] + k[1] + t - k[0] - k[2]
			B := init[1] + k[2] + k[0] - k[1]
			for arm, w := range []int64{A, B} {
				for success := 0; success < 2; success++ {
					q := new(big.Rat).Set(p[arm])
					v := k
					if arm == 0 {
						v[0]++
					}
					if success == 1 {
						v[arm+1]++
					} else {
						q.Sub(x134R(1), q)
					}
					q.Mul(q, x134Mul(m, x134Q(w, A+B)))
					if q.Sign() == 0 {
						continue
					}
					if _, ok := next[v]; !ok {
						next[v] = x134R(0)
					}
					next[v].Add(next[v], q)
				}
			}
		}
		dp = next
	}
	ks := []state{}
	for k := range dp {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		for k := 0; k < 3; k++ {
			if ks[i][k] != ks[j][k] {
				return ks[i][k] < ks[j][k]
			}
		}
		return false
	})
	rows := []any{}
	total := x134R(0)
	for _, k := range ks {
		v := dp[k]
		total.Add(total, v)
		rows = append(rows, map[string]any{"assigned_a": k[0], "success_a": k[1], "success_b": k[2], "mass": v.RatString()})
	}
	return map[string]any{"rows": rows, "total_mass": total.RatString()}, nil
}
func x134Pow(a *big.Rat, n int64) *big.Rat {
	return new(big.Rat).SetFrac(new(big.Int).Exp(a.Num(), big.NewInt(n), nil), new(big.Int).Exp(a.Denom(), big.NewInt(n), nil))
}
func x134Binom(n, k int64, p *big.Rat) *big.Rat {
	return x134Mul(new(big.Rat).SetInt(new(big.Int).Binomial(n, k)), x134Mul(x134Pow(p, k), x134Pow(x134Sub(x134R(1), p), n-k)))
}
func x134Multi(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 2); e != nil {
		return nil, e
	}
	a, e := x134A(in["probabilities"], 2, 4)
	if e != nil {
		return nil, e
	}
	n := len(a)
	p := x134Zeros(n)
	for i, x := range a {
		p[i], e = x134Fraction(x, true)
		if e != nil {
			return nil, e
		}
	}
	a, e = x134A(in["stages"], 1, 4)
	if e != nil {
		return nil, e
	}
	type stage struct{ draws, threshold []int64 }
	ss := []stage{}
	for _, x := range a {
		r, e := x134Row(x, "draws", "thresholds")
		if e != nil {
			return nil, e
		}
		d, e := x134Ints(r["draws"], n, n, 1, 4)
		if e != nil {
			return nil, e
		}
		t, e := x134Ints(r["thresholds"], n, n, 0, 16)
		if e != nil {
			return nil, e
		}
		ss = append(ss, stage{d, t})
	}
	type state struct {
		active         int
		success, draws [4]int64
	}
	dp := map[state]*big.Rat{{active: (1 << uint(n)) - 1}: x134R(1)}
	work := 0
	expected := x134R(0)
	for _, s := range ss {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := map[state]*big.Rat{}
		pm := make([][]*big.Rat, n)
		for i, x := range s.draws {
			pm[i] = make([]*big.Rat, x+1)
			for j := int64(0); j <= x; j++ {
				pm[i][j] = x134Binom(x, j, p[i])
			}
		}
		for k, m := range dp {
			d := int64(0)
			for i, x := range s.draws {
				if k.active&(1<<uint(i)) != 0 {
					d += x
				}
			}
			expected.Add(expected, x134Mul(m, x134R(d)))
			var walk func(int, state, *big.Rat) error
			walk = func(i int, v state, q *big.Rat) error {
				if c.Err() != nil {
					return al.Reject(al.Canceled)
				}
				work++
				if work > 200000 {
					return al.Reject(al.Limit)
				}
				if i == n {
					if _, ok := next[v]; !ok {
						if len(next) >= 50000 {
							return al.Reject(al.Limit)
						}
						next[v] = x134R(0)
					}
					next[v].Add(next[v], q)
					return nil
				}
				bit := 1 << uint(i)
				if k.active&bit == 0 {
					return walk(i+1, v, q)
				}
				for j, mass := range pm[i] {
					if mass.Sign() == 0 {
						continue
					}
					z := v
					z.success[i] += int64(j)
					z.draws[i] += s.draws[i]
					if z.success[i] < s.threshold[i] {
						z.active &^= bit
					}
					if e := walk(i+1, z, x134Mul(q, mass)); e != nil {
						return e
					}
				}
				return nil
			}
			if e := walk(0, k, m); e != nil {
				return nil, e
			}
		}
		dp = next
	}
	type result struct{ survivors, winners int }
	m := map[result]*big.Rat{}
	for k, v := range dp {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := 0
		var best *big.Rat
		for i := 0; i < n; i++ {
			if k.active&(1<<uint(i)) == 0 {
				continue
			}
			q := x134Q(k.success[i], k.draws[i])
			if best == nil || q.Cmp(best) > 0 {
				best = q
				w = 1 << uint(i)
			} else if q.Cmp(best) == 0 {
				w |= 1 << uint(i)
			}
		}
		key := result{k.active, w}
		if _, ok := m[key]; !ok {
			m[key] = x134R(0)
		}
		m[key].Add(m[key], v)
	}
	keys := []result{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].survivors != keys[j].survivors {
			return keys[i].survivors < keys[j].survivors
		}
		return keys[i].winners < keys[j].winners
	})
	rows := []any{}
	total := x134R(0)
	ids := func(mask int) []any {
		v := []any{}
		for i := 0; i < n; i++ {
			if mask&(1<<uint(i)) != 0 {
				v = append(v, int64(i))
			}
		}
		return v
	}
	for _, k := range keys {
		v := m[k]
		total.Add(total, v)
		rows = append(rows, map[string]any{"survivors": ids(k.survivors), "winners": ids(k.winners), "mass": v.RatString()})
	}
	return map[string]any{"outcomes": rows, "total_mass": total.RatString(), "expected_draws": expected.RatString()}, nil
}
func x134Rank(c context.Context, a [][]int64, d int) (int, error) {
	m := x134RatMat(len(a), d)
	for i, r := range a {
		for j, v := range r {
			m[i][j].SetInt64(v)
		}
	}
	rank := 0
	for j := 0; j < d && rank < len(m); j++ {
		if c.Err() != nil {
			return 0, al.Reject(al.Canceled)
		}
		k := rank
		for k < len(m) && m[k][j].Sign() == 0 {
			k++
		}
		if k == len(m) {
			continue
		}
		m[k], m[rank] = m[rank], m[k]
		p := new(big.Rat).Set(m[rank][j])
		for i := rank + 1; i < len(m); i++ {
			f := x134Div(m[i][j], p)
			for z := j; z < d; z++ {
				m[i][z].Sub(m[i][z], x134Mul(f, m[rank][z]))
			}
		}
		rank++
	}
	return rank, nil
}
func x134Augment(c context.Context, in al.Inputs) (any, error) {
	if e := x134Start(c, in, 3); e != nil {
		return nil, e
	}
	contr, e := x134Matrix(in["contrasts"], 1, 16, 0)
	if e != nil {
		return nil, e
	}
	d := len(contr[0])
	base, e := x134Matrix(in["existing"], 0, 32, d)
	if e != nil {
		return nil, e
	}
	a, e := x134A(in["candidates"], 1, 12)
	if e != nil {
		return nil, e
	}
	type candidate struct {
		row  []int64
		cost int64
	}
	cs := []candidate{}
	for _, x := range a {
		r, e := x134Row(x, "row", "cost")
		if e != nil {
			return nil, e
		}
		v, e := x134Ints(r["row"], d, d, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		co, e := x134N(r["cost"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		cs = append(cs, candidate{v, co})
	}
	before, e := x134Rank(c, base, d)
	if e != nil {
		return nil, e
	}
	var best int64 = -1
	bc := 0
	bm := 0
	br := 0
	for mask := 0; mask < 1<<uint(len(cs)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		co := int64(0)
		cnt := 0
		m := append([][]int64{}, base...)
		for i, x := range cs {
			if mask&(1<<uint(i)) != 0 {
				co += x.cost
				cnt++
				m = append(m, x.row)
			}
		}
		if best >= 0 && (co > best || co == best && cnt >= bc) {
			continue
		}
		r, e := x134Rank(c, m, d)
		if e != nil {
			return nil, e
		}
		q, e := x134Rank(c, append(append([][]int64{}, m...), contr...), d)
		if e != nil {
			return nil, e
		}
		if r == q {
			best, bc, bm, br = co, cnt, mask, r
		}
	}
	ids := []any{}
	if best < 0 {
		return map[string]any{"found": false, "cost": nil, "selected": ids, "rank_before": int64(before), "rank_after": nil}, nil
	}
	for i := range cs {
		if bm&(1<<uint(i)) != 0 {
			ids = append(ids, int64(i))
		}
	}
	return map[string]any{"found": true, "cost": best, "selected": ids, "rank_before": int64(before), "rank_after": int64(br)}, nil
}
