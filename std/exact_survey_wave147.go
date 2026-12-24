package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
)

type w147R = big.Rat

func w147I(x int64) *w147R       { return new(w147R).SetInt64(x) }
func w147Add(a, b *w147R) *w147R { return new(w147R).Add(a, b) }
func w147Mul(a, b *w147R) *w147R { return new(w147R).Mul(a, b) }
func w147Sub(a, b *w147R) *w147R { return new(w147R).Sub(a, b) }
func w147Div(a, b *w147R) *w147R { return new(w147R).Quo(a, b) }
func w147Vec(n int) []*w147R {
	a := make([]*w147R, n)
	for i := range a {
		a[i] = w147I(0)
	}
	return a
}
func w147Wire(a []*w147R) []any {
	r := make([]any, len(a))
	for i, x := range a {
		r[i] = x.RatString()
	}
	return r
}
func w147Array(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w147Num(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func w147Nums(v any, lo, hi int64, min, max int) ([]int64, error) {
	a, e := w147Array(v, min, max)
	if e != nil {
		return nil, e
	}
	r := make([]int64, len(a))
	for i, x := range a {
		r[i], e = w147Num(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}
func w147Check(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func w147Poll(c context.Context, k int) error {
	if k%32 == 0 && c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	return nil
}
func w147Profile(c context.Context, p []*w147R, n int) (al.Inputs, error) {
	first := w147Vec(n)
	joint := make([][]*w147R, n)
	for i := range joint {
		joint[i] = w147Vec(n)
	}
	for mask, v := range p {
		if e := w147Poll(c, mask); e != nil {
			return nil, e
		}
		if v.Sign() == 0 {
			continue
		}
		for i := 0; i < n; i++ {
			if mask&(1<<i) == 0 {
				continue
			}
			first[i] = w147Add(first[i], v)
			for j := 0; j < n; j++ {
				if mask&(1<<j) != 0 {
					joint[i][j] = w147Add(joint[i][j], v)
				}
			}
		}
	}
	j := make([]any, n)
	for i, a := range joint {
		j[i] = w147Wire(a)
	}
	return al.Inputs{"mask_mass": w147Wire(p), "first_inclusion": w147Wire(first), "joint_inclusion": j}, nil
}
func w147Design(in al.Inputs, cap int) (int, []*w147R, error) {
	n0, e := w147Num(in["unit_count"], 1, int64(cap))
	if e != nil {
		return 0, nil, e
	}
	n := int(n0)
	w, e := w147Nums(in["mask_weights"], 0, 1000000, 1<<n, 1<<n)
	if e != nil {
		return 0, nil, e
	}
	sum := int64(0)
	for _, v := range w {
		sum += v
	}
	if sum == 0 {
		return 0, nil, al.Reject(al.Invalid)
	}
	p := w147Vec(len(w))
	for i, v := range w {
		p[i] = big.NewRat(v, sum)
	}
	return n, p, nil
}
func w147PPS(c context.Context, in al.Inputs) (any, error) {
	if e := w147Check(c, in, 2); e != nil {
		return nil, e
	}
	w, e := w147Nums(in["weights"], 1, 1000000, 1, 10)
	if e != nil {
		return nil, e
	}
	n := len(w)
	k, e := w147Num(in["count"], 0, int64(n))
	if e != nil {
		return nil, e
	}
	p := w147Vec(1 << n)
	p[0] = w147I(1)
	for s, v := range p {
		if e = w147Poll(c, s); e != nil {
			return nil, e
		}
		if v.Sign() == 0 || int64(bits.OnesCount(uint(s))) >= k {
			continue
		}
		total := int64(0)
		for i, x := range w {
			if s&(1<<i) == 0 {
				total += x
			}
		}
		for i, x := range w {
			if s&(1<<i) == 0 {
				j := s | (1 << i)
				p[j] = w147Add(p[j], w147Mul(v, big.NewRat(x, total)))
			}
		}
		p[s] = w147I(0)
	}
	return w147Profile(c, p, n)
}
func w147Pivotal(c context.Context, in al.Inputs) (any, error) {
	if e := w147Check(c, in, 2); e != nil {
		return nil, e
	}
	d, e := w147Num(in["denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	a, e := w147Nums(in["inclusion_numerators"], 0, d, 1, 10)
	if e != nil {
		return nil, e
	}
	sum := int64(0)
	for _, v := range a {
		sum += v
	}
	if sum%d != 0 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(a)
	p := w147Vec(1 << n)
	visits := 0
	var walk func([]int64, *w147R) error
	walk = func(a []int64, v *w147R) error {
		visits++
		if visits > 4096 {
			return al.Reject(al.Limit)
		}
		if e := w147Poll(c, visits); e != nil {
			return e
		}
		i, j, mask := -1, -1, 0
		for k, x := range a {
			if x == d {
				mask |= 1 << k
			} else if x != 0 {
				if i < 0 {
					i = k
				} else if j < 0 {
					j = k
				}
			}
		}
		if i < 0 {
			p[mask] = w147Add(p[mask], v)
			return nil
		}
		if j < 0 {
			return al.Reject(al.Invalid)
		}
		x, y := a[i], a[j]
		s := x + y
		b := append([]int64(nil), a...)
		var q *w147R
		if s <= d {
			q = big.NewRat(x, s)
			b[i], b[j] = s, 0
		} else {
			q = big.NewRat(d-y, 2*d-s)
			b[i], b[j] = d, s-d
		}
		if e := walk(b, w147Mul(v, q)); e != nil {
			return e
		}
		b = append([]int64(nil), a...)
		if s <= d {
			b[i], b[j] = 0, s
		} else {
			b[i], b[j] = s-d, d
		}
		return walk(b, w147Mul(v, w147Sub(w147I(1), q)))
	}
	if e = walk(a, w147I(1)); e != nil {
		return nil, e
	}
	return w147Profile(c, p, n)
}
func w147Quota(c context.Context, in al.Inputs) (any, error) {
	if e := w147Check(c, in, 3); e != nil {
		return nil, e
	}
	n0, e := w147Num(in["unit_count"], 1, 10)
	if e != nil {
		return nil, e
	}
	n := int(n0)
	k, e := w147Num(in["count"], 0, n0)
	if e != nil {
		return nil, e
	}
	q, e := w147Array(in["quotas"], 0, 12)
	if e != nil {
		return nil, e
	}
	type quota struct{ mask, lo, hi int }
	qs := []quota{}
	for _, v := range q {
		x, e := w147Nums(v, 0, int64((1<<n)-1), 3, 3)
		if e != nil {
			return nil, e
		}
		if x[1] > x[2] || x[2] > int64(bits.OnesCount(uint(x[0]))) {
			return nil, al.Reject(al.Invalid)
		}
		qs = append(qs, quota{int(x[0]), int(x[1]), int(x[2])})
	}
	p := w147Vec(1 << n)
	support := []int{}
	for s := range p {
		if e = w147Poll(c, s); e != nil {
			return nil, e
		}
		if int64(bits.OnesCount(uint(s))) != k {
			continue
		}
		ok := true
		for _, q := range qs {
			v := bits.OnesCount(uint(s & q.mask))
			if v < q.lo || v > q.hi {
				ok = false
				break
			}
		}
		if ok {
			support = append(support, s)
		}
	}
	if len(support) == 0 {
		return al.Inputs{"feasible": false, "support_count": int64(0), "design": nil}, nil
	}
	for _, s := range support {
		p[s] = big.NewRat(1, int64(len(support)))
	}
	v, e := w147Profile(c, p, n)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"feasible": true, "support_count": int64(len(support)), "design": v}, nil
}
func w147DualFrame(c context.Context, in al.Inputs) (any, error) {
	if e := w147Check(c, in, 5); e != nil {
		return nil, e
	}
	n0, e := w147Num(in["unit_count"], 1, 10)
	if e != nil {
		return nil, e
	}
	n := int(n0)
	a, e := w147Num(in["frame_a"], 0, int64((1<<n)-1))
	if e != nil {
		return nil, e
	}
	b, e := w147Num(in["frame_b"], 0, int64((1<<n)-1))
	if e != nil {
		return nil, e
	}
	ka, e := w147Num(in["count_a"], 0, int64(bits.OnesCount64(uint64(a))))
	if e != nil {
		return nil, e
	}
	kb, e := w147Num(in["count_b"], 0, int64(bits.OnesCount64(uint64(b))))
	if e != nil {
		return nil, e
	}
	masks := func(f, k int64) []int {
		r := []int{}
		for s := int64(0); s < 1<<n; s++ {
			if s&^f == 0 && int64(bits.OnesCount64(uint64(s))) == k {
				r = append(r, int(s))
			}
		}
		return r
	}
	A, B := masks(a, ka), masks(b, kb)
	p := w147Vec(1 << n)
	w := big.NewRat(1, int64(len(A)*len(B)))
	for i, x := range A {
		if e = w147Poll(c, i); e != nil {
			return nil, e
		}
		for _, y := range B {
			p[x|y] = w147Add(p[x|y], w)
		}
	}
	return w147Profile(c, p, n)
}
func w147First(p []*w147R, n int) []*w147R {
	a := w147Vec(n)
	for s, w := range p {
		for i := 0; i < n; i++ {
			if s&(1<<i) != 0 {
				a[i] = w147Add(a[i], w)
			}
		}
	}
	return a
}
func w147Ratio(c context.Context, in al.Inputs) (any, error) {
	if e := w147Check(c, in, 4); e != nil {
		return nil, e
	}
	n, p, e := w147Design(in, 10)
	if e != nil {
		return nil, e
	}
	x, e := w147Nums(in["auxiliary"], 0, 1000000, n, n)
	if e != nil {
		return nil, e
	}
	y, e := w147Nums(in["values"], -1000000, 1000000, n, n)
	if e != nil {
		return nil, e
	}
	sx, sy := int64(0), int64(0)
	pi := w147First(p, n)
	for i := 0; i < n; i++ {
		sx += x[i]
		sy += y[i]
		if pi[i].Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	if sx == 0 {
		return nil, al.Reject(al.Invalid)
	}
	truth := big.NewRat(sy, sx)
	defined, mean, mse := w147I(0), w147I(0), w147I(0)
	rows := make([]any, 0)
	for s, w := range p {
		if e = w147Poll(c, s); e != nil {
			return nil, e
		}
		if w.Sign() == 0 {
			continue
		}
		a, b := w147I(0), w147I(0)
		for i := 0; i < n; i++ {
			if s&(1<<i) != 0 {
				a = w147Add(a, w147Div(w147I(y[i]), pi[i]))
				b = w147Add(b, w147Div(w147I(x[i]), pi[i]))
			}
		}
		var estimate any
		if b.Sign() != 0 {
			z := w147Div(a, b)
			estimate = z.RatString()
			defined = w147Add(defined, w)
			mean = w147Add(mean, w147Mul(w, z))
			err := w147Sub(z, truth)
			mse = w147Add(mse, w147Mul(w, w147Mul(err, err)))
		}
		rows = append(rows, al.Inputs{"mask": int64(s), "mass": w.RatString(), "estimate": estimate})
	}
	var bias, conditionalMSE any
	if defined.Sign() != 0 {
		bias = w147Sub(w147Div(mean, defined), truth).RatString()
		conditionalMSE = w147Div(mse, defined).RatString()
	}
	return al.Inputs{"population_ratio": truth.RatString(), "defined_mass": defined.RatString(), "undefined_mass": w147Sub(w147I(1), defined).RatString(), "conditional_bias": bias, "conditional_mse": conditionalMSE, "rows": rows}, nil
}
func w147Worst(c context.Context, in al.Inputs) (any, error) {
	if e := w147Check(c, in, 3); e != nil {
		return nil, e
	}
	n, p, e := w147Design(in, 8)
	if e != nil {
		return nil, e
	}
	a, e := w147Array(in["bounds"], n, n)
	if e != nil {
		return nil, e
	}
	lo, hi := make([]int64, n), make([]int64, n)
	for i, v := range a {
		r, e := w147Nums(v, -1000000, 1000000, 2, 2)
		if e != nil {
			return nil, e
		}
		if r[0] > r[1] {
			return nil, al.Reject(al.Invalid)
		}
		lo[i], hi[i] = r[0], r[1]
	}
	pi := w147First(p, n)
	for _, v := range pi {
		if v.Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	Q := make([][]*w147R, n)
	for i := range Q {
		Q[i] = w147Vec(n)
	}
	for s, w := range p {
		for i := 0; i < n; i++ {
			if s&(1<<i) == 0 {
				continue
			}
			for j := 0; j < n; j++ {
				if s&(1<<j) != 0 {
					Q[i][j] = w147Add(Q[i][j], w)
				}
			}
		}
	}
	for i := range Q {
		for j := range Q[i] {
			Q[i][j] = w147Sub(w147Div(Q[i][j], w147Mul(pi[i], pi[j])), w147I(1))
		}
	}
	var best *w147R
	var witness []any
	bestMask := 0
	for s := 0; s < 1<<n; s++ {
		if e = w147Poll(c, s); e != nil {
			return nil, e
		}
		y := append([]int64(nil), lo...)
		for i := range y {
			if s&(1<<i) != 0 {
				y[i] = hi[i]
			}
		}
		v := w147I(0)
		for i, x := range y {
			for j, z := range y {
				v = w147Add(v, w147Mul(Q[i][j], w147I(x*z)))
			}
		}
		if best == nil || v.Cmp(best) > 0 {
			best = v
			bestMask = s
			witness = make([]any, n)
			for i, x := range y {
				witness[i] = x
			}
		}
	}
	return al.Inputs{"maximum_variance": best.RatString(), "upper_endpoint_mask": int64(bestMask), "witness": witness}, nil
}
func w147Exchange(c context.Context, in al.Inputs) (any, error) {
	if e := w147Check(c, in, 3); e != nil {
		return nil, e
	}
	n, p, e := w147Design(in, 10)
	if e != nil {
		return nil, e
	}
	groups, e := w147Nums(in["groups"], 0, 1000000, n, n)
	if e != nil {
		return nil, e
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if groups[i] != groups[j] {
				continue
			}
			for s, v := range p {
				if e = w147Poll(c, s); e != nil {
					return nil, e
				}
				t := s
				if ((s >> i) & 1) != ((s >> j) & 1) {
					t = s ^ (1 << i) ^ (1 << j)
				}
				if v.Cmp(p[t]) != 0 {
					return al.Inputs{"invariant": false, "witness": al.Inputs{"left": int64(i), "right": int64(j), "mask": int64(s), "swapped_mask": int64(t), "mass": v.RatString(), "swapped_mass": p[t].RatString()}}, nil
				}
			}
		}
	}
	return al.Inputs{"invariant": true, "witness": nil}, nil
}
func w147Response(c context.Context, in al.Inputs) (any, error) {
	if e := w147Check(c, in, 4); e != nil {
		return nil, e
	}
	n, p, e := w147Design(in, 10)
	if e != nil {
		return nil, e
	}
	d, e := w147Num(in["denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	r, e := w147Nums(in["response_numerators"], 0, d, n, n)
	if e != nil {
		return nil, e
	}
	q := w147Vec(len(p))
	for s, w := range p {
		if e = w147Poll(c, s); e != nil {
			return nil, e
		}
		if w.Sign() == 0 {
			continue
		}
		for t := s; ; t = (t - 1) & s {
			v := w
			for i, x := range r {
				if s&(1<<i) != 0 {
					if t&(1<<i) != 0 {
						v = w147Mul(v, big.NewRat(x, d))
					} else {
						v = w147Mul(v, big.NewRat(d-x, d))
					}
				}
			}
			q[t] = w147Add(q[t], v)
			if t == 0 {
				break
			}
		}
	}
	out, e := w147Profile(c, q, n)
	if e != nil {
		return nil, e
	}
	count := w147Vec(n + 1)
	for i, x := range q {
		k := bits.OnesCount(uint(i))
		count[k] = w147Add(count[k], x)
	}
	out["response_count_mass"] = w147Wire(count)
	return out, nil
}
func registerSurveyWave147(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"design.successive_pps_subset_law_int", al.Ports{"weights": al.Array, "count": al.Int}, w147PPS},
		{"design.ordered_pivotal_subset_law_int", al.Ports{"denominator": al.Int, "inclusion_numerators": al.Array}, w147Pivotal},
		{"design.uniform_joint_quota_subset_law_int", al.Ports{"unit_count": al.Int, "count": al.Int, "quotas": al.Array}, w147Quota},
		{"design.independent_overlapping_frame_srs_union_law_int", al.Ports{"unit_count": al.Int, "frame_a": al.Int, "frame_b": al.Int, "count_a": al.Int, "count_b": al.Int}, w147DualFrame},
		{"metrics.finite_design_hajek_ratio_distribution_int", al.Ports{"unit_count": al.Int, "mask_weights": al.Array, "auxiliary": al.Array, "values": al.Array}, w147Ratio},
		{"metrics.finite_design_ht_box_maximum_variance_int", al.Ports{"unit_count": al.Int, "mask_weights": al.Array, "bounds": al.Array}, w147Worst},
		{"design.audit_finite_subset_law_group_exchangeability_int", al.Ports{"unit_count": al.Int, "mask_weights": al.Array, "groups": al.Array}, w147Exchange},
		{"design.independent_nonresponse_thinned_subset_law_int", al.Ports{"unit_count": al.Int, "mask_weights": al.Array, "denominator": al.Int, "response_numerators": al.Array}, w147Response},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}
