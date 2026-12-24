package std

import (
	"context"
	"math/big"
	"sort"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactResearchWave48(r *al.Registry) error {
	for _, f := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.huber_location_interval_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "delta": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research48Huber},
		{Descriptor: al.Spec{Name: "metrics.paired_brier_missing_outcome_bounds_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "scale": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: research48Brier},
		{Descriptor: al.Spec{Name: "design.audit_linear_contrast_estimability_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "contrasts": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: research48Estimability},
		{Descriptor: al.Spec{Name: "metrics.adjusted_rand_index_exact", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: research48ARI},
	} {
		if e := r.Register(f); e != nil {
			return e
		}
	}
	return nil
}

// Sum of clipped residuals is continuous, and decreases with slope equal
// to minus the number of observations whose residual is inside ±delta.
func research48Huber(ctx context.Context, in al.Inputs) (any, error) {
	x, e := research47Ints(ctx, in["samples"], 1024)
	if e != nil {
		return nil, e
	}
	delta, ok := in["delta"].(int64)
	if len(in) != 2 || !ok || delta <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	type event struct {
		v     *big.Int
		slope int64
	}
	events := make([]event, 0, 2*len(x))
	d := big.NewInt(delta)
	for _, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		events = append(events, event{new(big.Int).Sub(big.NewInt(v), d), 1}, event{new(big.Int).Add(big.NewInt(v), d), -1})
	}
	sort.Slice(events, func(i, j int) bool { return events[i].v.Cmp(events[j].v) < 0 })
	score := new(big.Int).Mul(big.NewInt(int64(len(x))), d)
	prev := events[0].v
	active := int64(0)
	var low, high *big.Rat
	root := func(v *big.Rat) {
		if low == nil || v.Cmp(low) < 0 {
			low = new(big.Rat).Set(v)
		}
		if high == nil || v.Cmp(high) > 0 {
			high = new(big.Rat).Set(v)
		}
	}
	for _, event := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		distance := new(big.Int).Sub(event.v, prev)
		next := new(big.Int).Sub(score, new(big.Int).Mul(big.NewInt(active), distance))
		if score.Sign() == 0 {
			root(new(big.Rat).SetInt(prev))
		}
		if next.Sign() == 0 {
			root(new(big.Rat).SetInt(event.v))
		}
		if score.Sign() > 0 && next.Sign() < 0 && active > 0 {
			root(new(big.Rat).Add(new(big.Rat).SetInt(prev), new(big.Rat).SetFrac(score, big.NewInt(active))))
		}
		score = next
		prev = event.v
		active += event.slope
	}
	if low == nil || high == nil {
		return nil, al.Reject(al.Invalid)
	}
	midpoint := research45Div(research45Add(low, high), research45R(2))
	loss := new(big.Rat)
	dr := research45R(delta)
	for _, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := new(big.Rat).Abs(research45Sub(research45R(v), midpoint))
		if r.Cmp(dr) <= 0 {
			loss.Add(loss, inferenceSquare(r))
		} else {
			loss.Add(loss, research45Sub(research45Mul(research45Mul(research45R(2), dr), r), inferenceSquare(dr)))
		}
	}
	return inferenceFinish(ctx, al.Inputs{"sample_count": int64(len(x)), "minimizer_lower": inferenceRat(low), "minimizer_upper": inferenceRat(high), "midpoint": inferenceRat(midpoint), "doubled_loss": inferenceRat(loss)})
}

func research48Brier(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 512)
	if e != nil {
		return nil, e
	}
	scale, ok := in["scale"].(int64)
	if len(in) != 2 || !ok || scale <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	totals := make([]*big.Int, 6)
	for i := range totals {
		totals[i] = new(big.Int)
	}
	var unknown int64
	sq := func(n int64) *big.Int { return new(big.Int).Mul(big.NewInt(n), big.NewInt(n)) }
	bounds := func(a, b *big.Int) (*big.Int, *big.Int) {
		if a.Cmp(b) <= 0 {
			return a, b
		}
		return b, a
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		l, a := r["left_score"].(int64)
		v, b := r["right_score"].(int64)
		event, c := r["event"].(string)
		if !a || !b || !c || l < 0 || l > scale || v < 0 || v > scale {
			return nil, al.Reject(al.Invalid)
		}
		l0, l1 := sq(l), sq(scale-l)
		r0, r1 := sq(v), sq(scale-v)
		var x0, x1, y0, y1, z0, z1 *big.Int
		switch event {
		case "negative":
			x0, x1 = l0, l0
			y0, y1 = r0, r0
			z0 = new(big.Int).Sub(r0, l0)
			z1 = z0
		case "positive":
			x0, x1 = l1, l1
			y0, y1 = r1, r1
			z0 = new(big.Int).Sub(r1, l1)
			z1 = z0
		case "unknown":
			unknown++
			x0, x1 = bounds(l0, l1)
			y0, y1 = bounds(r0, r1)
			z0, z1 = bounds(new(big.Int).Sub(r0, l0), new(big.Int).Sub(r1, l1))
		default:
			return nil, al.Reject(al.Invalid)
		}
		for i, x := range []*big.Int{x0, x1, y0, y1, z0, z1} {
			totals[i].Add(totals[i], x)
		}
	}
	den := new(big.Int).Mul(sq(scale), big.NewInt(int64(len(rows))))
	out := func(i int) al.Inputs {
		return al.Inputs{"lower": inferenceRatio(totals[i], den), "upper": inferenceRatio(totals[i+1], den)}
	}
	status := "sign_not_identified"
	if totals[4].Sign() > 0 {
		status = "right_always_higher_loss"
	} else if totals[5].Sign() < 0 {
		status = "left_always_higher_loss"
	} else if totals[4].Sign() == 0 && totals[5].Sign() == 0 {
		status = "always_equal_loss"
	}
	return inferenceFinish(ctx, al.Inputs{"sample_count": int64(len(rows)), "unknown_outcomes": unknown, "left_mean_brier": out(0), "right_mean_brier": out(2), "paired_right_minus_left_mean_brier": out(4), "paired_sign_evidence": status})
}

