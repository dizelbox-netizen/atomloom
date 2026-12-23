package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerExactTransformsSurvival(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "math.number_theoretic_transform_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "prime": al.Int, "root": al.Int, "inverse": al.Bool}, Output: al.Array, Effect: al.Pure}, Apply: transform33NTT},
		{Descriptor: al.Spec{Name: "math.binomial_transform_int", Version: "1.0.0", Inputs: al.Ports{"values": al.Array, "inverse": al.Bool}, Output: al.Array, Effect: al.Pure}, Apply: transform33Binomial},
		{Descriptor: al.Spec{Name: "math.set_partition_block_counts_int", Version: "1.0.0", Inputs: al.Ports{"elements": al.Int}, Output: al.Array, Effect: al.Pure}, Apply: transform33Partitions},
		{Descriptor: al.Spec{Name: "probability.dirichlet_multinomial_count_probability_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: transform33Dirichlet},
		{Descriptor: al.Spec{Name: "metrics.nelson_aalen_hazard_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: transform33Hazard},
		{Descriptor: al.Spec{Name: "metrics.harrell_survival_concordance_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: transform33Concordance},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func transform33Pow(a, e, p int64) int64 {
	r := int64(1)
	for e > 0 {
		if e&1 != 0 {
			r = r * a % p
		}
		a = a * a % p
		e >>= 1
	}
	return r
}
func transform33NTT(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["values"], 128)
	if e != nil {
		return nil, e
	}
	p, ok := in["prime"].(int64)
	r, ok2 := in["root"].(int64)
	inv, ok3 := in["inverse"].(bool)
	n := int64(len(a))
	if len(in) != 4 || !ok || !ok2 || !ok3 || p < 2 || p > 65521 || r < 1 || r >= p || n&(n-1) != 0 || (p-1)%n != 0 {
		return nil, al.Reject(al.Invalid)
	}
	for i := int64(2); i*i <= p; i++ {
		if p%i == 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	if transform33Pow(r, n, p) != 1 || n > 1 && transform33Pow(r, n/2, p) == 1 {
		return nil, al.Reject(al.Invalid)
	}
	if inv {
		r = transform33Pow(r, p-2, p)
	}
	// In-place radix-2 butterflies after bit reversal.
	for i, j := 1, 0; i < len(a); i++ {
		bit := len(a) >> 1
		for j&bit != 0 {
			j ^= bit
			bit >>= 1
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for i, v := range a {
		a[i] = v % p
		if a[i] < 0 {
			a[i] += p
		}
	}
	for width := 2; width <= len(a); width *= 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		w := transform33Pow(r, n/int64(width), p)
		for i := 0; i < len(a); i += width {
			f := int64(1)
			for j := 0; j < width/2; j++ {
				u, v := a[i+j], a[i+j+width/2]*f%p
				a[i+j] = (u + v) % p
				a[i+j+width/2] = (u - v + p) % p
				f = f * w % p
			}
		}
	}
	scale := int64(1)
	if inv {
		scale = transform33Pow(n, p-2, p)
	}
	out := []any{}
	for _, v := range a {
		out = append(out, v*scale%p)
	}
	return inferenceFinish(ctx, out)
}
func transform33Binomial(ctx context.Context, in al.Inputs) (any, error) {
	a, e := discrete29BigArray(ctx, in["values"], 128)
	if e != nil {
		return nil, e
	}
	inv, ok := in["inverse"].(bool)
	if len(in) != 2 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]*big.Int, len(a))
	for n := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := new(big.Int)
		for k := 0; k <= n; k++ {
			v := new(big.Int).Mul(new(big.Int).Binomial(int64(n), int64(k)), a[k])
			if inv && (n-k)%2 != 0 {
				s.Sub(s, v)
			} else {
				s.Add(s, v)
			}
		}
		out[n] = s
	}
	return discrete29Strings(ctx, out)
}
func transform33Partitions(ctx context.Context, in al.Inputs) (any, error) {
	n, ok := in["elements"].(int64)
	if len(in) != 1 || !ok || n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if n > 64 {
		return nil, al.Reject(al.Limit)
	}
	row := []*big.Int{big.NewInt(1)}
	for i := int64(1); i <= n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Int, i+1)
		for k := range next {
			next[k] = new(big.Int)
			if k < len(row) {
				next[k].Mul(row[k], big.NewInt(int64(k)))
			}
			if k > 0 {
				next[k].Add(next[k], row[k-1])
			}
		}
		row = next
	}
	return discrete29Strings(ctx, row)
}
func transform33Dirichlet(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 16)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var total, alpha int64
	num := big.NewInt(1)
	for _, r := range rows {
		v, e := inferenceRow(ctx, r, "alpha", "count")
		if e != nil {
			return nil, e
		}
		if v[0] < 1 || v[0] > 128 || v[1] < 0 || v[1] > 128 {
			return nil, al.Reject(al.Invalid)
		}
		alpha += v[0]
		total += v[1]
		if total > 128 {
			return nil, al.Reject(al.Limit)
		}
		num.Mul(num, new(big.Int).Binomial(v[0]+v[1]-1, v[1]))
	}
	den := new(big.Int).Binomial(alpha+total-1, total)
	return inferenceFinish(ctx, al.Inputs{"trials": total, "categories": int64(len(rows)), "probability": inferenceRatio(num, den)})
}

type transform33Observation struct {
	time, score int64
	event       bool
}

func transform33Observations(ctx context.Context, in al.Inputs, score bool) ([]transform33Observation, error) {
	cap := 256
	if score {
		cap = 1024
	}
	rows, e := inferenceArray(ctx, in["observations"], cap)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]transform33Observation, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || (!score && len(r) != 2) || (score && len(r) != 3) {
			return nil, al.Reject(al.Invalid)
		}
		t, ok := r["time"].(int64)
		ev, ok2 := r["event"].(bool)
		if !ok || !ok2 || t < 0 {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = transform33Observation{time: t, event: ev}
		if score {
			s, ok := r["score"].(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			out[i].score = s
		}
	}
	return out, nil
}
func transform33Hazard(ctx context.Context, in al.Inputs) (any, error) {
	a, e := transform33Observations(ctx, in, false)
	if e != nil {
		return nil, e
	}
	sort.Slice(a, func(i, j int) bool { return a[i].time < a[j].time })
	cumulative, variance := new(big.Rat), new(big.Rat)
	out := []any{}
	for i := 0; i < len(a); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := i
		var d, c int64
		for j < len(a) && a[j].time == a[i].time {
			if a[j].event {
				d++
			} else {
				c++
			}
			j++
		}
		risk := int64(len(a) - i)
		increment := big.NewRat(d, risk)
		cumulative.Add(cumulative, increment)
		variance.Add(variance, big.NewRat(d, risk*risk))
		out = append(out, al.Inputs{"time": a[i].time, "at_risk": risk, "events": d, "censored": c, "increment": inferenceRat(increment), "cumulative_hazard": inferenceRat(cumulative), "variance_estimate": inferenceRat(variance)})
		i = j
	}
	return inferenceFinish(ctx, out)
}
func transform33Concordance(ctx context.Context, in al.Inputs) (any, error) {
	a, e := transform33Observations(ctx, in, true)
	if e != nil {
		return nil, e
	}
	var conc, disc, tied int64
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !x.event {
			continue
		}
		for _, y := range a {
			if x.time >= y.time {
				continue
			}
			if x.score > y.score {
				conc++
			} else if x.score < y.score {
				disc++
			} else {
				tied++
			}
		}
	}
	n := conc + disc + tied
	var value any
	if n > 0 {
		value = inferenceRat(big.NewRat(2*conc+tied, 2*n))
	}
	return inferenceFinish(ctx, al.Inputs{"comparable_pairs": n, "concordant": conc, "discordant": disc, "tied_score": tied, "concordance": value})
}
