package std

import (
	"context"
	"encoding/json"
	"math/big"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerFiniteGameWave63(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"math.solve_zero_sum_game_exact_int", al.Ports{"payoffs": al.Array}, w63ZeroSum},
		{"math.audit_pure_nash_profiles_int", al.Ports{"row_payoffs": al.Array, "column_payoffs": al.Array}, w63Nash},
		{"math.eliminate_strict_pure_dominance_int", al.Ports{"row_payoffs": al.Array, "column_payoffs": al.Array}, w63Dominance},
		{"math.maximize_correlated_equilibrium_welfare_int", al.Ports{"row_payoffs": al.Array, "column_payoffs": al.Array}, w63Correlated},
		{"math.audit_mixed_strategy_regret_int", al.Ports{"row_payoffs": al.Array, "column_payoffs": al.Array, "row_weights": al.Array, "column_weights": al.Array}, w63Regret},
		{"math.cooperative_shapley_allocation_int", al.Ports{"coalition_values": al.Array}, w63Shapley},
		{"math.audit_cooperative_core_allocation_int", al.Ports{"coalition_values": al.Array, "allocation": al.Array}, w63Core},
		{"math.minimum_nonnegative_least_core_slack_int", al.Ports{"coalition_values": al.Array}, w63LeastCore},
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
func w63R(n int64) *big.Rat         { return new(big.Rat).SetInt64(n) }
func w63Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func w63Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func w63Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func w63Neg(a *big.Rat) *big.Rat    { return new(big.Rat).Neg(a) }
func w63Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w63Mat(v any) ([][]*big.Rat, error) {
	rows, e := w63Array(v, 6)
	if e != nil {
		return nil, e
	}
	out := [][]*big.Rat{}
	n := 0
	for _, v := range rows {
		a, e := w63Array(v, 6)
		if e != nil {
			return nil, e
		}
		if n == 0 {
			n = len(a)
		} else if len(a) != n {
			return nil, al.Reject(al.Invalid)
		}
		row := []*big.Rat{}
		for _, x := range a {
			v, ok := x.(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			row = append(row, w63R(v))
		}
		out = append(out, row)
	}
	return out, nil
}
func w63Pair(in al.Inputs) ([][]*big.Rat, [][]*big.Rat, error) {
	a, e := w63Mat(in["row_payoffs"])
	if e != nil {
		return nil, nil, e
	}
	b, e := w63Mat(in["column_payoffs"])
	if e != nil {
		return nil, nil, e
	}
	if len(a) != len(b) || len(a[0]) != len(b[0]) {
		return nil, nil, al.Reject(al.Invalid)
	}
	return a, b, nil
}
func w63Vec(n int) []*big.Rat {
	v := make([]*big.Rat, n)
	for i := range v {
		v[i] = new(big.Rat)
	}
	return v
}
func w63Texts(v []*big.Rat) []any {
	out := []any{}
	for _, x := range v {
		out = append(out, x.RatString())
	}
	return out
}
func w63Ord(v []int) []any {
	out := []any{}
	for _, x := range v {
		out = append(out, int64(x))
	}
	return out
}
func w63Dot(a, b []*big.Rat) *big.Rat {
	v := new(big.Rat)
	for i, x := range a {
		v.Add(v, w63Mul(x, b[i]))
	}
	return v
}
func w63Lex(a, b []*big.Rat) bool {
	for i, x := range a {
		c := x.Cmp(b[i])
		if c != 0 {
			return c < 0
		}
	}
	return false
}

type w63Constraint struct {
	a []*big.Rat
	b *big.Rat
} // dot(a,x)>=b
// Solve square rational equations by Gauss-Jordan, never mutate inputs.
// Singular active sets are skipped rather than treated as invalid.
func w63Solve(rows []w63Constraint) ([]*big.Rat, bool) {
	n := len(rows)
	m := make([][]*big.Rat, n)
	for i, r := range rows {
		m[i] = w63Vec(n + 1)
		for j, a := range r.a {
			m[i][j].Set(a)
		}
		m[i][n].Set(r.b)
	}
	for j := 0; j < n; j++ {
		k := j
		for k < n && m[k][j].Sign() == 0 {
			k++
		}
		if k == n {
			return nil, false
		}
		m[j], m[k] = m[k], m[j]
		pivot := new(big.Rat).Set(m[j][j])
		for c := j; c <= n; c++ {
			m[j][c].Quo(m[j][c], pivot)
		}
		for i := 0; i < n; i++ {
			if i == j || m[i][j].Sign() == 0 {
				continue
			}
			factor := new(big.Rat).Set(m[i][j])
			for c := j; c <= n; c++ {
				m[i][c].Sub(m[i][c], w63Mul(factor, m[j][c]))
			}
		}
	}
	x := w63Vec(n)
	for i := range x {
		x[i].Set(m[i][n])
	}
	return x, true
}

// Enumerate vertices with one fixed equality plus n-1 active inequalities.
// The callers' bounded feasible polyhedra have an attained optimum at a
// vertex, including the epigraph/hypograph unbounded only away from optimum.
func w63Vertices(ctx context.Context, equality w63Constraint, cons []w63Constraint, objective []*big.Rat, maximize bool) ([]*big.Rat, *big.Rat, error) {
	n := len(equality.a)
	active := []w63Constraint{equality}
	var best []*big.Rat
	var score *big.Rat
	work := 0
	var dfs func(int) error
	dfs = func(start int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(active) == n {
			work++
			if work > 20000 {
				return al.Reject(al.Limit)
			}
			x, ok := w63Solve(active)
			if !ok {
				return nil
			}
			for _, c := range cons {
				if w63Dot(c.a, x).Cmp(c.b) < 0 {
					return nil
				}
			}
			v := w63Dot(objective, x)
			if best == nil || maximize && v.Cmp(score) > 0 || !maximize && v.Cmp(score) < 0 || v.Cmp(score) == 0 && w63Lex(x, best) {
				best = x
				score = v
			}
			return nil
		}
		for i := start; i <= len(cons)-(n-len(active)); i++ {
			active = append(active, cons[i])
			if e := dfs(i + 1); e != nil {
				return e
			}
			active = active[:len(active)-1]
		}
		return nil
	}
	if e := dfs(0); e != nil {
		return nil, nil, e
	}
	if best == nil {
		return nil, nil, al.Reject(al.Invalid)
	}
	return best, score, nil
}
func w63Nonnegative(n, count int) []w63Constraint {
	out := []w63Constraint{}
	for i := 0; i < count; i++ {
		v := w63Vec(n)
		v[i] = w63R(1)
		out = append(out, w63Constraint{v, w63R(0)})
	}
	return out
}
func w63Total(n, count int, total *big.Rat) w63Constraint {
	v := w63Vec(n)
	for i := 0; i < count; i++ {
		v[i] = w63R(1)
	}
	return w63Constraint{v, total}
}
func w63RowSolve(ctx context.Context, a [][]*big.Rat) ([]*big.Rat, *big.Rat, error) {
	n, m := len(a), len(a[0])
	d := n + 1
	cons := w63Nonnegative(d, n)
	for j := 0; j < m; j++ {
		v := w63Vec(d)
		for i := 0; i < n; i++ {
			v[i] = a[i][j]
		}
		v[n] = w63R(-1)
		cons = append(cons, w63Constraint{v, w63R(0)})
	}
	obj := w63Vec(d)
	obj[n] = w63R(1)
	x, v, e := w63Vertices(ctx, w63Total(d, n, w63R(1)), cons, obj, true)
	if e != nil {
		return nil, nil, e
	}
	return x[:n], v, nil
}
func w63ZeroSum(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w63Mat(in["payoffs"])
	if e != nil {
		return nil, e
	}
	p, v, e := w63RowSolve(ctx, a)
	if e != nil {
		return nil, e
	}
	b := make([][]*big.Rat, len(a[0]))
	for j := range b {
		b[j] = w63Vec(len(a))
		for i := range a {
			b[j][i] = w63Neg(a[i][j])
		}
	}
	q, u, e := w63RowSolve(ctx, b)
	if e != nil {
		return nil, e
	}
	if v.Cmp(w63Neg(u)) != 0 {
		return nil, al.Reject(al.Failed)
	}
	return al.Inputs{"value": v.RatString(), "row_strategy": w63Texts(p), "column_strategy": w63Texts(q)}, nil
}
func w63Nash(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := w63Pair(in)
	if e != nil {
		return nil, e
	}
	n, m := len(a), len(a[0])
	equilibria, pareto := []any{}, []any{}
	for i := 0; i < n; i++ {
		for j := 0; j < m; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			nr, nc, eff := true, true, true
			for x := 0; x < n; x++ {
				if a[x][j].Cmp(a[i][j]) > 0 {
					nr = false
				}
			}
			for y := 0; y < m; y++ {
				if b[i][y].Cmp(b[i][j]) > 0 {
					nc = false
				}
			}
			for x := 0; x < n; x++ {
				for y := 0; y < m; y++ {
					u, v := a[x][y].Cmp(a[i][j]), b[x][y].Cmp(b[i][j])
					if u >= 0 && v >= 0 && (u > 0 || v > 0) {
						eff = false
					}
				}
			}
			profile := al.Inputs{"row": int64(i), "column": int64(j), "row_payoff": a[i][j].Num().Int64(), "column_payoff": b[i][j].Num().Int64()}
			if eff {
				pareto = append(pareto, profile)
			}
			if nr && nc {
				equilibria = append(equilibria, al.Inputs{"row": int64(i), "column": int64(j), "row_payoff": a[i][j].Num().Int64(), "column_payoff": b[i][j].Num().Int64(), "pure_pareto_efficient": eff})
			}
		}
	}
	return al.Inputs{"pure_equilibria": equilibria, "pure_pareto_profiles": pareto}, nil
}
func w63Dominance(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := w63Pair(in)
	if e != nil {
		return nil, e
	}
	rs := []int{}
	cs := []int{}
	for i := range a {
		rs = append(rs, i)
	}
	for j := range a[0] {
		cs = append(cs, j)
	}
	rounds := []any{}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		rr, cc := []int{}, []int{}
		rd, cd := []any{}, []any{}
		for _, i := range rs {
			dom := -1
			for _, j := range rs {
				if i == j {
					continue
				}
				yes := true
				for _, c := range cs {
					if a[j][c].Cmp(a[i][c]) <= 0 {
						yes = false
						break
					}
				}
				if yes {
					dom = j
					break
				}
			}
			if dom < 0 {
				rr = append(rr, i)
			} else {
				rd = append(rd, al.Inputs{"strategy": int64(i), "dominated_by": int64(dom)})
			}
		}
		for _, i := range cs {
			dom := -1
			for _, j := range cs {
				if i == j {
					continue
				}
				yes := true
				for _, r := range rs {
					if b[r][j].Cmp(b[r][i]) <= 0 {
						yes = false
						break
					}
				}
				if yes {
					dom = j
					break
				}
			}
			if dom < 0 {
				cc = append(cc, i)
			} else {
				cd = append(cd, al.Inputs{"strategy": int64(i), "dominated_by": int64(dom)})
			}
		}
		if len(rd) == 0 && len(cd) == 0 {
			break
		}
		if len(rr) == 0 || len(cc) == 0 {
			return nil, al.Reject(al.Failed)
		}
		rounds = append(rounds, al.Inputs{"rows": rd, "columns": cd})
		rs, cs = rr, cc
	}
	return al.Inputs{"remaining_rows": w63Ord(rs), "remaining_columns": w63Ord(cs), "rounds": rounds}, nil
}
func w63Correlated(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := w63Pair(in)
	if e != nil {
		return nil, e
	}
	n, m := len(a), len(a[0])
	d := n * m
	if d > 6 {
		return nil, al.Reject(al.Limit)
	}
	// Constraint count can be excessive for degenerate 1x6 games, despite d=6.
	// Restrict each side at most 3; 2x3 has 6 nonnegative + 8 incentives.
	if n > 3 || m > 3 {
		return nil, al.Reject(al.Limit)
	}
	cons := w63Nonnegative(d, d)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if i == j {
				continue
			}
			v := w63Vec(d)
			for c := 0; c < m; c++ {
				v[i*m+c] = w63Sub(a[i][c], a[j][c])
			}
			cons = append(cons, w63Constraint{v, w63R(0)})
		}
	}
	for i := 0; i < m; i++ {
		for j := 0; j < m; j++ {
			if i == j {
				continue
			}
			v := w63Vec(d)
			for r := 0; r < n; r++ {
				v[r*m+i] = w63Sub(b[r][i], b[r][j])
			}
			cons = append(cons, w63Constraint{v, w63R(0)})
		}
	}
	u, v, obj := w63Vec(d), w63Vec(d), w63Vec(d)
	for i := 0; i < n; i++ {
		for j := 0; j < m; j++ {
			k := i*m + j
			u[k] = a[i][j]
			v[k] = b[i][j]
			obj[k] = w63Add(u[k], v[k])
		}
	}
	x, score, e := w63Vertices(ctx, w63Total(d, d, w63R(1)), cons, obj, true)
	if e != nil {
		return nil, e
	}
	joint := []any{}
	for i := 0; i < n; i++ {
		joint = append(joint, w63Texts(x[i*m:(i+1)*m]))
	}
	return al.Inputs{"joint_strategy": joint, "row_payoff": w63Dot(u, x).RatString(), "column_payoff": w63Dot(v, x).RatString(), "welfare": score.RatString()}, nil
}
func w63Weights(v any, n int) ([]*big.Rat, error) {
	a, e := w63Array(v, n)
	if e != nil {
		return nil, e
	}
	if len(a) != n {
		return nil, al.Reject(al.Invalid)
	}
	raw := w63Vec(n)
	sum := new(big.Rat)
	for i, x := range a {
		n, ok := x.(int64)
		if !ok || n < 0 {
			return nil, al.Reject(al.Invalid)
		}
		raw[i] = w63R(n)
		sum.Add(sum, raw[i])
	}
	if sum.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	for i := range raw {
		raw[i] = new(big.Rat).Quo(raw[i], sum)
	}
	return raw, nil
}
func w63Regret(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := w63Pair(in)
	if e != nil {
		return nil, e
	}
	n, m := len(a), len(a[0])
	p, e := w63Weights(in["row_weights"], n)
	if e != nil {
		return nil, e
	}
	q, e := w63Weights(in["column_weights"], m)
	if e != nil {
		return nil, e
	}
	row, col := w63Vec(n), w63Vec(m)
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := 0; j < m; j++ {
			row[i].Add(row[i], w63Mul(a[i][j], q[j]))
			col[j].Add(col[j], w63Mul(b[i][j], p[i]))
		}
	}
	detail := func(values, weights []*big.Rat) al.Inputs {
		actual := w63Dot(values, weights)
		best := values[0]
		for _, v := range values {
			if v.Cmp(best) > 0 {
				best = v
			}
		}
		inds := []int{}
		for i, v := range values {
			if v.Cmp(best) == 0 {
				inds = append(inds, i)
			}
		}
		return al.Inputs{"strategy": w63Texts(weights), "pure_deviation_payoffs": w63Texts(values), "expected_payoff": actual.RatString(), "best_responses": w63Ord(inds), "regret": w63Sub(best, actual).RatString()}
	}
	r, c := detail(row, p), detail(col, q)
	return al.Inputs{"row": r, "column": c, "is_nash": r["regret"] == "0" && c["regret"] == "0"}, nil
}
func w63Coalitions(v any, capPlayers int) ([]*big.Rat, int, error) {
	a, e := w63Array(v, 1<<capPlayers)
	if e != nil {
		return nil, 0, e
	}
	n := 0
	for 1<<n < len(a) {
		n++
	}
	if 1<<n != len(a) || n < 2 {
		return nil, 0, al.Reject(al.Invalid)
	}
	out := []*big.Rat{}
	for _, x := range a {
		v, ok := x.(int64)
		if !ok {
			return nil, 0, al.Reject(al.Invalid)
		}
		out = append(out, w63R(v))
	}
	if out[0].Sign() != 0 {
		return nil, 0, al.Reject(al.Invalid)
	}
	return out, n, nil
}
func w63Members(mask, n int) []any {
	out := []any{}
	for i := 0; i < n; i++ {
		if mask&(1<<i) != 0 {
			out = append(out, int64(i))
		}
	}
	return out
}
func w63Count(x int) int {
	n := 0
	for x > 0 {
		x &= x - 1
		n++
	}
	return n
}
func w63Fact(n int) *big.Int {
	v := big.NewInt(1)
	for i := 2; i <= n; i++ {
		v.Mul(v, big.NewInt(int64(i)))
	}
	return v
}
func w63Shapley(ctx context.Context, in al.Inputs) (any, error) {
	v, n, e := w63Coalitions(in["coalition_values"], 10)
	if e != nil {
		return nil, e
	}
	allocation := w63Vec(n)
	nf := w63Fact(n)
	coeff := make([]*big.Rat, n)
	for s := 0; s < n; s++ {
		coeff[s] = new(big.Rat).SetFrac(new(big.Int).Mul(w63Fact(s), w63Fact(n-1-s)), nf)
	}
	for i := 0; i < n; i++ {
		for mask := 0; mask < len(v); mask++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if mask&(1<<i) != 0 {
				continue
			}
			allocation[i].Add(allocation[i], w63Mul(coeff[w63Count(mask)], w63Sub(v[mask|1<<i], v[mask])))
		}
	}
	return al.Inputs{"allocation": w63Texts(allocation), "grand_value": v[len(v)-1].RatString()}, nil
}
func w63ParseRational(v any) (*big.Rat, error) {
	s, ok := v.(string)
	if !ok || len(s) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return nil, al.Reject(al.Limit)
	}
	// No decimal, exponent or base prefixes; canonical reduced RatString only.
	for _, x := range s {
		if !(x >= '0' && x <= '9' || x == '-' || x == '/') {
			return nil, al.Reject(al.Invalid)
		}
	}
	if strings.Count(s, "/") > 1 {
		return nil, al.Reject(al.Invalid)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.RatString() != s {
		return nil, al.Reject(al.Invalid)
	}
	return r, nil
}
func w63Allocation(v any, n int) ([]*big.Rat, error) {
	a, e := w63Array(v, n)
	if e != nil {
		return nil, e
	}
	if len(a) != n {
		return nil, al.Reject(al.Invalid)
	}
	out := []*big.Rat{}
	for _, x := range a {
		r, e := w63ParseRational(x)
		if e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, nil
}
func w63CoreReport(ctx context.Context, v []*big.Rat, n int, allocation []*big.Rat) (al.Inputs, error) {
	sum := new(big.Rat)
	for _, x := range allocation {
		sum.Add(sum, x)
	}
	gap := w63Sub(v[len(v)-1], sum)
	blocks := []any{}
	var greatest *big.Rat
	for mask := 1; mask < len(v)-1; mask++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := new(big.Rat)
		for i := 0; i < n; i++ {
			if mask&(1<<i) != 0 {
				s.Add(s, allocation[i])
			}
		}
		excess := w63Sub(v[mask], s)
		if greatest == nil || excess.Cmp(greatest) > 0 {
			greatest = excess
		}
		if excess.Sign() > 0 {
			blocks = append(blocks, al.Inputs{"mask": int64(mask), "members": w63Members(mask, n), "excess": excess.RatString()})
		}
	}
	result := al.Inputs{"allocation": w63Texts(allocation), "grand_value": v[len(v)-1].RatString(), "allocation_sum": sum.RatString(), "efficiency_gap": gap.RatString(), "maximum_proper_excess": greatest.RatString(), "blocking_coalitions": blocks, "in_core": gap.Sign() == 0 && len(blocks) == 0}
	wire, e := json.Marshal(result)
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(wire) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	return result, nil
}
func w63Core(ctx context.Context, in al.Inputs) (any, error) {
	v, n, e := w63Coalitions(in["coalition_values"], 10)
	if e != nil {
		return nil, e
	}
	a, e := w63Allocation(in["allocation"], n)
	if e != nil {
		return nil, e
	}
	return w63CoreReport(ctx, v, n, a)
}
func w63LeastCore(ctx context.Context, in al.Inputs) (any, error) {
	v, n, e := w63Coalitions(in["coalition_values"], 4)
	if e != nil {
		return nil, e
	}
	grand := v[len(v)-1]
	if grand.Sign() < 0 {
		return nil, al.Reject(al.Invalid)
	}
	d := n + 1
	cons := w63Nonnegative(d, d)
	for mask := 1; mask < len(v)-1; mask++ {
		a := w63Vec(d)
		for i := 0; i < n; i++ {
			if mask&(1<<i) != 0 {
				a[i] = w63R(1)
			}
		}
		a[n] = w63R(1)
		cons = append(cons, w63Constraint{a, v[mask]})
	}
	obj := w63Vec(d)
	obj[n] = w63R(1)
	x, eps, e := w63Vertices(ctx, w63Total(d, n, grand), cons, obj, false)
	if e != nil {
		return nil, e
	}
	core, e := w63CoreReport(ctx, v, n, x[:n])
	if e != nil {
		return nil, e
	}
	return al.Inputs{"allocation": w63Texts(x[:n]), "epsilon": eps.RatString(), "core_audit": core}, nil
}