// Compute RREF of the transpose while accumulating row operations. A
// nonzero transformed RHS in a zero row yields an explicit null witness.
func research48Estimability(ctx context.Context, in al.Inputs) (any, error) {
	x, e := research47Matrix(ctx, in["matrix"], 32)
	if e != nil {
		return nil, e
	}
	contrasts, e := research47Matrix(ctx, in["contrasts"], 32)
	if e != nil {
		return nil, e
	}
	n, p := len(x), len(x[0])
	if len(in) != 2 || p > 16 || len(contrasts[0]) != p {
		return nil, al.Reject(al.Invalid)
	}
	a := make([][]*big.Rat, p)
	for i := 0; i < p; i++ {
		a[i] = make([]*big.Rat, n+p)
		for j := 0; j < n; j++ {
			a[i][j] = research45R(x[j][i])
		}
		for j := 0; j < p; j++ {
			v := int64(0)
			if i == j {
				v = 1
			}
			a[i][n+j] = research45R(v)
		}
	}
	pivot := []int{}
	rank := 0
	for j := 0; j < n && rank < p; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := rank
		for i < p && a[i][j].Sign() == 0 {
			i++
		}
		if i == p {
			continue
		}
		a[rank], a[i] = a[i], a[rank]
		d := new(big.Rat).Set(a[rank][j])
		for k := 0; k < n+p; k++ {
			a[rank][k].Quo(a[rank][k], d)
		}
		for row := 0; row < p; row++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if row == rank || a[row][j].Sign() == 0 {
				continue
			}
			m := new(big.Rat).Set(a[row][j])
			for col := 0; col < n+p; col++ {
				a[row][col].Sub(a[row][col], research45Mul(m, a[rank][col]))
			}
		}
		pivot = append(pivot, j)
		rank++
	}
	out := make([]any, 0, len(contrasts))
	for i, c := range contrasts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		transformed := make([]*big.Rat, p)
		for j := 0; j < p; j++ {
			transformed[j] = new(big.Rat)
			for k := 0; k < p; k++ {
				transformed[j].Add(transformed[j], research45Mul(a[j][n+k], research45R(c[k])))
			}
		}
		fail := rank
		for fail < p && transformed[fail].Sign() == 0 {
			fail++
		}
		var weights, witness any
		estimable := fail == p
		if estimable {
			w := make([]any, n)
			for j := range w {
				w[j] = inferenceRat(research45R(0))
			}
			for j, col := range pivot {
				w[col] = inferenceRat(transformed[j])
			}
			weights = w
		} else {
			v := make([]any, p)
			for j := range v {
				v[j] = inferenceRat(research45Div(a[fail][n+j], transformed[fail]))
			}
			witness = v
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "estimable": estimable, "row_weights": weights, "null_witness": witness})
	}
	return inferenceFinish(ctx, al.Inputs{"row_count": int64(n), "parameter_count": int64(p), "rank": int64(rank), "contrasts": out})
}

func research48ARI(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 2048)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 || len(rows) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	valid := func(s string) bool { return len(s) > 0 && len(s) <= 256 && utf8.ValidString(s) }
	left, right := map[string]int64{}, map[string]int64{}
	type cell struct{ l, r string }
	joint := map[cell]int64{}
	seen := map[string]bool{}
	var agree, leftSame, rightSame int64
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, a := row["id"].(string)
		l, b := row["left"].(string)
		r, c := row["right"].(string)
		if !a || !b || !c || !valid(id) || !valid(l) || !valid(r) {
			return nil, al.Reject(al.Invalid)
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		k := cell{l, r}
		// Each new member adds precisely the previous members in the same cell.
		agree += joint[k]
		leftSame += left[l]
		rightSame += right[r]
		joint[k]++
		left[l]++
		right[r]++
	}
	n := int64(len(rows))
	pairs := n * (n - 1) / 2
	differentBoth := pairs - leftSame - rightSame + agree
	num := 2 * (pairs*agree - leftSame*rightSame)
	den := pairs*(leftSame+rightSame) - 2*leftSame*rightSame
	var ari any
	if den != 0 {
		ari = inferenceRat(big.NewRat(num, den))
	}
	return inferenceFinish(ctx, al.Inputs{"sample_count": n, "pair_count": pairs, "same_both": agree, "same_left_only": leftSame - agree, "same_right_only": rightSame - agree, "different_both": differentBoth, "adjusted_rand_defined": den != 0, "adjusted_rand_index": ari})
}
