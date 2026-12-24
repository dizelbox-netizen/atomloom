package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
)

func registerOptCertWave137(r *al.Registry) error {
	for _, s := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.bounded_integer_linear_program_int", al.Ports{"lower": al.Array, "upper": al.Array, "constraints": al.Records, "objective": al.Array}, o137ILP},
		{"optimization.bounded_integer_biobjective_nondominated_witnesses_int", al.Ports{"lower": al.Array, "upper": al.Array, "constraints": al.Records, "objectives": al.Array}, o137Bi},
		{"optimization.enumerate_minimal_integer_infeasible_constraint_subsets_int", al.Ports{"lower": al.Array, "upper": al.Array, "constraints": al.Records}, o137IIS},
		{"optimization.audit_rational_farkas_infeasibility_certificate_int", al.Ports{"constraints": al.Records, "multipliers": al.Array}, o137Farkas},
		{"optimization.audit_bounded_linear_primal_dual_optimality_certificate_int", al.Ports{"lower": al.Array, "upper": al.Array, "constraints": al.Records, "objective": al.Array, "point": al.Array, "row_dual": al.Array, "lower_dual": al.Array, "upper_dual": al.Array}, o137Dual},
		{"math.audit_total_unimodularity_minor_witness_int", al.Ports{"matrix": al.Array}, o137TU},
		{"optimization.minimum_cost_lower_bounded_directed_circulation_int", al.Ports{"balances": al.Array, "arcs": al.Records}, o137Circulate},
		{"graph.maximum_hoffman_circulation_cut_deficit_int", al.Ports{"balances": al.Array, "arcs": al.Records}, o137Hoffman},
		{"optimization.minimum_cost_generalized_assignment_resource_capacities_int", al.Ports{"capacities": al.Array, "choices": al.Array}, o137Assign},
		{"optimization.minimum_cost_two_stage_finite_scenario_integer_recourse_int", al.Ports{"plans": al.Records, "scenarios": al.Records}, o137Recourse},
		{"optimization.maximum_violated_binary_knapsack_cover_cut_int", al.Ports{"weights": al.Array, "capacity": al.Int, "point": al.Array}, o137Cover},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: s.name, Version: "1.0.0", Inputs: s.ports, Output: al.Object, Effect: al.Pure}, Apply: s.fn}); e != nil {
			return e
		}
	}
	return nil
}
func o137Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func o137N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func o137A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func o137Row(v any, keys ...string) (al.Inputs, error) {
	a, ok := v.(al.Inputs)
	if !ok || len(a) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := a[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return a, nil
}
func o137Ints(v any, lo, hi int, min, max int64) ([]int64, error) {
	a, e := o137A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	x := make([]int64, len(a))
	for i, v := range a {
		x[i], e = o137N(v, min, max)
		if e != nil {
			return nil, e
		}
	}
	return x, nil
}
func o137Wire(x []int64) []any {
	a := make([]any, len(x))
	for i, v := range x {
		a[i] = v
	}
	return a
}
func o137R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func o137Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func o137Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func o137Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func o137Frac(v any, nonneg bool) (*big.Rat, error) {
	r, e := o137Row(v, "numerator", "denominator")
	if e != nil {
		return nil, e
	}
	lo := int64(-1000000)
	if nonneg {
		lo = 0
	}
	n, e := o137N(r["numerator"], lo, 1000000)
	if e != nil {
		return nil, e
	}
	d, e := o137N(r["denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	return new(big.Rat).SetFrac64(n, d), nil
}
func o137Fracs(v any, n int, nonneg bool) ([]*big.Rat, error) {
	a, e := o137A(v, n, n)
	if e != nil {
		return nil, e
	}
	x := make([]*big.Rat, n)
	for i, w := range a {
		x[i], e = o137Frac(w, nonneg)
		if e != nil {
			return nil, e
		}
	}
	return x, nil
}
func o137RW(x []*big.Rat) []any {
	a := make([]any, len(x))
	for i, v := range x {
		a[i] = v.RatString()
	}
	return a
}

type o137Constraint struct {
	a []int64
	b int64
}

func o137Constraints(v any, n, max int) ([]o137Constraint, int, error) {
	a, e := o137A(v, 0, max)
	if e != nil {
		return nil, n, e
	}
	rows := make([]o137Constraint, 0, len(a))
	for _, x := range a {
		r, e := o137Row(x, "coefficients", "rhs")
		if e != nil {
			return nil, n, e
		}
		lo, hi := n, n
		if n == 0 {
			lo, hi = 1, 8
		}
		z, e := o137Ints(r["coefficients"], lo, hi, -1000000, 1000000)
		if e != nil {
			return nil, n, e
		}
		n = len(z)
		b, e := o137N(r["rhs"], -1000000, 1000000)
		if e != nil {
			return nil, n, e
		}
		rows = append(rows, o137Constraint{z, b})
	}
	return rows, n, nil
}
func o137Dot(a, b []int64) int64 {
	s := int64(0)
	for i, x := range a {
		s += x * b[i]
	}
	return s
}
func o137DotR(a []int64, b []*big.Rat) *big.Rat {
	s := o137R(0)
	for i, x := range a {
		s.Add(s, o137Mul(o137R(x), b[i]))
	}
	return s
}
func o137Box(in al.Inputs, max int) ([]int64, []int64, []o137Constraint, error) {
	lo, e := o137Ints(in["lower"], 1, 8, -1000000, 1000000)
	if e != nil {
		return nil, nil, nil, e
	}
	hi, e := o137Ints(in["upper"], len(lo), len(lo), -1000000, 1000000)
	if e != nil {
		return nil, nil, nil, e
	}
	for i, x := range lo {
		if x > hi[i] {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
	}
	r, _, e := o137Constraints(in["constraints"], len(lo), max)
	return lo, hi, r, e
}
func o137Enumerate(c context.Context, lo, hi []int64, fn func([]int64) error) error {
	prod := int64(1)
	for i, x := range lo {
		w := hi[i] - x + 1
		if w > 200000/prod {
			return al.Reject(al.Limit)
		}
		prod *= w
	}
	x := append([]int64{}, lo...)
	for {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if e := fn(x); e != nil {
			return e
		}
		i := len(x) - 1
		for ; i >= 0 && x[i] == hi[i]; i-- {
			x[i] = lo[i]
		}
		if i < 0 {
			break
		}
		x[i]++
	}
	return nil
}
func o137Feasible(rows []o137Constraint, x []int64) bool {
	for _, r := range rows {
		if o137Dot(r.a, x) > r.b {
			return false
		}
	}
	return true
}
func o137ILP(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 4); e != nil {
		return nil, e
	}
	lo, hi, rows, e := o137Box(in, 32)
	if e != nil {
		return nil, e
	}
	obj, e := o137Ints(in["objective"], len(lo), len(lo), -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	found := false
	best := int64(0)
	var w []int64
	feasible := int64(0)
	e = o137Enumerate(c, lo, hi, func(x []int64) error {
		if o137Feasible(rows, x) {
			feasible++
			v := o137Dot(obj, x)
			if !found || v < best {
				found, best = true, v
				w = append([]int64{}, x...)
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if !found {
		return map[string]any{"found": false, "minimum": nil, "point": nil, "feasible_count": feasible}, nil
	}
	return map[string]any{"found": true, "minimum": best, "point": o137Wire(w), "feasible_count": feasible}, nil
}
func o137Bi(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 4); e != nil {
		return nil, e
	}
	lo, hi, rows, e := o137Box(in, 32)
	if e != nil {
		return nil, e
	}
	a, e := o137A(in["objectives"], 2, 2)
	if e != nil {
		return nil, e
	}
	u, e := o137Ints(a[0], len(lo), len(lo), -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	v, e := o137Ints(a[1], len(lo), len(lo), -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	type pair struct{ a, b int64 }
	hits := map[pair][]int64{}
	e = o137Enumerate(c, lo, hi, func(x []int64) error {
		if o137Feasible(rows, x) {
			k := pair{o137Dot(u, x), o137Dot(v, x)}
			if _, ok := hits[k]; !ok {
				if len(hits) >= 8192 {
					return al.Reject(al.Limit)
				}
				hits[k] = append([]int64{}, x...)
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	keys := make([]pair, 0, len(hits))
	for k := range hits {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].a != keys[j].a {
			return keys[i].a < keys[j].a
		}
		return keys[i].b < keys[j].b
	})
	front := []any{}
	var best int64
	for _, k := range keys {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(front) == 0 || k.b < best {
			best = k.b
			front = append(front, map[string]any{"objectives": []any{k.a, k.b}, "point": o137Wire(hits[k])})
		}
	}
	return map[string]any{"found": len(front) > 0, "frontier": front}, nil
}
func o137IIS(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 3); e != nil {
		return nil, e
	}
	lo, hi, rows, e := o137Box(in, 12)
	if e != nil {
		return nil, e
	}
	N := 1 << uint(len(rows))
	good := make([]bool, N)
	e = o137Enumerate(c, lo, hi, func(x []int64) error {
		mask := 0
		for i, r := range rows {
			if o137Dot(r.a, x) <= r.b {
				mask |= 1 << uint(i)
			}
		}
		good[mask] = true
		return nil
	})
	if e != nil {
		return nil, e
	}
	for bit := 1; bit < N; bit <<= 1 {
		for m := 0; m < N; m++ {
			if m&bit == 0 {
				good[m] = good[m] || good[m|bit]
			}
		}
	}
	bad := []any{}
	for m := 1; m < N; m++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if good[m] {
			continue
		}
		minimal := true
		ids := []any{}
		for i := range rows {
			b := 1 << uint(i)
			if m&b != 0 {
				ids = append(ids, int64(i))
				if !good[m^b] {
					minimal = false
				}
			}
		}
		if minimal {
			bad = append(bad, ids)
		}
	}
	return map[string]any{"full_feasible": good[N-1], "minimal_infeasible_subsets": bad}, nil
}
func o137Farkas(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 2); e != nil {
		return nil, e
	}
	rows, n, e := o137Constraints(in["constraints"], 0, 32)
	if e != nil {
		return nil, e
	}
	if n == 0 {
		return nil, al.Reject(al.Invalid)
	}
	y, e := o137Fracs(in["multipliers"], len(rows), true)
	if e != nil {
		return nil, e
	}
	r := make([]*big.Rat, n)
	for i := range r {
		r[i] = o137R(0)
	}
	rhs := o137R(0)
	for i, v := range rows {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		rhs.Add(rhs, o137Mul(y[i], o137R(v.b)))
		for j, a := range v.a {
			r[j].Add(r[j], o137Mul(y[i], o137R(a)))
		}
	}
	zero := true
	for _, x := range r {
		zero = zero && x.Sign() == 0
	}
	return map[string]any{"valid": zero && rhs.Sign() < 0, "lambda_a": o137RW(r), "lambda_b": rhs.RatString()}, nil
}
func o137Dual(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 8); e != nil {
		return nil, e
	}
	lo, hi, rows, e := o137Box(in, 32)
	if e != nil {
		return nil, e
	}
	n := len(lo)
	obj, e := o137Ints(in["objective"], n, n, -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	x, e := o137Fracs(in["point"], n, false)
	if e != nil {
		return nil, e
	}
	y, e := o137Fracs(in["row_dual"], len(rows), true)
	if e != nil {
		return nil, e
	}
	mu, e := o137Fracs(in["lower_dual"], n, true)
	if e != nil {
		return nil, e
	}
	nu, e := o137Fracs(in["upper_dual"], n, true)
	if e != nil {
		return nil, e
	}
	primal, dual, comp := true, true, true
	slack, ls, us, station := []*big.Rat{}, []*big.Rat{}, []*big.Rat{}, []*big.Rat{}
	bound := o137R(0)
	for i, r := range rows {
		v := o137Sub(o137R(r.b), o137DotR(r.a, x))
		slack = append(slack, v)
		primal = primal && v.Sign() >= 0
		comp = comp && o137Mul(y[i], v).Sign() == 0
		bound.Sub(bound, o137Mul(y[i], o137R(r.b)))
	}
	for j := 0; j < n; j++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l := o137Sub(x[j], o137R(lo[j]))
		u := o137Sub(o137R(hi[j]), x[j])
		ls = append(ls, l)
		us = append(us, u)
		primal = primal && l.Sign() >= 0 && u.Sign() >= 0
		comp = comp && o137Mul(mu[j], l).Sign() == 0 && o137Mul(nu[j], u).Sign() == 0
		s := o137Add(o137Sub(o137R(obj[j]), mu[j]), nu[j])
		for i, r := range rows {
			s.Add(s, o137Mul(y[i], o137R(r.a[j])))
		}
		station = append(station, s)
		dual = dual && s.Sign() == 0
		bound.Add(bound, o137Sub(o137Mul(mu[j], o137R(lo[j])), o137Mul(nu[j], o137R(hi[j]))))
	}
	val := o137DotR(obj, x)
	gap := o137Sub(val, bound)
	var proof any
	if dual {
		proof = bound.RatString()
	}
	return map[string]any{"valid": primal && dual && comp && gap.Sign() == 0, "primal_feasible": primal, "dual_feasible": dual, "complementary": comp, "row_slack": o137RW(slack), "lower_slack": o137RW(ls), "upper_slack": o137RW(us), "stationarity": o137RW(station), "primal_objective": val.RatString(), "dual_bound": proof, "algebraic_candidate_bound": bound.RatString(), "algebraic_gap": gap.RatString()}, nil
}
func o137Det(m [][]int64) *big.Int {
	if len(m) == 0 {
		return big.NewInt(1)
	}
	sum := new(big.Int)
	for j, v := range m[0] {
		if v == 0 {
			continue
		}
		sub := make([][]int64, len(m)-1)
		for i := 1; i < len(m); i++ {
			for k, x := range m[i] {
				if k != j {
					sub[i-1] = append(sub[i-1], x)
				}
			}
		}
		z := new(big.Int).Mul(big.NewInt(v), o137Det(sub))
		if j%2 == 0 {
			sum.Add(sum, z)
		} else {
			sum.Sub(sum, z)
		}
	}
	return sum
}
func o137TU(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := o137A(in["matrix"], 1, 6)
	if e != nil {
		return nil, e
	}
	m := [][]int64{}
	n := 0
	for _, v := range a {
		lo, hi := n, n
		if n == 0 {
			lo, hi = 1, 6
		}
		x, e := o137Ints(v, lo, hi, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		n = len(x)
		m = append(m, x)
	}
	tested := int64(0)
	for k := 1; k <= len(m) && k <= n; k++ {
		for r := 1; r < 1<<uint(len(m)); r++ {
			if bits.OnesCount(uint(r)) != k {
				continue
			}
			for s := 1; s < 1<<uint(n); s++ {
				if bits.OnesCount(uint(s)) != k {
					continue
				}
				if c.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				minor := [][]int64{}
				rs, cs := []any{}, []any{}
				for j := 0; j < n; j++ {
					if s&(1<<uint(j)) != 0 {
						cs = append(cs, int64(j))
					}
				}
				for i, v := range m {
					if r&(1<<uint(i)) == 0 {
						continue
					}
					rs = append(rs, int64(i))
					a := []int64{}
					for j, x := range v {
						if s&(1<<uint(j)) != 0 {
							a = append(a, x)
						}
					}
					minor = append(minor, a)
				}
				d := o137Det(minor)
				tested++
				if new(big.Int).Abs(d).Cmp(big.NewInt(1)) > 0 {
					return map[string]any{"totally_unimodular": false, "tested_minors": tested, "witness": map[string]any{"rows": rs, "columns": cs, "determinant": d.String()}}, nil
				}
			}
		}
	}
	return map[string]any{"totally_unimodular": true, "tested_minors": tested, "witness": nil}, nil
}

type o137Arc struct {
	from, to     int
	lo, hi, cost int64
}

func o137Network(in al.Inputs, cost bool) ([]int64, []o137Arc, error) {
	b, e := o137Ints(in["balances"], 1, 12, -1000000, 1000000)
	if e != nil {
		return nil, nil, e
	}
	sum := int64(0)
	for _, x := range b {
		sum += x
	}
	if sum != 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	a, e := o137A(in["arcs"], 0, 24)
	if e != nil {
		return nil, nil, e
	}
	out := []o137Arc{}
	for _, x := range a {
		keys := []string{"from", "to", "lower", "upper"}
		if cost {
			keys = append(keys, "cost")
		}
		r, e := o137Row(x, keys...)
		if e != nil {
			return nil, nil, e
		}
		i, e := o137N(r["from"], 0, int64(len(b)-1))
		if e != nil {
			return nil, nil, e
		}
		j, e := o137N(r["to"], 0, int64(len(b)-1))
		if e != nil {
			return nil, nil, e
		}
		l, e := o137N(r["lower"], 0, 1000000)
		if e != nil {
			return nil, nil, e
		}
		h, e := o137N(r["upper"], 0, 1000000)
		if e != nil {
			return nil, nil, e
		}
		if l > h {
			return nil, nil, al.Reject(al.Invalid)
		}
		co := int64(0)
		if cost {
			co, e = o137N(r["cost"], -1000000, 1000000)
			if e != nil {
				return nil, nil, e
			}
		}
		out = append(out, o137Arc{int(i), int(j), l, h, co})
	}
	return b, out, nil
}
func o137Circulate(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 2); e != nil {
		return nil, e
	}
	b, a, e := o137Network(in, true)
	if e != nil {
		return nil, e
	}
	lo, hi := []int64{}, []int64{}
	for _, r := range a {
		lo = append(lo, r.lo)
		hi = append(hi, r.hi)
	}
	found := false
	var best int64
	var witness []int64
	e = o137Enumerate(c, lo, hi, func(x []int64) error {
		balance := make([]int64, len(b))
		co := int64(0)
		for i, r := range a {
			balance[r.from] += x[i]
			balance[r.to] -= x[i]
			co += x[i] * r.cost
		}
		for i, v := range balance {
			if b[i] != v {
				return nil
			}
		}
		if !found || co < best {
			found, best = true, co
			witness = append([]int64{}, x...)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if !found {
		return map[string]any{"found": false, "cost": nil, "flows": nil}, nil
	}
	return map[string]any{"found": true, "cost": best, "flows": o137Wire(witness)}, nil
}
func o137Hoffman(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 2); e != nil {
		return nil, e
	}
	b, a, e := o137Network(in, false)
	if e != nil {
		return nil, e
	}
	best, wb, wu, wl := int64(0), int64(0), int64(0), int64(0)
	w := 0
	for mask := 0; mask < 1<<uint(len(b)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		nb, u, l := int64(0), int64(0), int64(0)
		for i, x := range b {
			if mask&(1<<uint(i)) != 0 {
				nb += x
			}
		}
		for _, r := range a {
			f, t := mask&(1<<uint(r.from)) != 0, mask&(1<<uint(r.to)) != 0
			if f && !t {
				u += r.hi
			}
			if !f && t {
				l += r.lo
			}
		}
		d := nb - u + l
		if d > best {
			best, w, wb, wu, wl = d, mask, nb, u, l
		}
	}
	ids := []any{}
	for i := range b {
		if w&(1<<uint(i)) != 0 {
			ids = append(ids, int64(i))
		}
	}
	return map[string]any{"feasible_cut_conditions": best == 0, "maximum_deficit": best, "subset": ids, "balance_sum": wb, "outgoing_upper": wu, "incoming_lower": wl}, nil
}
func o137Assign(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 2); e != nil {
		return nil, e
	}
	capacity, e := o137Ints(in["capacities"], 1, 8, 0, 1000000)
	if e != nil {
		return nil, e
	}
	a, e := o137A(in["choices"], 1, 12)
	if e != nil {
		return nil, e
	}
	type choice struct {
		machine   int64
		use, cost int64
	}
	jobs := [][]choice{}
	for _, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := o137A(v, len(capacity), len(capacity))
		if e != nil {
			return nil, e
		}
		opts := []choice{}
		for j, x := range r {
			if x == nil {
				continue
			}
			z, e := o137Row(x, "resource", "cost")
			if e != nil {
				return nil, e
			}
			u, e := o137N(z["resource"], 0, 1000000)
			if e != nil {
				return nil, e
			}
			co, e := o137N(z["cost"], -1000000, 1000000)
			if e != nil {
				return nil, e
			}
			opts = append(opts, choice{int64(j), u, co})
		}
		jobs = append(jobs, opts)
	}
	// Validate every job before checking the full Cartesian product: one
	// empty choice row makes that product zero regardless of large prefixes.
	prod := int64(1)
	for _, opts := range jobs {
		if len(opts) == 0 {
			prod = 0
			break
		}
	}
	if prod != 0 {
		for _, opts := range jobs {
			if int64(len(opts)) > 200000/prod {
				return nil, al.Reject(al.Limit)
			}
			prod *= int64(len(opts))
		}
	}
	found := false
	best := int64(0)
	var witness, usage []int64
	used := make([]int64, len(capacity))
	work := 0
	var rec func(int, int64, []int64) error
	rec = func(i int, co int64, path []int64) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		work++
		if work > 1000000 {
			return al.Reject(al.Limit)
		}
		if i == len(jobs) {
			if !found || co < best {
				found, best = true, co
				witness = append([]int64{}, path...)
				usage = append([]int64{}, used...)
			}
			return nil
		}
		for _, v := range jobs[i] {
			j := v.machine
			if used[j]+v.use > capacity[j] {
				continue
			}
			used[j] += v.use
			if e := rec(i+1, co+v.cost, append(path, j)); e != nil {
				return e
			}
			used[j] -= v.use
		}
		return nil
	}
	if prod != 0 {
		if e := rec(0, 0, nil); e != nil {
			return nil, e
		}
	}
	if !found {
		return map[string]any{"found": false, "cost": nil, "assignment": nil, "resource_used": nil}, nil
	}
	return map[string]any{"found": true, "cost": best, "assignment": o137Wire(witness), "resource_used": o137Wire(usage)}, nil
}
func o137Recourse(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 2); e != nil {
		return nil, e
	}
	a, e := o137A(in["plans"], 1, 64)
	if e != nil {
		return nil, e
	}
	type plan struct {
		capacities []int64
		cost       int64
	}
	plans := []plan{}
	d := 0
	for _, x := range a {
		r, e := o137Row(x, "capacity", "cost")
		if e != nil {
			return nil, e
		}
		lo, hi := d, d
		if d == 0 {
			lo, hi = 1, 8
		}
		cap, e := o137Ints(r["capacity"], lo, hi, 0, 1000000)
		if e != nil {
			return nil, e
		}
		d = len(cap)
		co, e := o137N(r["cost"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		plans = append(plans, plan{cap, co})
	}
	a, e = o137A(in["scenarios"], 1, 32)
	if e != nil {
		return nil, e
	}
	type scenario struct {
		prob *big.Rat
		opts []plan
	}
	sc := []scenario{}
	total := o137R(0)
	for _, x := range a {
		r, e := o137Row(x, "probability", "options")
		if e != nil {
			return nil, e
		}
		p, e := o137Frac(r["probability"], true)
		if e != nil {
			return nil, e
		}
		if p.Sign() <= 0 || p.Cmp(o137R(1)) > 0 {
			return nil, al.Reject(al.Invalid)
		}
		total.Add(total, p)
		b, e := o137A(r["options"], 1, 64)
		if e != nil {
			return nil, e
		}
		opts := []plan{}
		for _, y := range b {
			z, e := o137Row(y, "required", "cost")
			if e != nil {
				return nil, e
			}
			v, e := o137Ints(z["required"], d, d, 0, 1000000)
			if e != nil {
				return nil, e
			}
			co, e := o137N(z["cost"], -1000000, 1000000)
			if e != nil {
				return nil, e
			}
			opts = append(opts, plan{v, co})
		}
		sc = append(sc, scenario{p, opts})
	}
	if total.Cmp(o137R(1)) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	var best *big.Rat
	var selected any
	var witness []any
	evidence := []any{}
	for i, p := range plans {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		obj := o137R(p.cost)
		chosen := []any{}
		ok := true
		for _, s := range sc {
			idx := -1
			var co int64
			for j, x := range s.opts {
				fit := true
				for k, v := range x.capacities {
					fit = fit && v <= p.capacities[k]
				}
				if fit && (idx < 0 || x.cost < co) {
					idx, co = j, x.cost
				}
			}
			if idx < 0 {
				chosen = append(chosen, nil)
				ok = false
			} else {
				chosen = append(chosen, int64(idx))
				obj.Add(obj, o137Mul(s.prob, o137R(co)))
			}
		}
		var v any
		if ok {
			v = obj.RatString()
			if best == nil || obj.Cmp(best) < 0 {
				best = obj
				selected = int64(i)
				witness = chosen
			}
		}
		evidence = append(evidence, map[string]any{"plan": int64(i), "feasible": ok, "expected_total_cost": v, "recourse": chosen})
	}
	var minimum any
	var decisions any
	if best != nil {
		minimum = best.RatString()
		decisions = witness
	}
	return map[string]any{"found": best != nil, "plan": selected, "minimum_expected_cost": minimum, "recourse": decisions, "plans": evidence}, nil
}
func o137Cover(c context.Context, in al.Inputs) (any, error) {
	if e := o137Start(c, in, 3); e != nil {
		return nil, e
	}
	w, e := o137Ints(in["weights"], 1, 18, 1, 1000000)
	if e != nil {
		return nil, e
	}
	cap, e := o137N(in["capacity"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	x, e := o137Fracs(in["point"], len(w), true)
	if e != nil {
		return nil, e
	}
	for _, v := range x {
		if v.Cmp(o137R(1)) > 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	load := o137DotR(w, x)
	if load.Cmp(o137R(cap)) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	best := o137R(0)
	wm := 0
	ww := int64(0)
	for mask := 1; mask < 1<<uint(len(w)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		weight := int64(0)
		minimum := int64(1000001)
		count := int64(0)
		for i, v := range w {
			if mask&(1<<uint(i)) != 0 {
				weight += v
				count++
				if v < minimum {
					minimum = v
				}
			}
		}
		if weight <= cap || weight-minimum > cap {
			continue
		}
		lhs := o137R(0)
		for i, v := range x {
			if mask&(1<<uint(i)) != 0 {
				lhs.Add(lhs, v)
			}
		}
		viol := o137Sub(lhs, o137R(count-1))
		if viol.Cmp(best) > 0 {
			best, wm, ww = viol, mask, weight
		}
	}
	ids := []any{}
	for i := range w {
		if wm&(1<<uint(i)) != 0 {
			ids = append(ids, int64(i))
		}
	}
	var bound any
	var weight any
	if wm != 0 {
		bound = int64(len(ids) - 1)
		weight = ww
	}
	return map[string]any{"found": wm != 0, "violation": best.RatString(), "cover": ids, "rhs": bound, "cover_weight": weight, "fractional_load": load.RatString()}, nil
}
