package std

import (
	"context"
	"encoding/json"
	"math/big"
	"math/bits"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExperimentWave103(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"design.regular_fractional_factorial_generators_int", al.Ports{"factors": al.Int, "generators": al.Records}, x103Fractional},
		{"design.minimum_interaction_foldover_mask_int", al.Ports{"runs": al.Array, "effect_pairs": al.Records}, x103Fold},
		{"design.weighted_omitted_term_alias_matrix_int", al.Ports{"included": al.Array, "omitted": al.Array, "weights": al.Array}, x103Alias},
		{"design.g_optimal_subset_int", al.Ports{"candidates": al.Array, "evaluation": al.Array, "count": al.Int}, x103G},
		{"metrics.correlated_covariance_gls_int", al.Ports{"matrix": al.Array, "response": al.Array, "covariance": al.Array}, x103GLS},
		{"metrics.leave_group_out_refit_press_int", al.Ports{"matrix": al.Array, "response": al.Array, "groups": al.Array}, x103PRESS},
		{"math.quadratic_stationary_point_class_int", al.Ports{"hessian": al.Array, "gradient": al.Array, "constant": al.Int}, x103Stationary},
		{"metrics.fieller_ratio_inequality_set_int", al.Ports{"numerator_estimate": al.Int, "denominator_estimate": al.Int, "variance_numerator": al.Int, "variance_denominator": al.Int, "covariance": al.Int, "multiplier": al.Object}, x103Fieller},
		{"metrics.satterthwaite_effective_df_int", al.Ports{"components": al.Records}, x103Satter},
		{"metrics.incomplete_block_adjusted_treatments_int", al.Ports{"rows": al.Records, "treatment_count": al.Int, "block_count": al.Int}, x103Blocks},
		{"metrics.calibration_hysteresis_loop_area_int", al.Ports{"knots": al.Records}, x103Hysteresis},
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
func x103Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func x103Int(o al.Inputs, k string, lo, hi int64) (int64, bool) {
	v, ok := o[k].(int64)
	return v, ok && v >= lo && v <= hi
}
func x103Rows(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func x103Ints(v any, min, max int) ([]int64, error) {
	a, e := x103Rows(v, min, max)
	if e != nil {
		return nil, e
	}
	out := []int64{}
	for _, v := range a {
		x, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, x)
	}
	return out, nil
}
func x103Matrix(v any, minR, maxR, minC, maxC int) ([][]int64, error) {
	a, e := x103Rows(v, minR, maxR)
	if e != nil {
		return nil, e
	}
	out := [][]int64{}
	for _, v := range a {
		r, e := x103Ints(v, minC, maxC)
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
func x103I(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func x103R(v any) (*big.Rat, bool) {
	o, ok := v.(al.Inputs)
	if !ok || len(o) != 2 {
		return nil, false
	}
	n, N := x103Int(o, "numerator", 0, 1<<63-1)
	d, D := x103Int(o, "denominator", 1, 1<<63-1)
	if !N || !D {
		return nil, false
	}
	return new(big.Rat).SetFrac64(n, d), true
}
func x103Vec(a []int64) []*big.Rat {
	out := []*big.Rat{}
	for _, v := range a {
		out = append(out, x103I(v))
	}
	return out
}
func x103RatVec(a []*big.Rat) []any {
	out := []any{}
	for _, v := range a {
		out = append(out, v.RatString())
	}
	return out
}

type x103M [][]*big.Rat

func x103RatM(a x103M) []any {
	out := []any{}
	for _, v := range a {
		out = append(out, x103RatVec(v))
	}
	return out
}
func x103New(n, m int) x103M {
	a := make(x103M, n)
	for i := range a {
		a[i] = make([]*big.Rat, m)
		for j := range a[i] {
			a[i][j] = x103I(0)
		}
	}
	return a
}
func x103Convert(a [][]int64) x103M {
	out := x103M{}
	for _, v := range a {
		out = append(out, x103Vec(v))
	}
	return out
}
func x103Transpose(a x103M) x103M {
	r := x103New(len(a[0]), len(a))
	for i, v := range a {
		for j, x := range v {
			r[j][i].Set(x)
		}
	}
	return r
}
func x103Multiply(a, b x103M) x103M {
	r := x103New(len(a), len(b[0]))
	for i, v := range a {
		for k, x := range v {
			for j, y := range b[k] {
				r[i][j].Add(r[i][j], new(big.Rat).Mul(x, y))
			}
		}
	}
	return r
}
func x103Dot(a, b []*big.Rat) *big.Rat {
	v := x103I(0)
	for i, x := range a {
		v.Add(v, new(big.Rat).Mul(x, b[i]))
	}
	return v
}
func x103Mv(a x103M, b []*big.Rat) []*big.Rat {
	r := []*big.Rat{}
	for _, v := range a {
		r = append(r, x103Dot(v, b))
	}
	return r
}
func x103Inverse(a x103M) x103M {
	n := len(a)
	m := x103New(n, n*2)
	for i := range a {
		for j, x := range a[i] {
			m[i][j].Set(x)
		}
		m[i][i+n].SetInt64(1)
	}
	for j := 0; j < n; j++ {
		i := j
		for i < n && m[i][j].Sign() == 0 {
			i++
		}
		if i == n {
			return nil
		}
		m[i], m[j] = m[j], m[i]
		p := new(big.Rat).Set(m[j][j])
		for k := j; k < 2*n; k++ {
			m[j][k].Quo(m[j][k], p)
		}
		for i := 0; i < n; i++ {
			if i == j {
				continue
			}
			q := new(big.Rat).Set(m[i][j])
			if q.Sign() == 0 {
				continue
			}
			for k := j; k < 2*n; k++ {
				m[i][k].Sub(m[i][k], new(big.Rat).Mul(q, m[j][k]))
			}
		}
	}
	out := x103New(n, n)
	for i := range out {
		for j := range out[i] {
			out[i][j].Set(m[i][j+n])
		}
	}
	return out
}
func x103Sym(a x103M) bool {
	if len(a) != len(a[0]) {
		return false
	}
	for i := range a {
		for j := 0; j < i; j++ {
			if a[i][j].Cmp(a[j][i]) != 0 {
				return false
			}
		}
	}
	return true
}

// Sylvester via unpivoted symmetric elimination. Strictly positive pivots iff SPD.
func x103PD(a x103M, sign int64) bool {
	if !x103Sym(a) {
		return false
	}
	n := len(a)
	b := x103New(n, n)
	for i, r := range a {
		for j, v := range r {
			b[i][j].Mul(v, x103I(sign))
		}
	}
	for k := 0; k < n; k++ {
		if b[k][k].Sign() <= 0 {
			return false
		}
		for i := k + 1; i < n; i++ {
			for j := k + 1; j < n; j++ {
				q := new(big.Rat).Mul(b[i][k], b[k][j])
				q.Quo(q, b[k][k])
				b[i][j].Sub(b[i][j], q)
			}
		}
	}
	return true
}
func x103Fit(a x103M, y []*big.Rat) ([]*big.Rat, x103M) {
	if len(a) == 0 || len(a) < len(a[0]) {
		return nil, nil
	}
	t := x103Transpose(a)
	inv := x103Inverse(x103Multiply(t, a))
	if inv == nil {
		return nil, nil
	}
	return x103Mv(inv, x103Mv(t, y)), inv
}
func x103Fractional(ctx context.Context, in al.Inputs) (any, error) {
	n, N := x103Int(in, "factors", 1, 10)
	if !N {
		return x103Err(al.Invalid)
	}
	raw, e := x103Rows(in["generators"], 0, 16)
	if e != nil {
		return nil, e
	}
	span := map[uint]int64{0: 1}
	rank := int64(0)
	for _, v := range raw {
		if ctx.Err() != nil {
			return x103Err(al.Canceled)
		}
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return x103Err(al.Invalid)
		}
		m, M := x103Int(o, "mask", 1, (1<<uint(n))-1)
		s, S := o["sign"].(int64)
		if !M || !S || (s != -1 && s != 1) {
			return x103Err(al.Invalid)
		}
		if old, ok := span[uint(m)]; ok {
			if old != s {
				return x103Err(al.Invalid)
			}
			continue
		}
		next := map[uint]int64{}
		for k, v := range span {
			next[k^uint(m)] = v * s
		}
		for k, v := range next {
			span[k] = v
		}
		rank++
	}
	pattern := make([]int64, n)
	var resolution any
	words := []any{}
	for m := uint(1); m < 1<<uint(n); m++ {
		if s, ok := span[m]; ok {
			w := bits.OnesCount(m)
			pattern[w-1]++
			if resolution == nil || int64(w) < resolution.(int64) {
				resolution = int64(w)
			}
			words = append(words, al.Inputs{"mask": int64(m), "sign": s})
		}
	}
	runs := []any{}
	for m := uint(0); m < 1<<uint(n); m++ {
		if ctx.Err() != nil {
			return x103Err(al.Canceled)
		}
		ok := true
		for k, s := range span {
			p := int64(1)
			if bits.OnesCount(k&m)%2 != 0 {
				p = -1
			}
			if p != s {
				ok = false
				break
			}
		}
		if ok {
			r := []any{}
			for j := int64(0); j < n; j++ {
				v := int64(1)
				if m&(1<<uint(j)) != 0 {
					v = -1
				}
				r = append(r, v)
			}
			runs = append(runs, r)
		}
	}
	p := []any{}
	for _, v := range pattern {
		p = append(p, v)
	}
	return al.Inputs{"rank": rank, "resolution": resolution, "word_length_pattern": p, "defining_words": words, "runs": runs}, nil
}
func x103Fold(ctx context.Context, in al.Inputs) (any, error) {
	a, e := x103Matrix(in["runs"], 1, 1024, 1, 12)
	if e != nil {
		return nil, e
	}
	n := len(a[0])
	masks := []uint{}
	for _, r := range a {
		m := uint(0)
		for j, v := range r {
			if v != 1 && v != -1 {
				return x103Err(al.Invalid)
			}
			if v < 0 {
				m |= 1 << uint(j)
			}
		}
		masks = append(masks, m)
	}
	raw, e := x103Rows(in["effect_pairs"], 0, 128)
	if e != nil {
		return nil, e
	}
	needed := []uint{}
	initial := []any{}
	for i, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return x103Err(al.Invalid)
		}
		l, L := x103Int(o, "left_mask", 0, (1<<uint(n))-1)
		r, R := x103Int(o, "right_mask", 0, (1<<uint(n))-1)
		if !L || !R || l == r {
			return x103Err(al.Invalid)
		}
		p := uint(l ^ r)
		sum := int64(0)
		for _, m := range masks {
			if bits.OnesCount(m&p)%2 == 0 {
				sum++
			} else {
				sum--
			}
		}
		if sum != 0 {
			needed = append(needed, p)
		}
		initial = append(initial, al.Inputs{"ordinal": int64(i), "cross_product": sum})
	}
	best := n + 1
	var witness any
	for m := uint(0); m < 1<<uint(n); m++ {
		if m%128 == 0 && ctx.Err() != nil {
			return x103Err(al.Canceled)
		}
		w := bits.OnesCount(m)
		if w >= best {
			continue
		}
		ok := true
		for _, p := range needed {
			if bits.OnesCount(m&p)%2 == 0 {
				ok = false
				break
			}
		}
		if ok {
			best = w
			witness = int64(m)
		}
	}
	var count any
	if witness != nil {
		count = int64(best)
	}
	return al.Inputs{"feasible": witness != nil, "flip_mask": witness, "flip_count": count, "original_cross_products": initial}, nil
}
func x103Alias(ctx context.Context, in al.Inputs) (any, error) {
	a, e := x103Matrix(in["included"], 1, 32, 1, 8)
	if e != nil {
		return nil, e
	}
	b, e := x103Matrix(in["omitted"], len(a), len(a), 1, 8)
	if e != nil {
		return nil, e
	}
	w, e := x103Ints(in["weights"], len(a), len(a))
	if e != nil {
		return nil, e
	}
	A, B := x103Convert(a), x103Convert(b)
	t := x103Transpose(A)
	for j, v := range w {
		if v <= 0 {
			return x103Err(al.Invalid)
		}
		for i := range t {
			t[i][j].Mul(t[i][j], x103I(v))
		}
	}
	inv := x103Inverse(x103Multiply(t, A))
	if inv == nil {
		return x103Err(al.Invalid)
	}
	return al.Inputs{"alias_matrix": x103RatM(x103Multiply(inv, x103Multiply(t, B)))}, nil
}
func x103G(ctx context.Context, in al.Inputs) (any, error) {
	a, e := x103Matrix(in["candidates"], 1, 12, 1, 6)
	if e != nil {
		return nil, e
	}
	p := len(a[0])
	b, e := x103Matrix(in["evaluation"], 1, 32, p, p)
	if e != nil {
		return nil, e
	}
	k, K := x103Int(in, "count", int64(p), int64(len(a)))
	if !K {
		return x103Err(al.Invalid)
	}
	A, B := x103Convert(a), x103Convert(b)
	var best *big.Rat
	var bestMask int
	var values []any
	for mask := 1; mask < 1<<uint(len(a)); mask++ {
		if ctx.Err() != nil {
			return x103Err(al.Canceled)
		}
		if int64(bits.OnesCount(uint(mask))) != k {
			continue
		}
		m := x103M{}
		for j, r := range A {
			if mask&(1<<uint(j)) != 0 {
				m = append(m, r)
			}
		}
		inv := x103Inverse(x103Multiply(x103Transpose(m), m))
		if inv == nil {
			continue
		}
		maximum := x103I(0)
		v := []any{}
		for _, r := range B {
			q := x103Dot(r, x103Mv(inv, r))
			if q.Cmp(maximum) > 0 {
				maximum = q
			}
			v = append(v, q.RatString())
		}
		if best == nil || maximum.Cmp(best) < 0 {
			best = maximum
			bestMask = mask
			values = v
		}
	}
	if best == nil {
		return al.Inputs{"feasible": false, "plan": nil}, nil
	}
	out := []any{}
	for j := range a {
		if bestMask&(1<<uint(j)) != 0 {
			out = append(out, int64(j))
		}
	}
	return al.Inputs{"feasible": true, "plan": al.Inputs{"ordinals": out, "maximum_variance_factor": best.RatString(), "evaluation_factors": values}}, nil
}
func x103GLS(ctx context.Context, in al.Inputs) (any, error) {
	a, e := x103Matrix(in["matrix"], 1, 16, 1, 8)
	if e != nil {
		return nil, e
	}
	y, e := x103Ints(in["response"], len(a), len(a))
	if e != nil {
		return nil, e
	}
	c, e := x103Matrix(in["covariance"], len(a), len(a), len(a), len(a))
	if e != nil {
		return nil, e
	}
	A, C, Y := x103Convert(a), x103Convert(c), x103Vec(y)
	if !x103PD(C, 1) {
		return x103Err(al.Invalid)
	}
	ci := x103Inverse(C)
	t := x103Multiply(x103Transpose(A), ci)
	inv := x103Inverse(x103Multiply(t, A))
	if inv == nil {
		return x103Err(al.Invalid)
	}
	b := x103Mv(inv, x103Mv(t, Y))
	r := x103Mv(A, b)
	for i := range r {
		r[i].Sub(Y[i], r[i])
	}
	return al.Inputs{"coefficients": x103RatVec(b), "model_coefficient_covariance": x103RatM(inv), "residual_weighted_square": x103Dot(r, x103Mv(ci, r)).RatString()}, nil
}
func x103PRESS(ctx context.Context, in al.Inputs) (any, error) {
	a, e := x103Matrix(in["matrix"], 1, 32, 1, 6)
	if e != nil {
		return nil, e
	}
	y, e := x103Ints(in["response"], len(a), len(a))
	if e != nil {
		return nil, e
	}
	groups, e := x103Ints(in["groups"], len(a), len(a))
	if e != nil {
		return nil, e
	}
	A, Y := x103Convert(a), x103Vec(y)
	seen := map[int64]bool{}
	out := []any{}
	all := true
	press := x103I(0)
	for _, g := range groups {
		if ctx.Err() != nil {
			return x103Err(al.Canceled)
		}
		if seen[g] {
			continue
		}
		seen[g] = true
		mx := x103M{}
		yy := []*big.Rat{}
		for i, r := range A {
			if groups[i] != g {
				mx = append(mx, r)
				yy = append(yy, Y[i])
			}
		}
		b, _ := x103Fit(mx, yy)
		if b == nil {
			all = false
			out = append(out, al.Inputs{"group": g, "defined": false, "predictions": []any{}, "squared_error": nil})
			continue
		}
		predictions := []any{}
		s := x103I(0)
		for i, r := range A {
			if groups[i] != g {
				continue
			}
			v := x103Dot(r, b)
			d := new(big.Rat).Sub(Y[i], v)
			s.Add(s, new(big.Rat).Mul(d, d))
			predictions = append(predictions, al.Inputs{"ordinal": int64(i), "prediction": v.RatString()})
		}
		press.Add(press, s)
		out = append(out, al.Inputs{"group": g, "defined": true, "predictions": predictions, "squared_error": s.RatString()})
	}
	var v any
	if all {
		v = press.RatString()
	}
	return al.Inputs{"groups": out, "all_defined": all, "press": v}, nil
}
func x103Stationary(ctx context.Context, in al.Inputs) (any, error) {
	a, e := x103Matrix(in["hessian"], 1, 8, 1, 8)
	if e != nil {
		return nil, e
	}
	if len(a) != len(a[0]) {
		return x103Err(al.Invalid)
	}
	g, e := x103Ints(in["gradient"], len(a), len(a))
	if e != nil {
		return nil, e
	}
	c, C := in["constant"].(int64)
	if !C {
		return x103Err(al.Invalid)
	}
	A, G := x103Convert(a), x103Vec(g)
	if !x103Sym(A) {
		return x103Err(al.Invalid)
	}
	inv := x103Inverse(A)
	if inv == nil {
		return x103Err(al.Invalid)
	}
	x := x103Mv(inv, G)
	for _, v := range x {
		v.Neg(v)
	}
	value := new(big.Rat).Add(x103I(c), new(big.Rat).Quo(x103Dot(G, x), x103I(2)))
	kind := "saddle"
	if x103PD(A, 1) {
		kind = "minimum"
	} else if x103PD(A, -1) {
		kind = "maximum"
	}
	return al.Inputs{"point": x103RatVec(x), "value": value.RatString(), "classification": kind}, nil
}
func x103Fieller(ctx context.Context, in al.Inputs) (any, error) {
	a, A := in["numerator_estimate"].(int64)
	b, B := in["denominator_estimate"].(int64)
	va, V := x103Int(in, "variance_numerator", 0, 1<<63-1)
	vb, W := x103Int(in, "variance_denominator", 0, 1<<63-1)
	cov, C := in["covariance"].(int64)
	q, Q := x103R(in["multiplier"])
	if !A || !B || !V || !W || !C || !Q {
		return x103Err(al.Invalid)
	}
	if new(big.Int).Mul(big.NewInt(va), big.NewInt(vb)).Cmp(new(big.Int).Mul(big.NewInt(cov), big.NewInt(cov))) < 0 {
		return x103Err(al.Invalid)
	}
	aa := new(big.Rat).Sub(new(big.Rat).Mul(x103I(b), x103I(b)), new(big.Rat).Mul(q, x103I(vb)))
	bb := new(big.Rat).Sub(new(big.Rat).Mul(q, x103I(cov)), new(big.Rat).Mul(x103I(a), x103I(b)))
	bb.Mul(bb, x103I(2))
	cc := new(big.Rat).Sub(new(big.Rat).Mul(x103I(a), x103I(a)), new(big.Rat).Mul(q, x103I(va)))
	kind := ""
	var lo, hi any
	root := func(c, d *big.Rat, s int64) al.Inputs {
		return al.Inputs{"center": c.RatString(), "radicand": d.RatString(), "sqrt_sign": s}
	}
	if aa.Sign() == 0 {
		if bb.Sign() == 0 {
			kind = "empty"
			if cc.Sign() <= 0 {
				kind = "all"
			}
		} else {
			v := new(big.Rat).Quo(new(big.Rat).Neg(cc), bb)
			if bb.Sign() > 0 {
				kind = "lower_closed_ray"
				hi = root(v, x103I(0), 0)
			} else {
				kind = "upper_closed_ray"
				lo = root(v, x103I(0), 0)
			}
		}
	} else {
		d := new(big.Rat).Sub(new(big.Rat).Mul(bb, bb), new(big.Rat).Mul(x103I(4), new(big.Rat).Mul(aa, cc)))
		if d.Sign() < 0 {
			kind = "empty"
			if aa.Sign() < 0 {
				kind = "all"
			}
		} else if d.Sign() == 0 {
			if aa.Sign() < 0 {
				kind = "all"
			} else {
				kind = "singleton"
				v := new(big.Rat).Quo(new(big.Rat).Neg(bb), new(big.Rat).Mul(x103I(2), aa))
				lo = root(v, x103I(0), 0)
				hi = lo
			}
		} else {
			center := new(big.Rat).Quo(new(big.Rat).Neg(bb), new(big.Rat).Mul(x103I(2), aa))
			rad := new(big.Rat).Quo(d, new(big.Rat).Mul(x103I(4), new(big.Rat).Mul(aa, aa)))
			lo = root(center, rad, -1)
			hi = root(center, rad, 1)
			kind = "closed_interval"
			if aa.Sign() < 0 {
				kind = "two_closed_rays"
			}
		}
	}
	return al.Inputs{"quadratic": x103RatVec([]*big.Rat{aa, bb, cc}), "set": kind, "lower": lo, "upper": hi}, nil
}
func x103Satter(ctx context.Context, in al.Inputs) (any, error) {
	a, e := x103Rows(in["components"], 1, 64)
	if e != nil {
		return nil, e
	}
	total, den := x103I(0), x103I(0)
	for _, v := range a {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return x103Err(al.Invalid)
		}
		c, C := x103Int(o, "variance", 0, 1<<63-1)
		d, D := x103Int(o, "df", 1, 1<<63-1)
		if !C || !D {
			return x103Err(al.Invalid)
		}
		total.Add(total, x103I(c))
		den.Add(den, new(big.Rat).Quo(new(big.Rat).Mul(x103I(c), x103I(c)), x103I(d)))
	}
	var df any
	if den.Sign() > 0 {
		df = new(big.Rat).Quo(new(big.Rat).Mul(total, total), den).RatString()
	}
	return al.Inputs{"total_variance": total.RatString(), "effective_df": df}, nil
}
func x103Blocks(ctx context.Context, in al.Inputs) (any, error) {
	t, T := x103Int(in, "treatment_count", 2, 6)
	b, B := x103Int(in, "block_count", 1, 6)
	if !T || !B {
		return x103Err(al.Invalid)
	}
	raw, e := x103Rows(in["rows"], 1, 64)
	if e != nil {
		return nil, e
	}
	A := x103M{}
	Y := []*big.Rat{}
	for _, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 3 {
			return x103Err(al.Invalid)
		}
		i, I := x103Int(o, "treatment", 0, t-1)
		j, J := x103Int(o, "block", 0, b-1)
		y, Yy := o["response"].(int64)
		if !I || !J || !Yy {
			return x103Err(al.Invalid)
		}
		r := make([]*big.Rat, b+t-1)
		for k := range r {
			r[k] = x103I(0)
		}
		r[j].SetInt64(1)
		if i > 0 {
			r[b+i-1].SetInt64(1)
		}
		A = append(A, r)
		Y = append(Y, x103I(y))
	}
	coeff, _ := x103Fit(A, Y)
	if coeff == nil {
		return x103Err(al.Invalid)
	}
	res := x103Mv(A, coeff)
	sq := x103I(0)
	for i, v := range res {
		d := new(big.Rat).Sub(Y[i], v)
		sq.Add(sq, new(big.Rat).Mul(d, d))
	}
	treat := []any{"0"}
	for _, v := range coeff[b:] {
		treat = append(treat, v.RatString())
	}
	return al.Inputs{"block_intercepts": x103RatVec(coeff[:b]), "treatment_contrasts_vs_zero": treat, "residual_square": sq.RatString()}, nil
}
func x103Hysteresis(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := x103Rows(in["knots"], 2, 256)
	if e != nil {
		return nil, e
	}
	type knot struct {
		x    int64
		diff *big.Rat
	}
	a := []knot{}
	for _, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 3 {
			return x103Err(al.Invalid)
		}
		x, X := o["x"].(int64)
		up, U := o["up"].(int64)
		down, D := o["down"].(int64)
		if !X || !U || !D || len(a) > 0 && x <= a[len(a)-1].x {
			return x103Err(al.Invalid)
		}
		a = append(a, knot{x, new(big.Rat).Sub(x103I(up), x103I(down))})
	}
	signed, absolute := x103I(0), x103I(0)
	for i := 1; i < len(a); i++ {
		if ctx.Err() != nil {
			return x103Err(al.Canceled)
		}
		l, h := a[i-1].diff, a[i].diff
		w := new(big.Rat).Sub(x103I(a[i].x), x103I(a[i-1].x))
		s := new(big.Rat).Quo(new(big.Rat).Mul(w, new(big.Rat).Add(l, h)), x103I(2))
		signed.Add(signed, s)
		if l.Sign()*h.Sign() < 0 {
			u, v := new(big.Rat).Abs(l), new(big.Rat).Abs(h)
			numerator := new(big.Rat).Add(new(big.Rat).Mul(u, u), new(big.Rat).Mul(v, v))
			den := new(big.Rat).Mul(x103I(2), new(big.Rat).Add(u, v))
			absolute.Add(absolute, new(big.Rat).Quo(new(big.Rat).Mul(w, numerator), den))
		} else {
			absolute.Add(absolute, new(big.Rat).Abs(s))
		}
	}
	return al.Inputs{"signed_area_up_minus_down": signed.RatString(), "absolute_area": absolute.RatString()}, nil
}
