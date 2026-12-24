package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerScienceWave76(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "science.galton_watson_population_pmf_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Int, "offspring_weights": al.Array, "generations": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76Branch},
		{Descriptor: al.Spec{Name: "science.neutral_wright_fisher_mutation_pmf_int", Version: "1.0.0", Inputs: al.Ports{"population": al.Int, "initial_count": al.Int, "mutation_forward": al.Int, "mutation_backward": al.Int, "scale": al.Int, "generations": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76WF},
		{Descriptor: al.Spec{Name: "science.leslie_age_projection_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Array, "fecundity": al.Array, "survival": al.Array, "scale": al.Int, "terminal_retains": al.Bool, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76Leslie},
		{Descriptor: al.Spec{Name: "science.density_consumer_resource_steps_int", Version: "1.0.0", Inputs: al.Ports{"resource": al.Int, "consumer": al.Int, "capacity": al.Int, "growth": al.Object, "encounter": al.Object, "conversion": al.Object, "mortality": al.Object, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76Consumer},
		{Descriptor: al.Spec{Name: "science.sir_mass_conserving_steps_int", Version: "1.0.0", Inputs: al.Ports{"susceptible": al.Int, "infectious": al.Int, "removed": al.Int, "contact": al.Object, "removal": al.Object, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76SIR},
		{Descriptor: al.Spec{Name: "science.conservative_graph_diffusion_steps_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Array, "capacities": al.Array, "edges": al.Records, "scale": al.Int, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76Diffusion},
		{Descriptor: al.Spec{Name: "science.crank_nicolson_heat_steps_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Array, "ratio": al.Object, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76Heat},
		{Descriptor: al.Spec{Name: "science.periodic_upwind_transport_steps_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Array, "courant": al.Object, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76Transport},
		{Descriptor: al.Spec{Name: "science.audit_stoichiometric_extent_replay_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Array, "changes": al.Array, "conservation_vectors": al.Array, "events": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: s76Extent},
		{Descriptor: al.Spec{Name: "science.elementary_cellular_ring_steps_int", Version: "1.0.0", Inputs: al.Ports{"initial": al.Array, "rule": al.Int, "steps": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: s76CA},
		{Descriptor: al.Spec{Name: "science.harmonic_verlet_steps_int", Version: "1.0.0", Inputs: al.Ports{"position": al.Int, "momentum": al.Int, "stiffness": al.Object, "step_size": al.Object, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: s76Verlet},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func s76Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func s76I(x int64) *big.Int         { return big.NewInt(x) }
func s76R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func s76Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func s76Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func s76Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func s76Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func s76Sq(a *big.Rat) *big.Rat     { return s76Mul(a, a) }
func s76Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(a))
	for i, v := range a {
		x, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = x
	}
	return out, nil
}
func s76Matrix(ctx context.Context, v any, min, max, dim int) ([][]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	out := make([][]int64, len(a))
	for i, v := range a {
		x, e := s76Ints(ctx, v, dim, dim)
		if e != nil {
			return nil, e
		}
		out[i] = x
	}
	return out, nil
}
func s76Ratio(ctx context.Context, v any) (*big.Rat, error) {
	x, e := inferenceRow(ctx, v, "numerator", "denominator")
	if e != nil {
		return nil, e
	}
	if x[1] <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	return big.NewRat(x[0], x[1]), nil
}
func s76Steps(ctx context.Context, v any, max int64) (int64, error) {
	if ctx.Err() != nil {
		return 0, al.Reject(al.Canceled)
	}
	x, ok := v.(int64)
	if !ok || x < 0 || x > max {
		return 0, al.Reject(al.Invalid)
	}
	return x, nil
}
func s76Vector(x []int64, nonnegative bool) ([]*big.Rat, error) {
	a := make([]*big.Rat, len(x))
	for i, v := range x {
		if nonnegative && v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		a[i] = s76R(v)
	}
	return a, nil
}
func s76Wire(x []*big.Rat) []any {
	out := []any{}
	for _, v := range x {
		out = append(out, v.RatString())
	}
	return out
}
func s76Sum(x []*big.Rat) *big.Rat {
	s := new(big.Rat)
	for _, v := range x {
		s.Add(s, v)
	}
	return s
}
func s76Zero(n int) []*big.Rat {
	z := make([]*big.Rat, n)
	for i := range z {
		z[i] = new(big.Rat)
	}
	return z
}
func s76Bound(out []any) error { return wave12Cap(out) }
func s76Branch(ctx context.Context, in al.Inputs) (any, error) {
	w, e := s76Ints(ctx, in["offspring_weights"], 1, 9)
	if e != nil {
		return nil, e
	}
	initial, ok := in["initial"].(int64)
	g, e := s76Steps(ctx, in["generations"], 6)
	if e != nil {
		return nil, e
	}
	if !ok || initial < 0 || initial > 64 {
		return s76Err(al.Invalid)
	}
	sum := int64(0)
	max := 0
	for i, v := range w {
		if v < 0 || v > 1000000 {
			return s76Err(al.Invalid)
		}
		sum += v
		if v > 0 {
			max = i
		}
	}
	if sum == 0 {
		return s76Err(al.Invalid)
	}
	// Refuse any support exceeding 64 before computing; no overflow bucket.
	bound := initial
	peak := bound
	for k := int64(0); k < g; k++ {
		bound *= int64(max)
		if bound > 64 {
			return s76Err(al.Limit)
		}
		if bound > peak {
			peak = bound
		}
	}
	// Conditional offspring-sum distributions for parent counts 0..peak.
	cond := make([][]*big.Rat, peak+1)
	cond[0] = []*big.Rat{s76R(1)}
	prob := []*big.Rat{}
	for _, v := range w[:max+1] {
		prob = append(prob, big.NewRat(v, sum))
	}
	// Only parent sizes present before the last generation are needed.
	parents := initial
	needed := int64(0)
	for k := int64(0); k < g; k++ {
		if parents > needed {
			needed = parents
		}
		parents *= int64(max)
	}
	for k := int64(1); k <= needed; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		z := s76Zero(int(k)*max + 1)
		for i, v := range cond[k-1] {
			for j, p := range prob {
				z[i+j].Add(z[i+j], s76Mul(v, p))
			}
		}
		cond[k] = z
	}
	pmf := s76Zero(int(initial) + 1)
	pmf[initial] = s76R(1)
	out := []any{}
	for k := int64(0); k <= g; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		out = append(out, al.Inputs{"generation": k, "probabilities_by_count": s76Wire(pmf), "extinction_probability": pmf[0].RatString()})
		if e := s76Bound(out); e != nil {
			return nil, e
		}
		if k == g {
			break
		}
		z := s76Zero((len(pmf)-1)*max + 1)
		for i, v := range pmf {
			if v.Sign() == 0 {
				continue
			}
			for j, p := range cond[i] {
				z[j].Add(z[j], s76Mul(v, p))
			}
		}
		pmf = z
	}
	return wave12Finish(ctx, out)
}
func s76WF(ctx context.Context, in al.Inputs) (any, error) {
	g, e := s76Steps(ctx, in["generations"], 8)
	if e != nil {
		return nil, e
	}
	n, a := in["population"].(int64)
	k, b := in["initial_count"].(int64)
	u, c := in["mutation_forward"].(int64)
	v, d := in["mutation_backward"].(int64)
	scale, f := in["scale"].(int64)
	if !a || !b || !c || !d || !f || n < 1 || n > 24 || k < 0 || k > n || scale < 1 || scale > 1000000 || u < 0 || u > scale || v < 0 || v > scale {
		return s76Err(al.Invalid)
	}
	den := s76I(n * scale)
	power := new(big.Int).Exp(den, s76I(n), nil)
	matrix := make([][]*big.Rat, n+1)
	for i := int64(0); i <= n; i++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		num := s76I(i*(scale-v) + (n-i)*u)
		opp := new(big.Int).Sub(den, num)
		matrix[i] = s76Zero(int(n) + 1)
		for j := int64(0); j <= n; j++ {
			mass := new(big.Int).Binomial(n, j)
			mass.Mul(mass, new(big.Int).Exp(num, s76I(j), nil))
			mass.Mul(mass, new(big.Int).Exp(opp, s76I(n-j), nil))
			matrix[i][j].SetFrac(mass, power)
		}
	}
	state := s76Zero(int(n) + 1)
	state[k] = s76R(1)
	out := []any{}
	for step := int64(0); step <= g; step++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		mean := new(big.Rat)
		for i, v := range state {
			mean.Add(mean, s76Mul(v, s76R(int64(i))))
		}
		out = append(out, al.Inputs{"generation": step, "probabilities_by_count": s76Wire(state), "expected_count": mean.RatString()})
		if step == g {
			break
		}
		next := s76Zero(int(n) + 1)
		for i, v := range state {
			for j, w := range matrix[i] {
				next[j].Add(next[j], s76Mul(v, w))
			}
		}
		state = next
	}
	return wave12Finish(ctx, out)
}
func s76Leslie(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s76Ints(ctx, in["initial"], 2, 16)
	if e != nil {
		return nil, e
	}
	n := len(x)
	fec, e := s76Ints(ctx, in["fecundity"], n, n)
	if e != nil {
		return nil, e
	}
	surv, e := s76Ints(ctx, in["survival"], n, n)
	if e != nil {
		return nil, e
	}
	g, e := s76Steps(ctx, in["steps"], 32)
	if e != nil {
		return nil, e
	}
	scale, ok := in["scale"].(int64)
	retain, rok := in["terminal_retains"].(bool)
	if !ok || !rok || scale <= 0 || !retain && surv[n-1] != 0 {
		return s76Err(al.Invalid)
	}
	state, e := s76Vector(x, true)
	if e != nil {
		return nil, e
	}
	for i, v := range fec {
		if v < 0 || surv[i] < 0 || surv[i] > scale {
			return s76Err(al.Invalid)
		}
	}
	out := []any{al.Inputs{"step": int64(0), "ages": s76Wire(state), "total": s76Sum(state).RatString(), "births": "0", "deaths": "0"}}
	for k := int64(1); k <= g; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		next := s76Zero(n)
		deaths := new(big.Rat)
		for i, v := range state {
			next[0].Add(next[0], s76Mul(v, big.NewRat(fec[i], scale)))
			s := s76Mul(v, big.NewRat(surv[i], scale))
			deaths.Add(deaths, s76Sub(v, s))
			if i+1 < n {
				next[i+1].Add(next[i+1], s)
			} else if retain {
				next[i].Add(next[i], s)
			}
		}
		out = append(out, al.Inputs{"step": k, "ages": s76Wire(next), "total": s76Sum(next).RatString(), "births": next[0].RatString(), "deaths": deaths.RatString()})
		state = next
	}
	return wave12Finish(ctx, out)
}
func s76Consumer(ctx context.Context, in al.Inputs) (any, error) {
	steps, e := s76Steps(ctx, in["steps"], 8)
	if e != nil {
		return nil, e
	}
	r, a := in["resource"].(int64)
	c, b := in["consumer"].(int64)
	cap, ok := in["capacity"].(int64)
	if !a || !b || !ok || r < 0 || c < 0 || cap <= 0 {
		return s76Err(al.Invalid)
	}
	growth, e := s76Ratio(ctx, in["growth"])
	if e != nil {
		return nil, e
	}
	enc, e := s76Ratio(ctx, in["encounter"])
	if e != nil {
		return nil, e
	}
	conv, e := s76Ratio(ctx, in["conversion"])
	if e != nil {
		return nil, e
	}
	mort, e := s76Ratio(ctx, in["mortality"])
	if e != nil {
		return nil, e
	}
	if growth.Sign() < 0 || enc.Sign() < 0 || conv.Sign() < 0 || conv.Cmp(s76R(1)) > 0 || mort.Sign() < 0 || mort.Cmp(s76R(1)) > 0 {
		return s76Err(al.Invalid)
	}
	resource, consumer := s76R(r), s76R(c)
	out := []any{}
	for k := int64(0); k <= steps; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		out = append(out, al.Inputs{"step": k, "resource": resource.RatString(), "consumer": consumer.RatString()})
		if e := s76Bound(out); e != nil {
			return nil, e
		}
		if k == steps {
			break
		}
		regen := s76Mul(s76Mul(growth, resource), s76Sub(s76R(1), s76Div(resource, s76R(cap))))
		use := s76Mul(enc, s76Mul(resource, consumer))
		nextR := s76Sub(s76Add(resource, regen), use)
		nextC := s76Add(s76Sub(consumer, s76Mul(mort, consumer)), s76Mul(conv, use))
		if nextR.Sign() < 0 || nextC.Sign() < 0 {
			return s76Err(al.Invalid)
		}
		resource, consumer = nextR, nextC
	}
	return wave12Finish(ctx, out)
}
func s76SIR(ctx context.Context, in al.Inputs) (any, error) {
	steps, e := s76Steps(ctx, in["steps"], 8)
	if e != nil {
		return nil, e
	}
	s, a := in["susceptible"].(int64)
	i, b := in["infectious"].(int64)
	r, c := in["removed"].(int64)
	if !a || !b || !c || s < 0 || i < 0 || r < 0 {
		return s76Err(al.Invalid)
	}
	beta, e := s76Ratio(ctx, in["contact"])
	if e != nil {
		return nil, e
	}
	gamma, e := s76Ratio(ctx, in["removal"])
	if e != nil {
		return nil, e
	}
	if beta.Sign() < 0 || beta.Cmp(s76R(1)) > 0 || gamma.Sign() < 0 || gamma.Cmp(s76R(1)) > 0 {
		return s76Err(al.Invalid)
	}
	S, I, R := s76R(s), s76R(i), s76R(r)
	total := s76Add(s76Add(S, I), R)
	if total.Sign() == 0 {
		return s76Err(al.Invalid)
	}
	out := []any{}
	for k := int64(0); k <= steps; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		out = append(out, al.Inputs{"step": k, "susceptible": S.RatString(), "infectious": I.RatString(), "removed": R.RatString()})
		if e := s76Bound(out); e != nil {
			return nil, e
		}
		if k == steps {
			break
		}
		f := s76Div(s76Mul(beta, s76Mul(S, I)), total)
		g := s76Mul(gamma, I)
		S, I, R = s76Sub(S, f), s76Add(s76Sub(I, g), f), s76Add(R, g)
	}
	return wave12Finish(ctx, out)
}
func s76Diffusion(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s76Ints(ctx, in["initial"], 2, 32)
	if e != nil {
		return nil, e
	}
	caps, e := s76Ints(ctx, in["capacities"], len(x), len(x))
	if e != nil {
		return nil, e
	}
	steps, e := s76Steps(ctx, in["steps"], 32)
	if e != nil {
		return nil, e
	}
	scale, ok := in["scale"].(int64)
	if !ok || scale <= 0 {
		return s76Err(al.Invalid)
	}
	raw, ok := in["edges"].([]any)
	if !ok || len(raw) > 128 {
		return s76Err(al.Invalid)
	}
	type edge struct {
		i, j int
		w    int64
	}
	edges := []edge{}
	incident := make([]*big.Int, len(x))
	for i, v := range caps {
		if v <= 0 {
			return s76Err(al.Invalid)
		}
		incident[i] = new(big.Int)
	}
	seen := map[[2]int64]bool{}
	for _, r := range raw {
		v, e := inferenceRow(ctx, r, "from", "to", "conductance")
		if e != nil {
			return nil, e
		}
		i, j, w := v[0], v[1], v[2]
		key := [2]int64{i, j}
		if i < 0 || j <= i || j >= int64(len(x)) || w <= 0 || seen[key] {
			return s76Err(al.Invalid)
		}
		seen[key] = true
		edges = append(edges, edge{int(i), int(j), w})
		incident[i].Add(incident[i], s76I(w))
		incident[j].Add(incident[j], s76I(w))
	}
	for i, v := range incident {
		if v.Cmp(new(big.Int).Mul(s76I(caps[i]), s76I(scale))) > 0 {
			return s76Err(al.Invalid)
		}
	}
	state, e := s76Vector(x, true)
	if e != nil {
		return nil, e
	}
	total := s76Sum(state)
	out := []any{}
	for k := int64(0); k <= steps; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		out = append(out, al.Inputs{"step": k, "masses": s76Wire(state), "total": total.RatString()})
		if k == steps {
			break
		}
		next := s76Zero(len(x))
		for i, v := range state {
			next[i].Set(v)
		}
		for _, a := range edges {
			f := s76Mul(big.NewRat(a.w, scale), s76Sub(s76Div(state[a.i], s76R(caps[a.i])), s76Div(state[a.j], s76R(caps[a.j]))))
			next[a.i].Sub(next[a.i], f)
			next[a.j].Add(next[a.j], f)
		}
		state = next
	}
	return wave12Finish(ctx, out)
}
func s76Heat(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s76Ints(ctx, in["initial"], 3, 32)
	if e != nil {
		return nil, e
	}
	steps, e := s76Steps(ctx, in["steps"], 16)
	if e != nil {
		return nil, e
	}
	r, e := s76Ratio(ctx, in["ratio"])
	if e != nil {
		return nil, e
	}
	if r.Sign() < 0 || r.Cmp(s76R(1)) > 0 {
		return s76Err(al.Invalid)
	}
	state, _ := s76Vector(x, false)
	n := len(x)
	d := n - 2
	h := s76Div(r, s76R(2))
	out := []any{}
	for k := int64(0); k <= steps; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		out = append(out, al.Inputs{"step": k, "values": s76Wire(state)})
		if k == steps {
			break
		}
		a := t68Matrix(d)
		b := make([]*big.Rat, d)
		for j := 0; j < d; j++ {
			i := j + 1
			a[j][j] = s76Add(s76R(1), r)
			if j > 0 {
				a[j][j-1] = new(big.Rat).Neg(h)
			}
			if j+1 < d {
				a[j][j+1] = new(big.Rat).Neg(h)
			}
			b[j] = s76Add(s76Mul(s76Sub(s76R(1), r), state[i]), s76Mul(h, s76Add(state[i-1], state[i+1])))
			if j == 0 {
				b[j].Add(b[j], s76Mul(h, state[0]))
			}
			if j == d-1 {
				b[j].Add(b[j], s76Mul(h, state[n-1]))
			}
		}
		z, e := t68Solve(ctx, a, b)
		if e != nil {
			return nil, e
		}
		for j, v := range z {
			state[j+1] = v
		}
	}
	return wave12Finish(ctx, out)
}
func s76Transport(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s76Ints(ctx, in["initial"], 2, 128)
	if e != nil {
		return nil, e
	}
	steps, e := s76Steps(ctx, in["steps"], 32)
	if e != nil {
		return nil, e
	}
	c, e := s76Ratio(ctx, in["courant"])
	if e != nil {
		return nil, e
	}
	h := new(big.Rat).Abs(c)
	if h.Cmp(s76R(1)) > 0 {
		return s76Err(al.Invalid)
	}
	state, e := s76Vector(x, true)
	if e != nil {
		return nil, e
	}
	total := s76Sum(state)
	n := len(x)
	out := []any{}
	for k := int64(0); k <= steps; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		out = append(out, al.Inputs{"step": k, "values": s76Wire(state), "total": total.RatString()})
		if k == steps {
			break
		}
		next := s76Zero(n)
		for i, v := range state {
			j := (i - c.Sign() + n) % n
			next[i] = s76Add(s76Mul(s76Sub(s76R(1), h), v), s76Mul(h, state[j]))
		}
		state = next
	}
	return wave12Finish(ctx, out)
}
func s76Extent(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s76Ints(ctx, in["initial"], 1, 32)
	if e != nil {
		return nil, e
	}
	n := len(x)
	changes, e := s76Matrix(ctx, in["changes"], 1, 32, n)
	if e != nil {
		return nil, e
	}
	vectors, e := s76Matrix(ctx, in["conservation_vectors"], 1, 16, n)
	if e != nil {
		return nil, e
	}
	raw, ok := in["events"].([]any)
	if !ok || len(raw) > 256 {
		return s76Err(al.Invalid)
	}
	amount := make([]*big.Int, n)
	for i, v := range x {
		if v < 0 {
			return s76Err(al.Invalid)
		}
		amount[i] = s76I(v)
	}
	for _, v := range vectors {
		nonzero := false
		for _, a := range v {
			if a != 0 {
				nonzero = true
			}
		}
		if !nonzero {
			return s76Err(al.Invalid)
		}
		for _, r := range changes {
			if ctx.Err() != nil {
				return s76Err(al.Canceled)
			}
			s := new(big.Int)
			for i, a := range v {
				s.Add(s, new(big.Int).Mul(s76I(a), s76I(r[i])))
			}
			if s.Sign() != 0 {
				return s76Err(al.Invalid)
			}
		}
	}
	emit := func(k int64) al.Inputs {
		a, b := []any{}, []any{}
		for _, v := range amount {
			a = append(a, v.String())
		}
		for _, v := range vectors {
			s := new(big.Int)
			for i, w := range v {
				s.Add(s, new(big.Int).Mul(s76I(w), amount[i]))
			}
			b = append(b, s.String())
		}
		return al.Inputs{"step": k, "inventory": a, "conserved": b}
	}
	out := []any{emit(0)}
	for i, r := range raw {
		v, e := inferenceRow(ctx, r, "reaction", "extent")
		if e != nil {
			return nil, e
		}
		if v[0] < 0 || v[0] >= int64(len(changes)) || v[1] < 0 {
			return s76Err(al.Invalid)
		}
		for j, d := range changes[v[0]] {
			amount[j].Add(amount[j], new(big.Int).Mul(s76I(d), s76I(v[1])))
			if amount[j].Sign() < 0 {
				return s76Err(al.Invalid)
			}
		}
		out = append(out, emit(int64(i+1)))
	}
	return wave12Finish(ctx, out)
}
func s76CA(ctx context.Context, in al.Inputs) (any, error) {
	x, e := s76Ints(ctx, in["initial"], 2, 128)
	if e != nil {
		return nil, e
	}
	steps, e := s76Steps(ctx, in["steps"], 256)
	if e != nil {
		return nil, e
	}
	rule, ok := in["rule"].(int64)
	if !ok || rule < 0 || rule > 255 {
		return s76Err(al.Invalid)
	}
	state := make([]byte, len(x))
	for i, v := range x {
		if v < 0 || v > 1 {
			return s76Err(al.Invalid)
		}
		state[i] = byte(v) + '0'
	}
	seen := map[string]int64{}
	out := []any{}
	var repeat any
	for k := int64(0); k <= steps; k++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		s := string(state)
		out = append(out, s)
		if prior, ok := seen[s]; ok {
			if repeat == nil {
				repeat = al.Inputs{"first_step": prior, "repeat_step": k, "period": k - prior}
			}
		} else {
			seen[s] = k
		}
		if k == steps {
			break
		}
		next := make([]byte, len(state))
		for i, v := range state {
			code := 4*(state[(i+len(state)-1)%len(state)]-'0') + 2*(v-'0') + (state[(i+1)%len(state)] - '0')
			next[i] = byte((rule>>code)&1) + '0'
		}
		state = next
	}
	return wave12Finish(ctx, al.Inputs{"states": out, "first_repeat": repeat})
}
func s76Verlet(ctx context.Context, in al.Inputs) (any, error) {
	steps, e := s76Steps(ctx, in["steps"], 32)
	if e != nil {
		return nil, e
	}
	q, a := in["position"].(int64)
	p, b := in["momentum"].(int64)
	if !a || !b {
		return s76Err(al.Invalid)
	}
	k, e := s76Ratio(ctx, in["stiffness"])
	if e != nil {
		return nil, e
	}
	dt, e := s76Ratio(ctx, in["step_size"])
	if e != nil {
		return nil, e
	}
	if k.Sign() < 0 || dt.Sign() <= 0 || s76Mul(k, s76Sq(dt)).Cmp(s76R(4)) >= 0 {
		return s76Err(al.Invalid)
	}
	pos, mom := s76R(q), s76R(p)
	half := s76Div(s76Mul(dt, k), s76R(2))
	out := []any{}
	for i := int64(0); i <= steps; i++ {
		if ctx.Err() != nil {
			return s76Err(al.Canceled)
		}
		energy := s76Div(s76Add(s76Sq(mom), s76Mul(k, s76Sq(pos))), s76R(2))
		out = append(out, al.Inputs{"step": i, "position": pos.RatString(), "momentum": mom.RatString(), "energy": energy.RatString()})
		if i == steps {
			break
		}
		mid := s76Sub(mom, s76Mul(half, pos))
		pos = s76Add(pos, s76Mul(dt, mid))
		mom = s76Sub(mid, s76Mul(half, pos))
	}
	return wave12Finish(ctx, out)
}
