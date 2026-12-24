package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerExactModelInference(r *al.Registry) error {
	for _, s := range []al.Func{
		{Descriptor: al.Spec{Name: "math.affine_ode_rk4_steps_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "offset": al.Array, "initial": al.Array, "numerator": al.Int, "denominator": al.Int, "steps": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: model38RK4},
		{Descriptor: al.Spec{Name: "math.discrete_lyapunov_solve_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "rhs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: model38Lyapunov},
		{Descriptor: al.Spec{Name: "metrics.repeated_measures_anova_statistic_int", Version: "1.0.0", Inputs: al.Ports{"blocks": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: model38ANOVA},
		{Descriptor: al.Spec{Name: "probability.fisher_noncentral_hypergeometric_pmf_int", Version: "1.0.0", Inputs: al.Ports{"population": al.Int, "successes": al.Int, "draws": al.Int, "odds_numerator": al.Int, "odds_denominator": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: model38Fisher},
		{Descriptor: al.Spec{Name: "probability.categorical_bayes_update_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: model38Bayes},
		{Descriptor: al.Spec{Name: "probability.hidden_markov_viterbi_int", Version: "1.0.0", Inputs: al.Ports{"initial_weights": al.Array, "transition_weights": al.Array, "emission_weights": al.Array, "observations": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: model38Viterbi},
	} {
		if e := r.Register(s); e != nil {
			return e
		}
	}
	return nil
}
func model38Rat(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func model38RK4(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 6)
	if e != nil {
		return nil, e
	}
	b, e := algebraInts(ctx, in["offset"], 6)
	if e != nil {
		return nil, e
	}
	x0, e := algebraInts(ctx, in["initial"], 6)
	if e != nil {
		return nil, e
	}
	n, ok := in["numerator"].(int64)
	d, ok2 := in["denominator"].(int64)
	steps, ok3 := in["steps"].(int64)
	dim := len(a)
	if len(in) != 6 || !ok || !ok2 || !ok3 || n <= 0 || d <= 0 || steps < 0 || len(a[0]) != dim || len(b) != dim || len(x0) != dim {
		return nil, al.Reject(al.Invalid)
	}
	if steps > 8 {
		return nil, al.Reject(al.Limit)
	}
	h := big.NewRat(n, d)
	half := new(big.Rat).Quo(h, big.NewRat(2, 1))
	sixth := new(big.Rat).Quo(h, big.NewRat(6, 1))
	x := make([]*big.Rat, dim)
	for i, v := range x0 {
		x[i] = model38Rat(v)
	}
	f := func(v []*big.Rat) []*big.Rat {
		q := make([]*big.Rat, dim)
		for i, row := range a {
			q[i] = model38Rat(b[i])
			for j, c := range row {
				q[i].Add(q[i], new(big.Rat).Mul(model38Rat(c), v[j]))
			}
		}
		return q
	}
	advance := func(v, k []*big.Rat, t *big.Rat) []*big.Rat {
		q := make([]*big.Rat, dim)
		for i, z := range v {
			q[i] = new(big.Rat).Add(z, new(big.Rat).Mul(t, k[i]))
		}
		return q
	}
	out := []any{}
	for step := int64(0); step <= steps; step++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		values := []any{}
		for _, v := range x {
			values = append(values, inferenceRat(v))
		}
		out = append(out, al.Inputs{"step": step, "time": inferenceRat(new(big.Rat).Mul(h, model38Rat(step))), "values": values})
		if step == steps {
			break
		}
		k1 := f(x)
		k2 := f(advance(x, k1, half))
		k3 := f(advance(x, k2, half))
		k4 := f(advance(x, k3, h))
		for i := range x {
			s := new(big.Rat).Add(k1[i], k4[i])
			s.Add(s, new(big.Rat).Mul(big.NewRat(2, 1), new(big.Rat).Add(k2[i], k3[i])))
			x[i].Add(x[i], new(big.Rat).Mul(sixth, s))
		}
	}
	return inferenceFinish(ctx, out)
}
func model38Lyapunov(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["matrix"], 4)
	if e != nil {
		return nil, e
	}
	b, e := algebraMatrix(ctx, in["rhs"], 4)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if len(in) != 2 || len(a[0]) != n || len(b) != n || len(b[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	dim := n * n
	q := make([][]*big.Rat, dim)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row := prob15Zeros(dim + 1)
			for k := 0; k < n; k++ {
				for l := 0; l < n; l++ {
					row[k*n+l].Neg(new(big.Rat).Mul(model38Rat(a[i][k]), model38Rat(a[j][l])))
					if i == k && j == l {
						row[k*n+l].Add(row[k*n+l], big.NewRat(1, 1))
					}
				}
			}
			row[dim] = model38Rat(b[i][j])
			q[i*n+j] = row
		}
	}
	p, _, e := algebraReduce(ctx, q, dim)
	if e != nil {
		return nil, e
	}
	if len(p) < dim {
		for i := len(p); i < dim; i++ {
			if q[i][dim].Sign() != 0 {
				return inferenceFinish(ctx, al.Inputs{"status": "inconsistent", "solution": nil})
			}
		}
		return inferenceFinish(ctx, al.Inputs{"status": "nonunique", "solution": nil})
	}
	out := []any{}
	for i := 0; i < n; i++ {
		r := []any{}
		for j := 0; j < n; j++ {
			r = append(r, inferenceRat(q[i*n+j][dim]))
		}
		out = append(out, r)
	}
	return inferenceFinish(ctx, al.Inputs{"status": "unique", "solution": out})
}
func model38ANOVA(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraMatrix(ctx, in["blocks"], 128)
	if e != nil {
		return nil, e
	}
	n, k := len(a), len(a[0])
	if len(in) != 1 || n < 2 || k < 2 {
		return nil, al.Reject(al.Invalid)
	}
	if k > 16 {
		return nil, al.Reject(al.Limit)
	}
	cols := make([]*big.Int, k)
	for i := range cols {
		cols[i] = new(big.Int)
	}
	sum, squares, rowSquares := new(big.Int), new(big.Int), new(big.Int)
	for _, row := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := new(big.Int)
		for j, x := range row {
			v := big.NewInt(x)
			cols[j].Add(cols[j], v)
			r.Add(r, v)
			squares.Add(squares, new(big.Int).Mul(v, v))
		}
		sum.Add(sum, r)
		rowSquares.Add(rowSquares, new(big.Int).Mul(r, r))
	}
	colSquares := new(big.Int)
	for _, v := range cols {
		colSquares.Add(colSquares, new(big.Int).Mul(v, v))
	}
	correction := new(big.Rat).SetFrac(new(big.Int).Mul(sum, sum), big.NewInt(int64(n*k)))
	ssTotal := new(big.Rat).Sub(new(big.Rat).SetInt(squares), correction)
	ssBlock := new(big.Rat).Sub(new(big.Rat).SetFrac(rowSquares, big.NewInt(int64(k))), correction)
	ssTreatment := new(big.Rat).Sub(new(big.Rat).SetFrac(colSquares, big.NewInt(int64(n))), correction)
	ssError := new(big.Rat).Sub(new(big.Rat).Sub(ssTotal, ssBlock), ssTreatment)
	dfT, dfE := int64(k-1), int64((n-1)*(k-1))
	var f any
	if ssError.Sign() > 0 {
		f = inferenceRat(new(big.Rat).Quo(new(big.Rat).Mul(ssTreatment, model38Rat(dfE)), new(big.Rat).Mul(ssError, model38Rat(dfT))))
	}
	return inferenceFinish(ctx, al.Inputs{"blocks": int64(n), "treatments": int64(k), "ss_total": inferenceRat(ssTotal), "ss_blocks": inferenceRat(ssBlock), "ss_treatments": inferenceRat(ssTreatment), "ss_error": inferenceRat(ssError), "df_treatment": dfT, "df_error": dfE, "statistic": f})
}
func model38Fisher(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, ok := in["population"].(int64)
	s, ok2 := in["successes"].(int64)
	d, ok3 := in["draws"].(int64)
	num, ok4 := in["odds_numerator"].(int64)
	den, ok5 := in["odds_denominator"].(int64)
	if len(in) != 5 || !ok || !ok2 || !ok3 || !ok4 || !ok5 || n < 0 || s < 0 || s > n || d < 0 || d > n || num <= 0 || den <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if n > 128 {
		return nil, al.Reject(al.Limit)
	}
	low, high := max(int64(0), d-(n-s)), min(s, d)
	sum := new(big.Int)
	weights := []*big.Int{}
	for k := low; k <= high; k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := new(big.Int).Mul(new(big.Int).Binomial(s, k), new(big.Int).Binomial(n-s, d-k))
		v.Mul(v, new(big.Int).Exp(big.NewInt(num), big.NewInt(k-low), nil))
		v.Mul(v, new(big.Int).Exp(big.NewInt(den), big.NewInt(high-k), nil))
		weights = append(weights, v)
		sum.Add(sum, v)
	}
	out := []any{}
	for i, v := range weights {
		out = append(out, al.Inputs{"successes": low + int64(i), "probability": inferenceRatio(v, sum)})
	}
	return inferenceFinish(ctx, out)
}
func model38Bayes(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := inferenceArray(ctx, in["rows"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	weights := make([]int64, len(raw))
	likelihoods := make([]*big.Rat, len(raw))
	for i, row := range raw {
		v, e := inferenceRow(ctx, row, "prior_weight", "likelihood_numerator", "likelihood_denominator")
		if e != nil {
			return nil, e
		}
		if v[0] < 0 || v[1] < 0 || v[2] <= 0 || v[1] > v[2] {
			return nil, al.Reject(al.Invalid)
		}
		weights[i] = v[0]
		likelihoods[i] = big.NewRat(v[1], v[2])
	}
	prior, e := prob15Normalize(ctx, weights)
	if e != nil {
		return nil, e
	}
	joint := prob15Zeros(len(raw))
	evidence := new(big.Rat)
	for i, p := range prior {
		joint[i].Mul(p, likelihoods[i])
		evidence.Add(evidence, joint[i])
	}
	out := []any{}
	for i, v := range joint {
		var posterior any
		if evidence.Sign() > 0 {
			posterior = inferenceRat(new(big.Rat).Quo(v, evidence))
		}
		out = append(out, al.Inputs{"category": int64(i), "prior": inferenceRat(prior[i]), "joint": inferenceRat(v), "posterior": posterior})
	}
	return inferenceFinish(ctx, al.Inputs{"defined": evidence.Sign() > 0, "evidence_probability": inferenceRat(evidence), "categories": out})
}

type model38Path struct {
	mass   *big.Rat
	states []int64
}

func model38Lex(a, b []int64) bool {
	for i, v := range a {
		if v != b[i] {
			return v < b[i]
		}
	}
	return false
}
func model38Viterbi(ctx context.Context, in al.Inputs) (any, error) {
	initial, e := algebraInts(ctx, in["initial_weights"], 6)
	if e != nil {
		return nil, e
	}
	trans, e := algebraMatrix(ctx, in["transition_weights"], 6)
	if e != nil {
		return nil, e
	}
	em, e := algebraMatrix(ctx, in["emission_weights"], 8)
	if e != nil {
		return nil, e
	}
	obs, e := algebraInts(ctx, in["observations"], 16)
	if e != nil {
		return nil, e
	}
	n := len(initial)
	if len(in) != 4 || len(trans) != n || len(trans[0]) != n || len(em) != n {
		return nil, al.Reject(al.Invalid)
	}
	p, e := prob15Normalize(ctx, initial)
	if e != nil {
		return nil, e
	}
	t, g := make([][]*big.Rat, n), make([][]*big.Rat, n)
	for i := 0; i < n; i++ {
		t[i], e = prob15Normalize(ctx, trans[i])
		if e != nil {
			return nil, e
		}
		g[i], e = prob15Normalize(ctx, em[i])
		if e != nil {
			return nil, e
		}
	}
	for _, v := range obs {
		if v < 0 || v >= int64(len(g[0])) {
			return nil, al.Reject(al.Invalid)
		}
	}
	paths := make([]model38Path, n)
	for i, v := range p {
		paths[i] = model38Path{new(big.Rat).Mul(v, g[i][obs[0]]), []int64{int64(i)}}
	}
	for _, o := range obs[1:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]model38Path, n)
		for j := 0; j < n; j++ {
			for i, q := range paths {
				v := new(big.Rat).Mul(new(big.Rat).Mul(q.mass, t[i][j]), g[j][o])
				seq := append(append([]int64{}, q.states...), int64(j))
				old := next[j]
				if old.mass == nil || v.Cmp(old.mass) > 0 || v.Cmp(old.mass) == 0 && model38Lex(seq, old.states) {
					next[j] = model38Path{v, seq}
				}
			}
		}
		paths = next
	}
	best := paths[0]
	for _, q := range paths[1:] {
		if q.mass.Cmp(best.mass) > 0 || q.mass.Cmp(best.mass) == 0 && model38Lex(q.states, best.states) {
			best = q
		}
	}
	out := []any{}
	if best.mass.Sign() > 0 {
		for _, j := range best.states {
			out = append(out, j)
		}
	}
	return inferenceFinish(ctx, al.Inputs{"defined": best.mass.Sign() > 0, "joint_probability": inferenceRat(best.mass), "states": out})
}
