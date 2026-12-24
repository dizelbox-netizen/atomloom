package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

func registerNumericalWave122(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"math.monotone_pchip_cubic_segments_int", al.Ports{"points": al.Records}, n122PCHIP},
		{"math.moment_matching_quadrature_weights_int", al.Ports{"nodes": al.Array, "moments": al.Records}, n122Quadrature},
		{"math.richardson_geometric_extrapolation_table_int", al.Ports{"samples": al.Array, "ratio": al.Int, "order": al.Int}, n122Richardson},
		{"math.polynomial_interval_newton_contractor_int", al.Ports{"coefficients": al.Array, "lower": al.Int, "upper": al.Int}, n122Newton},
		{"metrics.finite_minimax_polynomial_approximation_int", al.Ports{"points": al.Records, "degree": al.Int}, n122Minimax},
		{"optimization.affine_parameter_lower_envelope_int", al.Ports{"lines": al.Records, "lower": al.Int, "upper": al.Int}, n122Envelope},
		{"optimization.minimum_worst_affine_parameter_regret_int", al.Ports{"lines": al.Records, "lower": al.Int, "upper": al.Int}, n122Regret},
		{"design.morris_declared_trajectory_effects_int", al.Ports{"trajectories": al.Array}, n122Morris},
		{"design.balanced_product_grid_sobol_components_int", al.Ports{"levels": al.Array, "responses": al.Array}, n122Sobol},
		{"design.weighted_dependent_explained_variance_shapley_int", al.Ports{"rows": al.Records}, n122Shapley},
		{"optimization.finite_grid_coordinate_descent_trace_int", al.Ports{"levels": al.Array, "objective": al.Array, "initial": al.Array, "max_sweeps": al.Int}, n122Coordinate},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func n122Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func n122Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func n122N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func n122Array(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func n122Ints(v any, min, max int, lo, hi int64) ([]int64, error) {
	a, e := n122Array(v, min, max)
	if e != nil {
		return nil, e
	}
	out := make([]int64, len(a))
	for i, x := range a {
		out[i], e = n122N(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return out, nil
}
func n122Row(v any, keys ...string) (al.Inputs, error) {
	x, ok := v.(al.Inputs)
	if !ok || len(x) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := x[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return x, nil
}
func n122R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func n122Q(n, d int64) *big.Rat      { return new(big.Rat).SetFrac64(n, d) }
func n122Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func n122Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func n122Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func n122Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func n122Abs(a *big.Rat) *big.Rat    { return new(big.Rat).Abs(a) }
func n122Sq(a *big.Rat) *big.Rat     { return n122Mul(a, a) }
func n122Wire(a []*big.Rat) []any {
	out := make([]any, len(a))
	for i, v := range a {
		out[i] = v.RatString()
	}
	return out
}
func n122Min(a, b *big.Rat) *big.Rat {
	if a.Cmp(b) < 0 {
		return a
	}
	return b
}
func n122Max(a, b *big.Rat) *big.Rat {
	if a.Cmp(b) > 0 {
		return a
	}
	return b
}
func n122Points(v any, min, max int, bound int64) ([]int64, []int64, error) {
	a, e := n122Array(v, min, max)
	if e != nil {
		return nil, nil, e
	}
	x, y := []int64{}, []int64{}
	for _, item := range a {
		m, e := n122Row(item, "x", "y")
		if e != nil {
			return nil, nil, e
		}
		u, e := n122N(m["x"], -bound, bound)
		if e != nil {
			return nil, nil, e
		}
		w, e := n122N(m["y"], -bound, bound)
		if e != nil {
			return nil, nil, e
		}
		if len(x) > 0 && u <= x[len(x)-1] {
			return nil, nil, al.Reject(al.Invalid)
		}
		x = append(x, u)
		y = append(y, w)
	}
	return x, y, nil
}
func n122PCHIP(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 1); e != nil {
		return nil, e
	}
	x, y, e := n122Points(in["points"], 2, 64, 1000000)
	if e != nil {
		return nil, e
	}
	n := len(x)
	h := make([]int64, n-1)
	d := make([]*big.Rat, n-1)
	m := make([]*big.Rat, n)
	for i := range h {
		h[i] = x[i+1] - x[i]
		d[i] = n122Q(y[i+1]-y[i], h[i])
	}
	end := func(h0, h1 int64, d0, d1 *big.Rat) *big.Rat {
		v := n122Div(n122Sub(n122Mul(n122R(2*h0+h1), d0), n122Mul(n122R(h0), d1)), n122R(h0+h1))
		if v.Sign() != d0.Sign() {
			return n122R(0)
		}
		lim := n122Mul(n122R(3), d0)
		if d0.Sign() != d1.Sign() && n122Abs(v).Cmp(n122Abs(lim)) > 0 {
			return lim
		}
		return v
	}
	if n == 2 {
		m[0], m[1] = d[0], d[0]
	} else {
		m[0] = end(h[0], h[1], d[0], d[1])
		m[n-1] = end(h[n-2], h[n-3], d[n-2], d[n-3])
		for i := 1; i < n-1; i++ {
			if d[i-1].Sign() == 0 || d[i].Sign() == 0 || d[i-1].Sign() != d[i].Sign() {
				m[i] = n122R(0)
			} else {
				w1, w2 := 2*h[i]+h[i-1], h[i]+2*h[i-1]
				m[i] = n122Div(n122R(w1+w2), n122Add(n122Div(n122R(w1), d[i-1]), n122Div(n122R(w2), d[i])))
			}
		}
	}
	rows := []any{}
	for i, hh := range h {
		if ctx.Err() != nil {
			return n122Err(al.Canceled)
		}
		c := n122Div(n122Sub(n122Sub(n122Mul(n122R(3), d[i]), n122Mul(n122R(2), m[i])), m[i+1]), n122R(hh))
		b := n122Div(n122Sub(n122Add(m[i], m[i+1]), n122Mul(n122R(2), d[i])), n122R(hh*hh))
		rows = append(rows, al.Inputs{"start": x[i], "end": x[i+1], "coefficients": n122Wire([]*big.Rat{n122R(y[i]), m[i], c, b})})
	}
	return al.Inputs{"slopes": n122Wire(m), "segments": rows}, nil
}

// Solve a square exact rational system, nil on singular; caller owns matrices.
func n122Solve(ctx context.Context, a [][]*big.Rat, b []*big.Rat) ([]*big.Rat, error) {
	n := len(b)
	for k := 0; k < n; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := k
		for p < n && a[p][k].Sign() == 0 {
			p++
		}
		if p == n {
			return nil, nil
		}
		a[k], a[p] = a[p], a[k]
		b[k], b[p] = b[p], b[k]
		v := new(big.Rat).Set(a[k][k])
		for j := k; j < n; j++ {
			a[k][j] = n122Div(a[k][j], v)
		}
		b[k] = n122Div(b[k], v)
		for i := 0; i < n; i++ {
			if i == k {
				continue
			}
			q := new(big.Rat).Set(a[i][k])
			for j := k; j < n; j++ {
				a[i][j] = n122Sub(a[i][j], n122Mul(q, a[k][j]))
			}
			b[i] = n122Sub(b[i], n122Mul(q, b[k]))
		}
	}
	return b, nil
}
func n122Pow(x int64, k int) *big.Rat {
	return new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(x), big.NewInt(int64(k)), nil))
}
func n122Quadrature(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 2); e != nil {
		return nil, e
	}
	nodes, e := n122Ints(in["nodes"], 1, 8, -1000, 1000)
	if e != nil {
		return nil, e
	}
	seen := map[int64]bool{}
	for _, v := range nodes {
		if seen[v] {
			return n122Err(al.Invalid)
		}
		seen[v] = true
	}
	raw, e := n122Array(in["moments"], len(nodes), 2*len(nodes))
	if e != nil {
		return nil, e
	}
	mom := []*big.Rat{}
	for _, v := range raw {
		m, e := n122Row(v, "numerator", "denominator")
		if e != nil {
			return nil, e
		}
		a, e := n122N(m["numerator"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		b, e := n122N(m["denominator"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		mom = append(mom, n122Q(a, b))
	}
	n := len(nodes)
	a := [][]*big.Rat{}
	b := []*big.Rat{}
	for k := 0; k < n; k++ {
		row := []*big.Rat{}
		for _, x := range nodes {
			row = append(row, n122Pow(x, k))
		}
		a = append(a, row)
		b = append(b, new(big.Rat).Set(mom[k]))
	}
	w, e := n122Solve(ctx, a, b)
	if e != nil {
		return nil, e
	}
	if w == nil {
		return n122Err(al.Invalid)
	}
	res := []any{}
	for k, target := range mom {
		z := n122R(0)
		for j, x := range nodes {
			z.Add(z, n122Mul(w[j], n122Pow(x, k)))
		}
		res = append(res, n122Sub(z, target).RatString())
	}
	return al.Inputs{"weights": n122Wire(w), "moment_residuals": res}, nil
}
func n122Richardson(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 3); e != nil {
		return nil, e
	}
	s, e := n122Ints(in["samples"], 1, 12, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	ratio, e := n122N(in["ratio"], 2, 8)
	if e != nil {
		return nil, e
	}
	ord, e := n122N(in["order"], 1, 8)
	if e != nil {
		return nil, e
	}
	table := [][]*big.Rat{}
	out := []any{}
	for i, v := range s {
		if ctx.Err() != nil {
			return n122Err(al.Canceled)
		}
		row := []*big.Rat{n122R(v)}
		for j := 1; j <= i; j++ {
			a := row[j-1]
			b := table[i-1][j-1]
			den := n122Sub(n122Pow(ratio, int(ord)*j), n122R(1))
			row = append(row, n122Add(a, n122Div(n122Sub(a, b), den)))
		}
		table = append(table, row)
		out = append(out, n122Wire(row))
	}
	return al.Inputs{"table": out, "estimate": table[len(s)-1][len(s)-1].RatString()}, nil
}
func n122Newton(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 3); e != nil {
		return nil, e
	}
	c, e := n122Ints(in["coefficients"], 2, 9, -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	if c[len(c)-1] == 0 {
		return n122Err(al.Invalid)
	}
	lo, e := n122N(in["lower"], -1000, 1000)
	if e != nil {
		return nil, e
	}
	hi, e := n122N(in["upper"], -1000, 1000)
	if e != nil {
		return nil, e
	}
	if lo >= hi {
		return n122Err(al.Invalid)
	}
	l, h := n122R(lo), n122R(hi)
	a, b := n122R(0), n122R(0)
	for j := len(c) - 1; j >= 1; j-- {
		if ctx.Err() != nil {
			return n122Err(al.Canceled)
		}
		z := []*big.Rat{n122Mul(a, l), n122Mul(a, h), n122Mul(b, l), n122Mul(b, h)}
		a, b = z[0], z[0]
		for _, v := range z[1:] {
			a = n122Min(a, v)
			b = n122Max(b, v)
		}
		k := n122R(int64(j) * c[j])
		a = n122Add(a, k)
		b = n122Add(b, k)
	}
	mid := n122Q(lo+hi, 2)
	f := n122R(0)
	for j := len(c) - 1; j >= 0; j-- {
		f = n122Add(n122Mul(f, mid), n122R(c[j]))
	}
	out := al.Inputs{"derivative_lower": a.RatString(), "derivative_upper": b.RatString(), "midpoint_value": f.RatString(), "lower": l.RatString(), "upper": h.RatString(), "status": "inconclusive"}
	if a.Sign() <= 0 && b.Sign() >= 0 {
		return out, nil
	}
	u, v := n122Sub(mid, n122Div(f, a)), n122Sub(mid, n122Div(f, b))
	l = n122Max(l, n122Min(u, v))
	h = n122Min(h, n122Max(u, v))
	if l.Cmp(h) > 0 {
		out["status"] = "excluded"
		out["lower"] = nil
		out["upper"] = nil
	} else {
		out["status"] = "contracted"
		out["lower"] = l.RatString()
		out["upper"] = h.RatString()
	}
	return out, nil
}
func n122Minimax(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 2); e != nil {
		return nil, e
	}
	degree, e := n122N(in["degree"], 2, 3)
	if e != nil {
		return nil, e
	}
	x, y, e := n122Points(in["points"], int(degree)+1, 8, 1000)
	if e != nil {
		return nil, e
	}
	dim := int(degree) + 2
	all := len(x) * 2
	var best []*big.Rat
	var walk func(int, []int) error
	lex := func(a, b []*big.Rat) bool {
		for i := 0; i < dim-1; i++ {
			if c := a[i].Cmp(b[i]); c != 0 {
				return c < 0
			}
		}
		return false
	}
	walk = func(start int, chosen []int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(chosen) == dim {
			a := [][]*big.Rat{}
			rhs := []*big.Rat{}
			for _, j := range chosen {
				i := j / 2
				sign := int64(1)
				if j%2 != 0 {
					sign = -1
				}
				row := []*big.Rat{}
				for k := 0; k < dim-1; k++ {
					row = append(row, n122Mul(n122R(sign), n122Pow(x[i], k)))
				}
				row = append(row, n122R(-1))
				a = append(a, row)
				rhs = append(rhs, n122R(sign*y[i]))
			}
			v, e := n122Solve(ctx, a, rhs)
			if e != nil {
				return e
			}
			if v == nil || v[dim-1].Sign() < 0 {
				return nil
			}
			for i, z := range x {
				p := n122R(0)
				for k := 0; k < dim-1; k++ {
					p.Add(p, n122Mul(v[k], n122Pow(z, k)))
				}
				if n122Abs(n122Sub(p, n122R(y[i]))).Cmp(v[dim-1]) > 0 {
					return nil
				}
			}
			if best == nil || v[dim-1].Cmp(best[dim-1]) < 0 || v[dim-1].Cmp(best[dim-1]) == 0 && lex(v, best) {
				best = v
			}
			return nil
		}
		for j := start; j <= all-(dim-len(chosen)); j++ {
			if e := walk(j+1, append(chosen, j)); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(0, nil); e != nil {
		return nil, e
	}
	if best == nil {
		return n122Err(al.Invalid)
	}
	return al.Inputs{"coefficients": n122Wire(best[:dim-1]), "max_absolute_error": best[dim-1].RatString()}, nil
}

type n122Line struct{ a, b int64 }

func n122Lines(in al.Inputs) ([]n122Line, *big.Rat, *big.Rat, error) {
	raw, e := n122Array(in["lines"], 1, 32)
	if e != nil {
		return nil, nil, nil, e
	}
	lo, e := n122N(in["lower"], -1000000, 1000000)
	if e != nil {
		return nil, nil, nil, e
	}
	hi, e := n122N(in["upper"], -1000000, 1000000)
	if e != nil {
		return nil, nil, nil, e
	}
	if hi <= lo {
		return nil, nil, nil, al.Reject(al.Invalid)
	}
	lines := []n122Line{}
	for _, v := range raw {
		m, e := n122Row(v, "slope", "intercept")
		if e != nil {
			return nil, nil, nil, e
		}
		a, e := n122N(m["slope"], -1000000, 1000000)
		if e != nil {
			return nil, nil, nil, e
		}
		b, e := n122N(m["intercept"], -1000000, 1000000)
		if e != nil {
			return nil, nil, nil, e
		}
		lines = append(lines, n122Line{a, b})
	}
	return lines, n122R(lo), n122R(hi), nil
}
func n122Value(l n122Line, x *big.Rat) *big.Rat { return n122Add(n122Mul(n122R(l.a), x), n122R(l.b)) }
func n122Winners(lines []n122Line, x *big.Rat) (*big.Rat, []any) {
	var best *big.Rat
	ids := []any{}
	for i, l := range lines {
		v := n122Value(l, x)
		if best == nil || v.Cmp(best) < 0 {
			best = v
			ids = []any{int64(i)}
		} else if v.Cmp(best) == 0 {
			ids = append(ids, int64(i))
		}
	}
	return best, ids
}
func n122Envelope(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 3); e != nil {
		return nil, e
	}
	lines, lo, hi, e := n122Lines(in)
	if e != nil {
		return nil, e
	}
	ticks := map[string]*big.Rat{lo.RatString(): lo, hi.RatString(): hi}
	for i, a := range lines {
		if ctx.Err() != nil {
			return n122Err(al.Canceled)
		}
		for _, b := range lines[i+1:] {
			if a.a == b.a {
				continue
			}
			x := n122Q(b.b-a.b, a.a-b.a)
			if x.Cmp(lo) <= 0 || x.Cmp(hi) >= 0 {
				continue
			}
			best, _ := n122Winners(lines, x)
			if n122Value(a, x).Cmp(best) == 0 {
				ticks[x.RatString()] = x
			}
		}
	}
	t := []*big.Rat{}
	for _, x := range ticks {
		t = append(t, x)
	}
	sort.Slice(t, func(i, j int) bool { return t[i].Cmp(t[j]) < 0 })
	points, segments := []any{}, []any{}
	for i, x := range t {
		v, ids := n122Winners(lines, x)
		points = append(points, al.Inputs{"at": x.RatString(), "value": v.RatString(), "winners": ids})
		if i > 0 {
			mid := n122Div(n122Add(t[i-1], x), n122R(2))
			_, ids = n122Winners(lines, mid)
			segments = append(segments, al.Inputs{"lower": t[i-1].RatString(), "upper": x.RatString(), "winners": ids})
		}
	}
	return al.Inputs{"points": points, "open_segments": segments}, nil
}
func n122Regret(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 3); e != nil {
		return nil, e
	}
	lines, lo, hi, e := n122Lines(in)
	if e != nil {
		return nil, e
	}
	a, _ := n122Winners(lines, lo)
	b, _ := n122Winners(lines, hi)
	rows, ids := []any{}, []any{}
	var best *big.Rat
	for i, l := range lines {
		if ctx.Err() != nil {
			return n122Err(al.Canceled)
		}
		u, v := n122Sub(n122Value(l, lo), a), n122Sub(n122Value(l, hi), b)
		w := n122Max(u, v)
		rows = append(rows, al.Inputs{"lower_regret": u.RatString(), "upper_regret": v.RatString(), "worst_regret": w.RatString()})
		if best == nil || w.Cmp(best) < 0 {
			best = w
			ids = []any{int64(i)}
		} else if w.Cmp(best) == 0 {
			ids = append(ids, int64(i))
		}
	}
	return al.Inputs{"candidates": rows, "winners": ids, "minimax_regret": best.RatString()}, nil
}
func n122Morris(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := n122Array(in["trajectories"], 1, 32)
	if e != nil {
		return nil, e
	}
	dim := 0
	var effects [][]*big.Rat
	for _, tr := range raw {
		if ctx.Err() != nil {
			return n122Err(al.Canceled)
		}
		pts, e := n122Array(tr, 2, 9)
		if e != nil {
			return nil, e
		}
		if dim == 0 {
			dim = len(pts) - 1
			effects = make([][]*big.Rat, dim)
		}
		if len(pts) != dim+1 {
			return n122Err(al.Invalid)
		}
		seen := make([]bool, dim)
		var prev []int64
		var old int64
		for i, p := range pts {
			m, e := n122Row(p, "x", "y")
			if e != nil {
				return nil, e
			}
			x, e := n122Ints(m["x"], dim, dim, -1000000, 1000000)
			if e != nil {
				return nil, e
			}
			y, e := n122N(m["y"], -1000000000, 1000000000)
			if e != nil {
				return nil, e
			}
			if i > 0 {
				k := -1
				for j, v := range x {
					if v != prev[j] {
						if k != -1 {
							return n122Err(al.Invalid)
						}
						k = j
					}
				}
				if k < 0 || seen[k] {
					return n122Err(al.Invalid)
				}
				seen[k] = true
				effects[k] = append(effects[k], n122Q(y-old, x[k]-prev[k]))
			}
			prev, old = x, y
		}
	}
	out := []any{}
	for _, a := range effects {
		mean, abs, sq := n122R(0), n122R(0), n122R(0)
		for _, v := range a {
			mean.Add(mean, v)
			abs.Add(abs, n122Abs(v))
			sq.Add(sq, n122Sq(v))
		}
		n := n122R(int64(len(a)))
		mean.Quo(mean, n)
		abs.Quo(abs, n)
		sq.Quo(sq, n)
		out = append(out, al.Inputs{"effects": n122Wire(a), "mean": mean.RatString(), "mean_absolute": abs.RatString(), "population_variance": n122Sub(sq, n122Sq(mean)).RatString()})
	}
	return al.Inputs{"factors": out}, nil
}
func n122Grid(v any, maxTotal int) ([]int64, int, error) {
	a, e := n122Ints(v, 1, 8, 2, 8)
	if e != nil {
		return nil, 0, e
	}
	n := 1
	for _, k := range a {
		if n > maxTotal/int(k) {
			return nil, 0, al.Reject(al.Limit)
		}
		n *= int(k)
	}
	return a, n, nil
}
func n122Coord(index int, levels []int64) []int64 {
	x := make([]int64, len(levels))
	for j := len(x) - 1; j >= 0; j-- {
		x[j] = int64(index) % levels[j]
		index /= int(levels[j])
	}
	return x
}
func n122Index(x, levels []int64) int {
	n := 0
	for j, v := range x {
		n = n*int(levels[j]) + int(v)
	}
	return n
}
func n122Key(x []int64, mask int) string {
	var s strings.Builder
	for j, v := range x {
		if mask&(1<<j) != 0 {
			s.WriteString(strconv.FormatInt(v, 10))
			s.WriteByte(',')
		}
	}
	return s.String()
}

type n122Obs struct {
	x    []int64
	y, w int64
}

func n122Explained(ctx context.Context, a []n122Obs, dim int) ([]*big.Rat, *big.Rat, error) {
	var total, sum int64
	ss := n122R(0)
	for _, v := range a {
		total += v.w
		sum += v.w * v.y
		ss.Add(ss, n122Mul(n122R(v.w), n122Sq(n122R(v.y))))
	}
	mean := n122Q(sum, total)
	variance := n122Sub(n122Div(ss, n122R(total)), n122Sq(mean))
	out := make([]*big.Rat, 1<<dim)
	for mask := range out {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		groups := map[string][2]int64{}
		for _, v := range a {
			k := n122Key(v.x, mask)
			g := groups[k]
			g[0] += v.w
			g[1] += v.w * v.y
			groups[k] = g
		}
		s := n122R(0)
		for _, g := range groups {
			s.Add(s, n122Mul(n122R(g[0]), n122Sq(n122Q(g[1], g[0]))))
		}
		out[mask] = n122Sub(n122Div(s, n122R(total)), n122Sq(mean))
	}
	return out, variance, nil
}
func n122Sobol(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 2); e != nil {
		return nil, e
	}
	levels, n, e := n122Grid(in["levels"], 256)
	if e != nil {
		return nil, e
	}
	y, e := n122Ints(in["responses"], n, n, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	a := []n122Obs{}
	for i, v := range y {
		a = append(a, n122Obs{n122Coord(i, levels), v, 1})
	}
	exp, varY, e := n122Explained(ctx, a, len(levels))
	if e != nil {
		return nil, e
	}
	components := make([]*big.Rat, len(exp))
	rows := []any{}
	for mask, v := range exp {
		z := new(big.Rat).Set(v)
		if mask > 0 {
			for sub := (mask - 1) & mask; ; sub = (sub - 1) & mask {
				z.Sub(z, components[sub])
				if sub == 0 {
					break
				}
			}
		}
		components[mask] = z
		if mask == 0 {
			continue
		}
		var fraction any
		if varY.Sign() != 0 {
			fraction = n122Div(z, varY).RatString()
		}
		rows = append(rows, al.Inputs{"mask": int64(mask), "variance": z.RatString(), "fraction": fraction})
	}
	first, total := []any{}, []any{}
	for j := range levels {
		if varY.Sign() == 0 {
			first = append(first, nil)
			total = append(total, nil)
			continue
		}
		s := n122R(0)
		for mask, z := range components {
			if mask&(1<<j) != 0 {
				s.Add(s, z)
			}
		}
		first = append(first, n122Div(components[1<<j], varY).RatString())
		total = append(total, n122Div(s, varY).RatString())
	}
	return al.Inputs{"variance": varY.RatString(), "components": rows, "first_order": first, "total_order": total}, nil
}
func n122Shapley(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := n122Array(in["rows"], 1, 128)
	if e != nil {
		return nil, e
	}
	dim := 0
	a := []n122Obs{}
	for _, v := range raw {
		m, e := n122Row(v, "levels", "value", "weight")
		if e != nil {
			return nil, e
		}
		x, e := n122Ints(m["levels"], 1, 8, -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if dim == 0 {
			dim = len(x)
		}
		if len(x) != dim {
			return n122Err(al.Invalid)
		}
		y, e := n122N(m["value"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		w, e := n122N(m["weight"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		a = append(a, n122Obs{x, y, w})
	}
	exp, varY, e := n122Explained(ctx, a, dim)
	if e != nil {
		return nil, e
	}
	fact := func(n int) int64 {
		z := int64(1)
		for i := 2; i <= n; i++ {
			z *= int64(i)
		}
		return z
	}
	out := []any{}
	for j := 0; j < dim; j++ {
		v := n122R(0)
		for mask, z := range exp {
			if mask&(1<<j) != 0 {
				continue
			}
			k := 0
			for x := mask; x > 0; x >>= 1 {
				k += x & 1
			}
			w := n122Q(fact(k)*fact(dim-k-1), fact(dim))
			v.Add(v, n122Mul(w, n122Sub(exp[mask|(1<<j)], z)))
		}
		out = append(out, v.RatString())
	}
	full := exp[len(exp)-1]
	return al.Inputs{"total_variance": varY.RatString(), "explained_variance": full.RatString(), "residual_variance": n122Sub(varY, full).RatString(), "attributions": out}, nil
}
func n122Coordinate(ctx context.Context, in al.Inputs) (any, error) {
	if e := n122Start(ctx, in, 4); e != nil {
		return nil, e
	}
	levels, n, e := n122Grid(in["levels"], 4096)
	if e != nil {
		return nil, e
	}
	y, e := n122Ints(in["objective"], n, n, -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	x, e := n122Ints(in["initial"], len(levels), len(levels), 0, 7)
	if e != nil {
		return nil, e
	}
	for j, v := range x {
		if v >= levels[j] {
			return n122Err(al.Invalid)
		}
	}
	sweeps, e := n122N(in["max_sweeps"], 1, 32)
	if e != nil {
		return nil, e
	}
	wire := func(x []int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
	value := y[n122Index(x, levels)]
	trace := []any{al.Inputs{"position": wire(x), "objective": value}}
	status := "sweep_cap"
	used := int64(0)
	for s := int64(0); s < sweeps; s++ {
		if ctx.Err() != nil {
			return n122Err(al.Canceled)
		}
		used++
		changed := false
		for j, k := range levels {
			prior := x[j]
			best := value
			id := prior
			for z := int64(0); z < k; z++ {
				x[j] = z
				v := y[n122Index(x, levels)]
				if v < best {
					best = v
					id = z
				}
			}
			x[j] = id
			if best < value {
				value = best
				changed = true
				trace = append(trace, al.Inputs{"position": wire(x), "objective": value})
			}
		}
		if !changed {
			status = "coordinate_stationary"
			break
		}
	}
	return al.Inputs{"status": status, "sweeps": used, "trace": trace, "final_position": wire(x), "objective": value}, nil
}
