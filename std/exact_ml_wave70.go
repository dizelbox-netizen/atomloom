package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerMLWave70(r *al.Registry) error {
	cluster := al.Ports{"points": al.Array, "labels": al.Array}
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "ml.deterministic_lloyd_kmeans_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array, "seeds": al.Array, "iterations": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m70KMeans},
		{Descriptor: al.Spec{Name: "ml.exact_kmedoids_squared_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array, "k": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m70Medoids},
		{Descriptor: al.Spec{Name: "metrics.calinski_harabasz_cluster_scatter_int", Version: "1.0.0", Inputs: cluster, Output: al.Object, Effect: al.Pure}, Apply: m70CH},
		{Descriptor: al.Spec{Name: "metrics.dunn_cluster_index_squared_int", Version: "1.0.0", Inputs: cluster, Output: al.Object, Effect: al.Pure}, Apply: m70Dunn},
		{Descriptor: al.Spec{Name: "metrics.bcubed_partition_agreement_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: m70BCubed},
		{Descriptor: al.Spec{Name: "metrics.squared_dissimilarity_silhouette_int", Version: "1.0.0", Inputs: cluster, Output: al.Object, Effect: al.Pure}, Apply: m70Silhouette},
		{Descriptor: al.Spec{Name: "ml.optimal_weighted_gini_stump_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: m70Stump},
		{Descriptor: al.Spec{Name: "ml.bernoulli_naive_bayes_fit_predict_int", Version: "1.0.0", Inputs: al.Ports{"training": al.Records, "queries": al.Array, "pseudocount": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: m70NB},
		{Descriptor: al.Spec{Name: "ml.equal_prior_linear_discriminant_int", Version: "1.0.0", Inputs: al.Ports{"training": al.Records, "queries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: m70LDA},
		{Descriptor: al.Spec{Name: "metrics.split_conformal_multiclass_set_int", Version: "1.0.0", Inputs: al.Ports{"calibration": al.Records, "probabilities": al.Array, "scale": al.Int, "alpha_numerator": al.Int, "alpha_denominator": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m70Conformal},
		{Descriptor: al.Spec{Name: "metrics.exact_linear_permutation_feature_importance_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "coefficients": al.Array, "intercept": al.Int, "features": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: m70Importance},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func m70Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func m70R(n int64) *big.Rat         { return new(big.Rat).SetInt64(n) }
func m70I(n int64) *big.Int         { return big.NewInt(n) }
func m70Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func m70Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func m70Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func m70Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func m70Sq(a *big.Rat) *big.Rat     { return m70Mul(a, a) }
func m70Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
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
func m70Points(ctx context.Context, v any, lo, hi, dim int) ([][]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	z := make([][]int64, len(a))
	for i, r := range a {
		x, e := m70Ints(ctx, r, 1, dim)
		if e != nil {
			return nil, e
		}
		if i > 0 && len(x) != len(z[0]) {
			return nil, al.Reject(al.Invalid)
		}
		z[i] = x
	}
	return z, nil
}
func m70Sorted[V any](m map[int64]V) []int64 {
	z := make([]int64, 0, len(m))
	for k := range m {
		z = append(z, k)
	}
	sort.Slice(z, func(i, j int) bool { return z[i] < z[j] })
	return z
}
func m70Vector(x []int64) []*big.Rat {
	a := make([]*big.Rat, len(x))
	for i, v := range x {
		a[i] = m70R(v)
	}
	return a
}
func m70Dist(x, y []int64) *big.Int {
	s := new(big.Int)
	for i, v := range x {
		d := new(big.Int).Sub(m70I(v), m70I(y[i]))
		s.Add(s, new(big.Int).Mul(d, d))
	}
	return s
}
func m70RD(x []int64, y []*big.Rat) *big.Rat {
	s := new(big.Rat)
	for i, v := range x {
		s.Add(s, m70Sq(m70Sub(m70R(v), y[i])))
	}
	return s
}
func m70Mean(points [][]int64, idx []int) []*big.Rat {
	r := make([]*big.Rat, len(points[0]))
	for j := range r {
		r[j] = new(big.Rat)
		for _, i := range idx {
			r[j].Add(r[j], m70R(points[i][j]))
		}
		r[j].Quo(r[j], m70R(int64(len(idx))))
	}
	return r
}
func m70KMeans(ctx context.Context, in al.Inputs) (any, error) {
	p, e := m70Points(ctx, in["points"], 2, 128, 8)
	if e != nil {
		return nil, e
	}
	seeds, e := m70Ints(ctx, in["seeds"], 1, 8)
	if e != nil {
		return nil, e
	}
	limit, ok := in["iterations"].(int64)
	if !ok || limit < 1 || limit > 32 || len(seeds) > len(p) {
		return m70Err(al.Invalid)
	}
	k := len(seeds)
	centers := make([][]*big.Rat, k)
	seen := map[int64]bool{}
	for i, s := range seeds {
		if s < 0 || s >= int64(len(p)) || seen[s] {
			return m70Err(al.Invalid)
		}
		seen[s] = true
		centers[i] = m70Vector(p[s])
	}
	last := make([]int, len(p))
	for i := range last {
		last[i] = -1
	}
	var converged bool
	var steps int64
	for steps < limit {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		changed := false
		groups := make([][]int, k)
		for i, x := range p {
			if ctx.Err() != nil {
				return m70Err(al.Canceled)
			}
			win := 0
			best := m70RD(x, centers[0])
			for j := 1; j < k; j++ {
				d := m70RD(x, centers[j])
				if d.Cmp(best) < 0 {
					best = d
					win = j
				}
			}
			if last[i] != win {
				changed = true
			}
			last[i] = win
			groups[win] = append(groups[win], i)
		}
		for j, g := range groups {
			if len(g) > 0 {
				centers[j] = m70Mean(p, g)
			}
		}
		steps++
		if !changed {
			converged = true
			break
		}
	}
	out, assign := []any{}, []any{}
	objective := new(big.Rat)
	counts := make([]int64, k)
	for i, j := range last {
		assign = append(assign, int64(j))
		counts[j]++
		objective.Add(objective, m70RD(p[i], centers[j]))
	}
	for i, c := range centers {
		row := []any{}
		for _, v := range c {
			row = append(row, v.RatString())
		}
		out = append(out, al.Inputs{"cluster": int64(i), "center": row, "count": counts[i]})
	}
	return wave12Finish(ctx, al.Inputs{"assignments": assign, "clusters": out, "objective_sse": objective.RatString(), "iterations": steps, "converged": converged})
}
func m70Medoids(ctx context.Context, in al.Inputs) (any, error) {
	p, e := m70Points(ctx, in["points"], 1, 16, 8)
	if e != nil {
		return nil, e
	}
	k, ok := in["k"].(int64)
	if !ok || k < 1 || k > 6 || k > int64(len(p)) {
		return m70Err(al.Invalid)
	}
	n := len(p)
	d := make([][]*big.Int, n)
	for i := range d {
		d[i] = make([]*big.Int, n)
		for j := range d[i] {
			d[i][j] = m70Dist(p[i], p[j])
		}
	}
	var best *big.Int
	var winner, assign []any
	chosen := []int{}
	var visit func(int) error
	visit = func(start int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(chosen) == int(k) {
			sum := new(big.Int)
			labels := []any{}
			for i := 0; i < n; i++ {
				w := chosen[0]
				for _, j := range chosen[1:] {
					if d[i][j].Cmp(d[i][w]) < 0 {
						w = j
					}
				}
				sum.Add(sum, d[i][w])
				labels = append(labels, int64(w))
			}
			if best == nil || sum.Cmp(best) < 0 {
				best = sum
				assign = labels
				winner = []any{}
				for _, v := range chosen {
					winner = append(winner, int64(v))
				}
			}
			return nil
		}
		for i := start; i <= n-(int(k)-len(chosen)); i++ {
			chosen = append(chosen, i)
			if e := visit(i + 1); e != nil {
				return e
			}
			chosen = chosen[:len(chosen)-1]
		}
		return nil
	}
	if e := visit(0); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"medoids": winner, "assignments": assign, "objective_squared": best.String()})
}
func m70Partition(ctx context.Context, in al.Inputs) ([][]int64, []int64, map[int64][]int, error) {
	p, e := m70Points(ctx, in["points"], 2, 256, 8)
	if e != nil {
		return nil, nil, nil, e
	}
	labels, e := m70Ints(ctx, in["labels"], len(p), len(p))
	if e != nil {
		return nil, nil, nil, e
	}
	g := map[int64][]int{}
	for i, v := range labels {
		g[v] = append(g[v], i)
	}
	if len(g) < 2 {
		return nil, nil, nil, al.Reject(al.Invalid)
	}
	return p, labels, g, nil
}
func m70CH(ctx context.Context, in al.Inputs) (any, error) {
	p, _, g, e := m70Partition(ctx, in)
	if e != nil {
		return nil, e
	}
	n, k := len(p), len(g)
	if n <= k {
		return m70Err(al.Invalid)
	}
	all := make([]int, n)
	for i := range all {
		all[i] = i
	}
	grand := m70Mean(p, all)
	within, total := new(big.Rat), new(big.Rat)
	for _, x := range p {
		total.Add(total, m70RD(x, grand))
	}
	for _, key := range m70Sorted(g) {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		ids := g[key]
		center := m70Mean(p, ids)
		for _, i := range ids {
			within.Add(within, m70RD(p[i], center))
		}
	}
	between := m70Sub(total, within)
	var index any
	if within.Sign() > 0 {
		index = m70Div(m70Mul(between, m70R(int64(n-k))), m70Mul(within, m70R(int64(k-1)))).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"within_scatter": within.RatString(), "between_scatter": between.RatString(), "index": index})
}
func m70Dunn(ctx context.Context, in al.Inputs) (any, error) {
	p, labels, _, e := m70Partition(ctx, in)
	if e != nil {
		return nil, e
	}
	intra := new(big.Int)
	var inter *big.Int
	for i, x := range p {
		for j := i + 1; j < len(p); j++ {
			if ctx.Err() != nil {
				return m70Err(al.Canceled)
			}
			d := m70Dist(x, p[j])
			if labels[i] == labels[j] {
				if d.Cmp(intra) > 0 {
					intra = d
				}
			} else if inter == nil || d.Cmp(inter) < 0 {
				inter = d
			}
		}
	}
	var index any
	if intra.Sign() > 0 {
		index = new(big.Rat).SetFrac(inter, intra).RatString()
	}
	return wave12Finish(ctx, al.Inputs{"minimum_cross_squared": inter.String(), "maximum_within_squared": intra.String(), "dunn_squared": index})
}
func m70BCubed(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 2048)
	if e != nil {
		return nil, e
	}
	ref, pred := map[int64]int64{}, map[int64]int64{}
	joint := map[[2]int64]int64{}
	z := [][2]int64{}
	for _, r := range rows {
		x, e := inferenceRow(ctx, r, "reference", "predicted")
		if e != nil {
			return nil, e
		}
		key := [2]int64{x[0], x[1]}
		ref[x[0]]++
		pred[x[1]]++
		joint[key]++
		z = append(z, key)
	}
	pr, re := new(big.Rat), new(big.Rat)
	for _, x := range z {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		pr.Add(pr, big.NewRat(joint[x], pred[x[1]]))
		re.Add(re, big.NewRat(joint[x], ref[x[0]]))
	}
	n := m70R(int64(len(z)))
	pr.Quo(pr, n)
	re.Quo(re, n)
	f := m70Div(m70Mul(m70R(2), m70Mul(pr, re)), m70Add(pr, re))
	return wave12Finish(ctx, al.Inputs{"precision": pr.RatString(), "recall": re.RatString(), "f1_of_macro_precision_recall": f.RatString()})
}
func m70Silhouette(ctx context.Context, in al.Inputs) (any, error) {
	p, labels, g, e := m70Partition(ctx, in)
	if e != nil {
		return nil, e
	}
	keys := m70Sorted(g)
	out := []any{}
	total := new(big.Rat)
	for i, x := range p {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		own := new(big.Rat)
		var nearest *big.Rat
		var label int64
		for _, k := range keys {
			s := new(big.Int)
			cnt := 0
			for _, j := range g[k] {
				if i == j {
					continue
				}
				s.Add(s, m70Dist(x, p[j]))
				cnt++
			}
			if k == labels[i] {
				if cnt > 0 {
					own.SetFrac(s, m70I(int64(cnt)))
				}
			} else {
				v := new(big.Rat).SetFrac(s, m70I(int64(cnt)))
				if nearest == nil || v.Cmp(nearest) < 0 {
					nearest = v
					label = k
				}
			}
		}
		value := new(big.Rat)
		if len(g[labels[i]]) > 1 {
			max := own
			if nearest.Cmp(max) > 0 {
				max = nearest
			}
			if max.Sign() > 0 {
				value = m70Div(m70Sub(nearest, own), max)
			}
		}
		total.Add(total, value)
		out = append(out, al.Inputs{"ordinal": int64(i), "own_mean_squared": own.RatString(), "nearest_other_mean_squared": nearest.RatString(), "nearest_other_label": label, "silhouette_squared_dissimilarity": value.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"rows": out, "mean_silhouette_squared_dissimilarity": m70Div(total, m70R(int64(len(p)))).RatString()})
}

type m70Train struct {
	x             []int64
	label, weight int64
}

func m70Training(ctx context.Context, v any, weighted, binary bool, max, dim int) ([]m70Train, error) {
	rows, e := inferenceArray(ctx, v, max)
	if e != nil {
		return nil, e
	}
	z := []m70Train{}
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, ok := r.(al.Inputs)
		size := 2
		if weighted {
			size = 3
		}
		if !ok || len(a) != size {
			return nil, al.Reject(al.Invalid)
		}
		x, e := m70Ints(ctx, a["features"], 1, dim)
		if e != nil {
			return nil, e
		}
		if len(z) > 0 && len(x) != len(z[0].x) {
			return nil, al.Reject(al.Invalid)
		}
		l, ok := a["label"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		w := int64(1)
		if weighted {
			w, ok = a["weight"].(int64)
			if !ok || w <= 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
		if binary {
			for _, v := range x {
				if v != 0 && v != 1 {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
		z = append(z, m70Train{x, l, w})
	}
	return z, nil
}
func m70Weights(z []m70Train) (map[int64]*big.Int, *big.Int) {
	m := map[int64]*big.Int{}
	total := new(big.Int)
	for _, r := range z {
		if m[r.label] == nil {
			m[r.label] = new(big.Int)
		}
		m[r.label].Add(m[r.label], m70I(r.weight))
		total.Add(total, m70I(r.weight))
	}
	return m, total
}
func m70Gini(m map[int64]*big.Int, total *big.Int) *big.Rat {
	s := new(big.Int)
	for _, v := range m {
		s.Add(s, new(big.Int).Mul(v, v))
	}
	return m70Sub(m70R(1), new(big.Rat).SetFrac(s, new(big.Int).Mul(total, total)))
}
func m70Majority(m map[int64]*big.Int) int64 {
	keys := m70Sorted(m)
	k := keys[0]
	for _, v := range keys[1:] {
		if m[v].Cmp(m[k]) > 0 {
			k = v
		}
	}
	return k
}
func m70Stump(ctx context.Context, in al.Inputs) (any, error) {
	z, e := m70Training(ctx, in["rows"], true, false, 128, 8)
	if e != nil {
		return nil, e
	}
	if len(z) < 2 {
		return m70Err(al.Invalid)
	}
	all, total := m70Weights(z)
	parent := m70Gini(all, total)
	var best *big.Rat
	var out al.Inputs
	for f := range z[0].x {
		values := map[int64]bool{}
		for _, r := range z {
			values[r.x[f]] = true
		}
		keys := m70Sorted(values)
		for _, cut := range keys[:len(keys)-1] {
			if ctx.Err() != nil {
				return m70Err(al.Canceled)
			}
			left, right := []m70Train{}, []m70Train{}
			for _, r := range z {
				if r.x[f] <= cut {
					left = append(left, r)
				} else {
					right = append(right, r)
				}
			}
			lm, lw := m70Weights(left)
			rm, rw := m70Weights(right)
			imp := m70Div(m70Add(m70Mul(new(big.Rat).SetInt(lw), m70Gini(lm, lw)), m70Mul(new(big.Rat).SetInt(rw), m70Gini(rm, rw))), new(big.Rat).SetInt(total))
			if best == nil || imp.Cmp(best) < 0 {
				best = imp
				out = al.Inputs{"feature": int64(f), "threshold_inclusive": cut, "parent_impurity": parent.RatString(), "weighted_child_impurity": imp.RatString(), "gain": m70Sub(parent, imp).RatString(), "left_weight": lw.String(), "right_weight": rw.String(), "left_label": m70Majority(lm), "right_label": m70Majority(rm)}
			}
		}
	}
	if best == nil {
		return m70Err(al.Invalid)
	}
	return wave12Finish(ctx, out)
}
func m70TrainGroups(z []m70Train) ([][]int64, map[int64][]int) {
	p := make([][]int64, len(z))
	g := map[int64][]int{}
	for i, r := range z {
		p[i] = r.x
		g[r.label] = append(g[r.label], i)
	}
	return p, g
}
func m70NB(ctx context.Context, in al.Inputs) (any, error) {
	z, e := m70Training(ctx, in["training"], false, true, 256, 16)
	if e != nil {
		return nil, e
	}
	q, e := m70Points(ctx, in["queries"], 1, 64, 16)
	if e != nil {
		return nil, e
	}
	alpha, ok := in["pseudocount"].(int64)
	if !ok || alpha <= 0 || len(q[0]) != len(z[0].x) {
		return m70Err(al.Invalid)
	}
	p, g := m70TrainGroups(z)
	keys := m70Sorted(g)
	if len(keys) < 2 || len(keys) > 16 {
		return m70Err(al.Invalid)
	}
	for _, x := range q {
		for _, v := range x {
			if v != 0 && v != 1 {
				return m70Err(al.Invalid)
			}
		}
	}
	out := []any{}
	priorDen := new(big.Int).Add(m70I(int64(len(z))), new(big.Int).Mul(m70I(alpha), m70I(int64(len(keys)))))
	for i, x := range q {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		scores := make([]*big.Rat, len(keys))
		total := new(big.Rat)
		winner := 0
		for j, k := range keys {
			ids := g[k]
			cnt := int64(len(ids))
			s := new(big.Rat).SetFrac(new(big.Int).Add(m70I(cnt), m70I(alpha)), priorDen)
			den := new(big.Int).Add(m70I(cnt), new(big.Int).Mul(m70I(2), m70I(alpha)))
			for f, v := range x {
				var hits int64
				for _, id := range ids {
					if p[id][f] == v {
						hits++
					}
				}
				s.Mul(s, new(big.Rat).SetFrac(new(big.Int).Add(m70I(hits), m70I(alpha)), den))
			}
			scores[j] = s
			total.Add(total, s)
			if j > 0 && s.Cmp(scores[winner]) > 0 {
				winner = j
			}
		}
		probs := []any{}
		for j, s := range scores {
			probs = append(probs, al.Inputs{"label": keys[j], "probability": m70Div(s, total).RatString()})
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "prediction": keys[winner], "posterior": probs})
	}
	return wave12Finish(ctx, out)
}
func m70LDA(ctx context.Context, in al.Inputs) (any, error) {
	z, e := m70Training(ctx, in["training"], false, false, 128, 6)
	if e != nil {
		return nil, e
	}
	q, e := m70Points(ctx, in["queries"], 1, 32, 6)
	if e != nil {
		return nil, e
	}
	p, g := m70TrainGroups(z)
	keys := m70Sorted(g)
	dim := len(p[0])
	if len(keys) < 2 || len(keys) > 16 || len(z)-len(keys) < dim || len(q[0]) != dim {
		return m70Err(al.Invalid)
	}
	cov := t68Matrix(dim)
	means := make([][]*big.Rat, len(keys))
	for k, key := range keys {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		ids := g[key]
		m := m70Mean(p, ids)
		means[k] = m
		for _, i := range ids {
			for j, v := range p[i] {
				a := m70Sub(m70R(v), m[j])
				for l, w := range p[i] {
					cov[j][l].Add(cov[j][l], m70Mul(a, m70Sub(m70R(w), m[l])))
				}
			}
		}
	}
	divisor := m70R(int64(len(z) - len(keys)))
	for i := range cov {
		for j := range cov[i] {
			cov[i][j].Quo(cov[i][j], divisor)
		}
	}
	// Inverse by exact solves against basis vectors, one rank check for all queries.
	inv := t68Matrix(dim)
	for j := 0; j < dim; j++ {
		a := t68Matrix(dim)
		b := make([]*big.Rat, dim)
		for i := 0; i < dim; i++ {
			b[i] = new(big.Rat)
			if i == j {
				b[i] = m70R(1)
			}
			for k := 0; k < dim; k++ {
				a[i][k].Set(cov[i][k])
			}
		}
		c, e := t68Solve(ctx, a, b)
		if e != nil {
			return nil, e
		}
		for i, v := range c {
			inv[i][j] = v
		}
	}
	out := []any{}
	for i, x := range q {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		scores := []any{}
		var best *big.Rat
		win := keys[0]
		for j, m := range means {
			d := make([]*big.Rat, dim)
			for k, v := range x {
				d[k] = m70Sub(m70R(v), m[k])
			}
			dist := new(big.Rat)
			for k, v := range d {
				for l, w := range d {
					dist.Add(dist, m70Mul(m70Mul(v, inv[k][l]), w))
				}
			}
			if best == nil || dist.Cmp(best) < 0 {
				best = dist
				win = keys[j]
			}
			scores = append(scores, al.Inputs{"label": keys[j], "mahalanobis_squared": dist.RatString()})
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "prediction": win, "scores": scores})
	}
	return wave12Finish(ctx, out)
}
func m70Prob(ctx context.Context, v any, n int, scale int64) ([]int64, error) {
	x, e := m70Ints(ctx, v, n, n)
	if e != nil {
		return nil, e
	}
	left := scale
	for _, v := range x {
		if v < 0 || v > left {
			return nil, al.Reject(al.Invalid)
		}
		left -= v
	}
	if left != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return x, nil
}
func m70Conformal(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return m70Err(al.Canceled)
	}
	scale, a := in["scale"].(int64)
	an, b := in["alpha_numerator"].(int64)
	ad, c := in["alpha_denominator"].(int64)
	raw, ok := in["probabilities"].([]any)
	if !a || !b || !c || !ok || scale <= 0 || an <= 0 || ad <= an || len(raw) < 2 || len(raw) > 64 {
		return m70Err(al.Invalid)
	}
	n := len(raw)
	q, e := m70Prob(ctx, raw, n, scale)
	if e != nil {
		return nil, e
	}
	rows, e := inferenceArray(ctx, in["calibration"], 1024)
	if e != nil {
		return nil, e
	}
	scores := []int64{}
	for _, r := range rows {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		a, ok := r.(al.Inputs)
		if !ok || len(a) != 2 {
			return m70Err(al.Invalid)
		}
		v, ok := a["actual"].(int64)
		if !ok || v < 0 || v >= int64(n) {
			return m70Err(al.Invalid)
		}
		x, e := m70Prob(ctx, a["probabilities"], n, scale)
		if e != nil {
			return nil, e
		}
		scores = append(scores, scale-x[v])
	}
	num := new(big.Int).Mul(m70I(int64(len(scores)+1)), m70I(ad-an))
	num.Add(num, m70I(ad-1))
	rank := num.Quo(num, m70I(ad)).Int64()
	sort.Slice(scores, func(i, j int) bool { return scores[i] < scores[j] })
	cut := scale
	if rank <= int64(len(scores)) {
		cut = scores[rank-1]
	}
	out := []any{}
	for i, v := range q {
		if scale-v <= cut {
			out = append(out, int64(i))
		}
	}
	return wave12Finish(ctx, al.Inputs{"rank": rank, "threshold_nonconformity": cut, "classes": out})
}
func m70Importance(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 7)
	if e != nil {
		return nil, e
	}
	if len(rows) < 2 {
		return m70Err(al.Invalid)
	}
	coeff, e := m70Ints(ctx, in["coefficients"], 1, 8)
	if e != nil {
		return nil, e
	}
	features, e := m70Ints(ctx, in["features"], 1, len(coeff))
	if e != nil {
		return nil, e
	}
	intercept, ok := in["intercept"].(int64)
	if !ok {
		return m70Err(al.Invalid)
	}
	x := [][]int64{}
	y := []int64{}
	for _, r := range rows {
		if ctx.Err() != nil {
			return m70Err(al.Canceled)
		}
		a, ok := r.(al.Inputs)
		if !ok || len(a) != 2 {
			return m70Err(al.Invalid)
		}
		v, e := m70Ints(ctx, a["features"], len(coeff), len(coeff))
		if e != nil {
			return nil, e
		}
		t, ok := a["target"].(int64)
		if !ok {
			return m70Err(al.Invalid)
		}
		x = append(x, v)
		y = append(y, t)
	}
	residual := make([]*big.Int, len(x))
	base := new(big.Int)
	for i, v := range x {
		r := new(big.Int).Sub(m70I(intercept), m70I(y[i]))
		for j, w := range v {
			r.Add(r, new(big.Int).Mul(m70I(coeff[j]), m70I(w)))
		}
		residual[i] = r
		base.Add(base, new(big.Int).Mul(r, r))
	}
	out := []any{}
	seen := map[int64]bool{}
	for _, f := range features {
		if f < 0 || f >= int64(len(coeff)) || seen[f] {
			return m70Err(al.Invalid)
		}
		seen[f] = true
		perm := []int{}
		sum := new(big.Int)
		var total int64
		var visit func(uint) error
		visit = func(used uint) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if len(perm) == len(x) {
				total++
				for i, j := range perm {
					d := new(big.Int).Sub(m70I(x[j][f]), m70I(x[i][f]))
					d.Mul(d, m70I(coeff[f]))
					d.Add(d, residual[i])
					sum.Add(sum, new(big.Int).Mul(d, d))
				}
				return nil
			}
			for j := range x {
				bit := uint(1) << j
				if used&bit == 0 {
					perm = append(perm, j)
					if e := visit(used | bit); e != nil {
						return e
					}
					perm = perm[:len(perm)-1]
				}
			}
			return nil
		}
		if e := visit(0); e != nil {
			return nil, e
		}
		before := new(big.Rat).SetFrac(base, m70I(int64(len(x))))
		after := new(big.Rat).SetFrac(sum, m70I(total*int64(len(x))))
		out = append(out, al.Inputs{"feature": f, "permutation_count": total, "baseline_mse": before.RatString(), "mean_permuted_mse": after.RatString(), "importance": m70Sub(after, before).RatString()})
	}
	return wave12Finish(ctx, out)
}
