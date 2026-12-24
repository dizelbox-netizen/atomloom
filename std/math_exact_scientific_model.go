package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactScientificModel(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "math.natural_cubic_spline_coefficients_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: sci35Spline},
		{Descriptor: al.Spec{Name: "math.matrix_kronecker_product_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: sci35Kronecker},
		{Descriptor: al.Spec{Name: "math.jacobi_linear_iteration_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "rhs": al.Array, "initial": al.Array, "iterations": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: sci35Jacobi},
		{Descriptor: al.Spec{Name: "math.planar_circumcircle_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: sci35Circle},
		{Descriptor: al.Spec{Name: "math.spatial_tetrahedron_barycentric_int", Version: "1.0.0", Inputs: al.Ports{"vertices": al.Records, "point": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: sci35Tetrahedron},
		{Descriptor: al.Spec{Name: "metrics.weighted_tail_mean_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "numerator": al.Int, "denominator": al.Int, "upper": al.Bool}, Output: al.Object, Effect: al.Pure}, Apply: sci35Tail},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func sci35R(v int64) *big.Rat       { return new(big.Rat).SetInt64(v) }
func sci35Diff(a, b int64) *big.Rat { return new(big.Rat).Sub(sci35R(a), sci35R(b)) }
func sci35Spline(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["points"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(raw) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(raw)
	x, y := make([]int64, n), make([]int64, n)
	h, slopes := make([]*big.Rat, n-1), make([]*big.Rat, n-1)
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "x", "y")
		if e != nil {
			return nil, e
		}
		x[i], y[i] = v[0], v[1]
		if i > 0 {
			if x[i] <= x[i-1] {
				return nil, al.Reject(al.Invalid)
			}
			h[i-1] = sci35Diff(x[i], x[i-1])
			slopes[i-1] = new(big.Rat).Quo(sci35Diff(y[i], y[i-1]), h[i-1])
		}
	}
	// Solve tridiagonal natural spline second derivatives with M_0=M_last=0.
	diag, rhs, m := make([]*big.Rat, n), make([]*big.Rat, n), make([]*big.Rat, n)
	m[0], m[n-1] = new(big.Rat), new(big.Rat)
	for i := 1; i < n-1; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		diag[i] = new(big.Rat).Mul(sci35R(2), new(big.Rat).Add(h[i-1], h[i]))
		rhs[i] = new(big.Rat).Mul(sci35R(6), new(big.Rat).Sub(slopes[i], slopes[i-1]))
		if i > 1 {
			f := new(big.Rat).Quo(h[i-1], diag[i-1])
			diag[i].Sub(diag[i], new(big.Rat).Mul(f, h[i-1]))
			rhs[i].Sub(rhs[i], new(big.Rat).Mul(f, rhs[i-1]))
		}
	}
	for i := n - 2; i > 0; i-- {
		m[i] = new(big.Rat).Quo(new(big.Rat).Sub(rhs[i], new(big.Rat).Mul(h[i], m[i+1])), diag[i])
	}
	out := []any{}
	for i := 0; i < n-1; i++ {
		b := new(big.Rat).Sub(slopes[i], new(big.Rat).Quo(new(big.Rat).Mul(h[i], new(big.Rat).Add(new(big.Rat).Mul(sci35R(2), m[i]), m[i+1])), sci35R(6)))
		c := new(big.Rat).Quo(m[i], sci35R(2))
		d := new(big.Rat).Quo(new(big.Rat).Sub(m[i+1], m[i]), new(big.Rat).Mul(sci35R(6), h[i]))
		out = append(out, al.Inputs{"left": x[i], "right": x[i+1], "a": inferenceRat(sci35R(y[i])), "b": inferenceRat(b), "c": inferenceRat(c), "d": inferenceRat(d)})
	}
	return inferenceFinish(ctx, out)
}
func sci35Kronecker(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["left"], 8)
	if e != nil {
		return nil, e
	}
	b, e := algebraMatrix(ctx, in["right"], 8)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	for _, u := range a {
		for _, v := range b {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row := []any{}
			for _, x := range u {
				for _, y := range v {
					row = append(row, new(big.Int).Mul(big.NewInt(x), big.NewInt(y)).String())
				}
			}
			out = append(out, row)
		}
	}
	return inferenceFinish(ctx, out)
}
func sci35Jacobi(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 8)
	if e != nil {
		return nil, e
	}
	b, e := algebraInts(ctx, in["rhs"], 8)
	if e != nil {
		return nil, e
	}
	initial, e := algebraInts(ctx, in["initial"], 8)
	if e != nil {
		return nil, e
	}
	steps, ok := in["iterations"].(int64)
	n := len(a)
	if len(in) != 4 || !ok || steps < 0 || len(a[0]) != n || len(b) != n || len(initial) != n {
		return nil, al.Reject(al.Invalid)
	}
	if steps > 16 {
		return nil, al.Reject(al.Limit)
	}
	x := make([]*big.Rat, n)
	for i, v := range initial {
		if a[i][i] == 0 {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = sci35R(v)
	}
	out := []any{}
	for k := int64(0); k <= steps; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		vals := []any{}
		residual := new(big.Rat)
		next := make([]*big.Rat, n)
		for i, row := range a {
			vals = append(vals, inferenceRat(x[i]))
			r := sci35R(b[i])
			for j, v := range row {
				r.Sub(r, new(big.Rat).Mul(sci35R(v), x[j]))
			}
			residual.Add(residual, new(big.Rat).Mul(r, r))
			next[i] = new(big.Rat).Add(x[i], new(big.Rat).Quo(r, sci35R(row[i])))
		}
		out = append(out, al.Inputs{"iteration": k, "values": vals, "residual_squared": inferenceRat(residual)})
		x = next
	}
	return inferenceFinish(ctx, out)
}
func sci35Circle(ctx context.Context, in al.Inputs) (any, error) {
	p, e := planarPoints(ctx, in["points"], 3, false)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(p) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	bx, by, cx, cy := sci35Diff(p[1].x, p[0].x), sci35Diff(p[1].y, p[0].y), sci35Diff(p[2].x, p[0].x), sci35Diff(p[2].y, p[0].y)
	det := new(big.Rat).Mul(sci35R(2), new(big.Rat).Sub(new(big.Rat).Mul(bx, cy), new(big.Rat).Mul(by, cx)))
	if det.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	b2 := new(big.Rat).Add(new(big.Rat).Mul(bx, bx), new(big.Rat).Mul(by, by))
	c2 := new(big.Rat).Add(new(big.Rat).Mul(cx, cx), new(big.Rat).Mul(cy, cy))
	ux := new(big.Rat).Quo(new(big.Rat).Sub(new(big.Rat).Mul(b2, cy), new(big.Rat).Mul(c2, by)), det)
	uy := new(big.Rat).Quo(new(big.Rat).Sub(new(big.Rat).Mul(bx, c2), new(big.Rat).Mul(cx, b2)), det)
	r2 := new(big.Rat).Add(new(big.Rat).Mul(ux, ux), new(big.Rat).Mul(uy, uy))
	x := new(big.Rat).Add(ux, sci35R(p[0].x))
	y := new(big.Rat).Add(uy, sci35R(p[0].y))
	return inferenceFinish(ctx, al.Inputs{"center": planarRatPoint(x, y), "radius_squared": inferenceRat(r2)})
}
func sci35Det(a, b, c []*big.Int) *big.Int {
	mul := func(x, y, z *big.Int) *big.Int { return new(big.Int).Mul(new(big.Int).Mul(x, y), z) }
	out := new(big.Int).Add(mul(a[0], b[1], c[2]), mul(a[1], b[2], c[0]))
	out.Add(out, mul(a[2], b[0], c[1]))
	out.Sub(out, mul(a[2], b[1], c[0]))
	out.Sub(out, mul(a[1], b[0], c[2]))
	out.Sub(out, mul(a[0], b[2], c[1]))
	return out
}
func sci35Tetrahedron(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["vertices"], 4)
	if e != nil {
		return nil, e
	}
	if len(in) != 2 || len(raw) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	p, e := inferenceRow(ctx, in["point"], "x", "y", "z")
	if e != nil {
		return nil, e
	}
	v := make([][]int64, 4)
	for i, row := range raw {
		v[i], e = inferenceRow(ctx, row, "x", "y", "z")
		if e != nil {
			return nil, e
		}
	}
	diff := func(a []int64) []*big.Int {
		out := make([]*big.Int, 3)
		for i, x := range a {
			out[i] = new(big.Int).Sub(big.NewInt(x), big.NewInt(v[0][i]))
		}
		return out
	}
	a, b, c, q := diff(v[1]), diff(v[2]), diff(v[3]), diff(p)
	det := sci35Det(a, b, c)
	if det.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	w1, w2, w3 := new(big.Rat).SetFrac(sci35Det(q, b, c), det), new(big.Rat).SetFrac(sci35Det(a, q, c), det), new(big.Rat).SetFrac(sci35Det(a, b, q), det)
	w0 := new(big.Rat).Sub(sci35R(1), new(big.Rat).Add(new(big.Rat).Add(w1, w2), w3))
	out := []any{}
	inside := true
	for _, w := range []*big.Rat{w0, w1, w2, w3} {
		out = append(out, inferenceRat(w))
		if w.Sign() < 0 {
			inside = false
		}
	}
	return inferenceFinish(ctx, al.Inputs{"weights": out, "inside_or_boundary": inside, "signed_six_volume": det.String()})
}
func sci35Tail(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 128)
	if e != nil {
		return nil, e
	}
	n, ok := in["numerator"].(int64)
	d, ok2 := in["denominator"].(int64)
	upper, ok3 := in["upper"].(bool)
	if len(in) != 4 || !ok || !ok2 || !ok3 || n <= 0 || d <= 0 || n > d {
		return nil, al.Reject(al.Invalid)
	}
	groups := map[int64]*big.Int{}
	total := new(big.Int)
	for _, row := range raw {
		v, e := inferenceRow(ctx, row, "value", "weight")
		if e != nil {
			return nil, e
		}
		if v[1] < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if v[1] == 0 {
			continue
		}
		if groups[v[0]] == nil {
			groups[v[0]] = new(big.Int)
		}
		groups[v[0]].Add(groups[v[0]], big.NewInt(v[1]))
		total.Add(total, big.NewInt(v[1]))
	}
	if total.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	keys := make([]int64, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if upper {
			return keys[i] > keys[j]
		}
		return keys[i] < keys[j]
	})
	mass := new(big.Rat).Mul(new(big.Rat).SetInt(total), big.NewRat(n, d))
	remaining := new(big.Rat).Set(mass)
	sum := new(big.Rat)
	cutoff := keys[0]
	used := new(big.Rat)
	for _, x := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := new(big.Rat).SetInt(groups[x])
		if w.Cmp(remaining) > 0 {
			w.Set(remaining)
		}
		sum.Add(sum, new(big.Rat).Mul(w, sci35R(x)))
		remaining.Sub(remaining, w)
		cutoff = x
		used.Set(w)
		if remaining.Sign() == 0 {
			break
		}
	}
	return inferenceFinish(ctx, al.Inputs{"mean": inferenceRat(new(big.Rat).Quo(sum, mass)), "mass": inferenceRat(mass), "cutoff": cutoff, "cutoff_used_mass": inferenceRat(used), "total_weight": total.String()})
}
