package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
	"unicode/utf8"
)

func registerExactResearchWave52(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "time.match_event_ticks_minimum_total_lag_int", Version: "1.0.0", Inputs: al.Ports{"expected": al.Array, "observed": al.Array, "max_lag": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: w52Match},
		{Descriptor: al.Spec{Name: "optimization.minimum_maximum_lateness_release_int", Version: "1.0.0", Inputs: al.Ports{"jobs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: w52Lateness},
		{Descriptor: al.Spec{Name: "metrics.circular_shift_association_exact_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: w52Shift},
		{Descriptor: al.Spec{Name: "metrics.stratified_assignment_randomization_exact_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: w52Randomization},
		{Descriptor: al.Spec{Name: "metrics.group_binary_error_rate_gaps_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: w52Gap},
		{Descriptor: al.Spec{Name: "metrics.stratified_pair_auc_exact_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: w52AUC},
		{Descriptor: al.Spec{Name: "metrics.online_fixed_expert_regret_int", Version: "1.0.0", Inputs: al.Ports{"losses": al.Array, "chosen": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: w52Regret},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

func w52Err(c al.Code) (any, error)  { return nil, al.Reject(c) }
func w52Big(x int64) *big.Int        { return big.NewInt(x) }
func w52AbsDiff(a, b int64) *big.Int { return new(big.Int).Abs(new(big.Int).Sub(w52Big(a), w52Big(b))) }
func w52Group(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) > 0 && len(s) <= 64 && utf8.ValidString(s)
}
func w52Sorted(xs []int64) bool {
	return sort.SliceIsSorted(xs, func(i, j int) bool { return xs[i] < xs[j] })
}

type w52MatchCell struct {
	count  int
	cost   *big.Int
	action byte
}

func w52Match(ctx context.Context, in al.Inputs) (any, error) {
	a, e := research45Ints(ctx, in["expected"], 128)
	if e != nil {
		return nil, e
	}
	b, e := research45Ints(ctx, in["observed"], 128)
	if e != nil {
		return nil, e
	}
	lag, ok := in["max_lag"].(int64)
	if !ok || lag < 0 || !w52Sorted(a) || !w52Sorted(b) {
		return w52Err(al.Invalid)
	}
	n, m := len(a), len(b)
	dp := make([][]w52MatchCell, n+1)
	for i := range dp {
		dp[i] = make([]w52MatchCell, m+1)
		for j := range dp[i] {
			dp[i][j].cost = new(big.Int)
		}
	}
	better := func(x, y w52MatchCell) bool { return x.count > y.count || x.count == y.count && x.cost.Cmp(y.cost) < 0 }
	// Match wins exact objective ties, then skip observed, then skip expected.
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if ctx.Err() != nil {
				return w52Err(al.Canceled)
			}
			best := w52MatchCell{dp[i+1][j].count, dp[i+1][j].cost, 'e'}
			y := w52MatchCell{dp[i][j+1].count, dp[i][j+1].cost, 'o'}
			if better(y, best) || y.count == best.count && y.cost.Cmp(best.cost) == 0 {
				best = y
			}
			d := w52AbsDiff(a[i], b[j])
			if d.Cmp(w52Big(lag)) <= 0 {
				y = w52MatchCell{dp[i+1][j+1].count + 1, new(big.Int).Add(dp[i+1][j+1].cost, d), 'm'}
				if better(y, best) || y.count == best.count && y.cost.Cmp(best.cost) == 0 {
					best = y
				}
			}
			dp[i][j] = best
		}
	}
	rows := []any{}
	for i, j := 0, 0; i < n && j < m; {
		switch dp[i][j].action {
		case 'm':
			rows = append(rows, al.Inputs{"expected_ordinal": int64(i), "observed_ordinal": int64(j), "expected": a[i], "observed": b[j]})
			i++
			j++
		case 'o':
			j++
		case 'e':
			i++
		}
	}
	return inferenceFinish(ctx, al.Inputs{"count": int64(dp[0][0].count), "total_absolute_lag": dp[0][0].cost.String(), "pairs": rows})
}

func w52Lateness(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["jobs"], 8)
	if e != nil {
		return nil, e
	}
	jobs := make([][]int64, len(rows))
	for i, r := range rows {
		v, e := inferenceRow(ctx, r, "release", "duration", "due")
		if e != nil {
			return nil, e
		}
		if v[1] <= 0 {
			return w52Err(al.Invalid)
		}
		jobs[i] = v
	}
	var best *big.Int
	var winner []int
	var starts, finishes []any
	order := make([]int, 0, len(jobs))
	startPath, finishPath := []any{}, []any{}
	var search func(int, *big.Int, *big.Int) error
	search = func(mask int, finish, worst *big.Int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(order) == len(jobs) {
			if best == nil || worst.Cmp(best) < 0 {
				best = new(big.Int).Set(worst)
				winner = append([]int(nil), order...)
				starts = append([]any(nil), startPath...)
				finishes = append([]any(nil), finishPath...)
			}
			return nil
		}
		for i, j := range jobs {
			if mask&(1<<i) != 0 {
				continue
			}
			s := w52Big(j[0])
			if finish != nil && finish.Cmp(s) > 0 {
				s = new(big.Int).Set(finish)
			}
			f := new(big.Int).Add(s, w52Big(j[1]))
			l := new(big.Int).Sub(f, w52Big(j[2]))
			w := l
			if worst != nil && worst.Cmp(w) > 0 {
				w = worst
			}
			if best != nil && w.Cmp(best) > 0 {
				continue
			}
			order = append(order, i)
			startPath = append(startPath, s.String())
			finishPath = append(finishPath, f.String())
			if e := search(mask|1<<i, f, w); e != nil {
				return e
			}
			order = order[:len(order)-1]
			startPath = startPath[:len(startPath)-1]
			finishPath = finishPath[:len(finishPath)-1]
		}
		return nil
	}
	if e := search(0, nil, nil); e != nil {
		return nil, e
	}
	out := []any{}
	for i, j := range winner {
		out = append(out, al.Inputs{"job_ordinal": int64(j), "start": starts[i], "finish": finishes[i]})
	}
	return inferenceFinish(ctx, al.Inputs{"maximum_lateness": best.String(), "schedule": out})
}

func w52Shift(ctx context.Context, in al.Inputs) (any, error) {
	a, e := research45Ints(ctx, in["left"], 256)
	if e != nil {
		return nil, e
	}
	b, e := research45Ints(ctx, in["right"], 256)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if n != len(b) || n < 2 {
		return w52Err(al.Invalid)
	}
	sa, sb := new(big.Int), new(big.Int)
	for i := range a {
		sa.Add(sa, w52Big(a[i]))
		sb.Add(sb, w52Big(b[i]))
	}
	offset := new(big.Int).Mul(sa, sb)
	scores := []any{}
	var initial *big.Int
	var extreme int64
	for k := 0; k < n; k++ {
		c := new(big.Int)
		for i := range a {
			if ctx.Err() != nil {
				return w52Err(al.Canceled)
			}
			c.Add(c, new(big.Int).Mul(w52Big(a[i]), w52Big(b[(i+k)%n])))
		}
		c.Mul(c, w52Big(int64(n)))
		c.Sub(c, offset)
		if k == 0 {
			initial = new(big.Int).Abs(c)
		}
		if new(big.Int).Abs(c).Cmp(initial) >= 0 {
			extreme++
		}
		scores = append(scores, c.String())
	}
	return inferenceFinish(ctx, al.Inputs{"centered_cross_products": scores, "at_least_observed": extreme, "enumerated": int64(n), "fraction": inferenceRatio(w52Big(extreme), w52Big(int64(n)))})
}

type w52Block struct {
	values      []int64
	treated     int
	sum, actual *big.Int
}

func w52Randomization(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 16)
	if e != nil {
		return nil, e
	}
	groups := map[string]*w52Block{}
	keys := []string{}
	for _, v := range rows {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return w52Err(al.Invalid)
		}
		g, gok := w52Group(r["block"])
		x, xok := r["value"].(int64)
		t, tok := r["treated"].(bool)
		if !gok || !xok || !tok {
			return w52Err(al.Invalid)
		}
		b := groups[g]
		if b == nil {
			b = &w52Block{sum: new(big.Int), actual: new(big.Int)}
			groups[g] = b
			keys = append(keys, g)
		}
		b.values = append(b.values, x)
		b.sum.Add(b.sum, w52Big(x))
		if t {
			b.treated++
			b.actual.Add(b.actual, w52Big(x))
		}
	}
	sort.Strings(keys)
	contrast := func(b *w52Block, ts *big.Int) *big.Rat {
		a := new(big.Rat).SetFrac(ts, w52Big(int64(b.treated)))
		right := new(big.Int).Sub(b.sum, ts)
		c := new(big.Rat).SetFrac(right, w52Big(int64(len(b.values)-b.treated)))
		return new(big.Rat).Sub(a, c)
	}
	observed := new(big.Rat)
	for _, k := range keys {
		b := groups[k]
		if b.treated == 0 || b.treated == len(b.values) {
			return w52Err(al.Invalid)
		}
		observed.Add(observed, contrast(b, b.actual))
	}
	abs := new(big.Rat).Abs(observed)
	var total, tail int64
	var visit func(int, *big.Rat) error
	visit = func(ix int, acc *big.Rat) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if ix == len(keys) {
			total++
			if new(big.Rat).Abs(acc).Cmp(abs) >= 0 {
				tail++
			}
			return nil
		}
		b := groups[keys[ix]]
		for mask := 0; mask < 1<<len(b.values); mask++ {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if bits.OnesCount(uint(mask)) != b.treated {
				continue
			}
			s := new(big.Int)
			for i, v := range b.values {
				if mask&(1<<i) != 0 {
					s.Add(s, w52Big(v))
				}
			}
			if e := visit(ix+1, new(big.Rat).Add(acc, contrast(b, s))); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, new(big.Rat)); e != nil {
		return nil, e
	}
	return inferenceFinish(ctx, al.Inputs{"observed_sum_block_contrasts": inferenceRat(observed), "enumerated": total, "at_least_observed": tail, "fraction": inferenceRatio(w52Big(tail), w52Big(total))})
}

type w52Conf struct{ tp, fp, tn, fn int64 }

func w52Gap(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 1024)
	if e != nil {
		return nil, e
	}
	groups := map[string]*w52Conf{}
	keys := []string{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return w52Err(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return w52Err(al.Invalid)
		}
		g, gok := w52Group(r["group"])
		a, aok := r["actual"].(bool)
		p, pok := r["predicted"].(bool)
		if !gok || !aok || !pok {
			return w52Err(al.Invalid)
		}
		c := groups[g]
		if c == nil {
			if len(keys) >= 64 {
				return w52Err(al.Limit)
			}
			c = &w52Conf{}
			groups[g] = c
			keys = append(keys, g)
		}
		switch {
		case a && p:
			c.tp++
		case a:
			c.fn++
		case p:
			c.fp++
		default:
			c.tn++
		}
	}
	if len(keys) < 2 {
		return w52Err(al.Invalid)
	}
	sort.Strings(keys)
	out := []any{}
	var lowTP, highTP, lowFP, highFP *big.Rat
	update := func(n, d int64, low, high **big.Rat) any {
		if d == 0 {
			return nil
		}
		x := new(big.Rat).SetFrac64(n, d)
		if *low == nil || x.Cmp(*low) < 0 {
			*low = x
		}
		if *high == nil || x.Cmp(*high) > 0 {
			*high = x
		}
		return inferenceRat(x)
	}
	for _, g := range keys {
		c := groups[g]
		tp := update(c.tp, c.tp+c.fn, &lowTP, &highTP)
		fp := update(c.fp, c.fp+c.tn, &lowFP, &highFP)
		out = append(out, al.Inputs{"group": g, "tp": c.tp, "fp": c.fp, "tn": c.tn, "fn": c.fn, "tpr": tp, "fpr": fp})
	}
	// Missing denominators are explicit; no gap across incomplete groups.
	var tg, fg any
	allT, allF := true, true
	for _, g := range keys {
		c := groups[g]
		allT = allT && c.tp+c.fn > 0
		allF = allF && c.fp+c.tn > 0
	}
	if allT {
		tg = inferenceRat(new(big.Rat).Sub(highTP, lowTP))
	}
	if allF {
		fg = inferenceRat(new(big.Rat).Sub(highFP, lowFP))
	}
	return inferenceFinish(ctx, al.Inputs{"groups": out, "tpr_gap": tg, "fpr_gap": fg})
}

type w52Scores struct{ pos, neg []int64 }

func w52AUC(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["rows"], 512)
	if e != nil {
		return nil, e
	}
	groups := map[string]*w52Scores{}
	keys := []string{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return w52Err(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return w52Err(al.Invalid)
		}
		g, gok := w52Group(r["stratum"])
		x, xok := r["score"].(int64)
		a, aok := r["positive"].(bool)
		if !gok || !xok || !aok {
			return w52Err(al.Invalid)
		}
		c := groups[g]
		if c == nil {
			if len(keys) >= 64 {
				return w52Err(al.Limit)
			}
			c = &w52Scores{}
			groups[g] = c
			keys = append(keys, g)
		}
		if a {
			c.pos = append(c.pos, x)
		} else {
			c.neg = append(c.neg, x)
		}
	}
	sort.Strings(keys)
	out := []any{}
	var pairs, credit int64
	for _, g := range keys {
		c := groups[g]
		var n, k int64
		for _, p := range c.pos {
			for _, q := range c.neg {
				if ctx.Err() != nil {
					return w52Err(al.Canceled)
				}
				n++
				if p > q {
					k += 2
				} else if p == q {
					k++
				}
			}
		}
		var ratio any
		if n > 0 {
			ratio = inferenceRatio(w52Big(k), w52Big(2*n))
		}
		pairs += n
		credit += k
		out = append(out, al.Inputs{"stratum": g, "pairs": n, "double_credit": k, "auc": ratio})
	}
	if pairs == 0 {
		return w52Err(al.Invalid)
	}
	return inferenceFinish(ctx, al.Inputs{"within_stratum_pairs": pairs, "double_credit": credit, "auc": inferenceRatio(w52Big(credit), w52Big(2*pairs)), "strata": out})
}

func w52Regret(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["losses"], 512)
	if e != nil {
		return nil, e
	}
	chosen, e := research45Ints(ctx, in["chosen"], 512)
	if e != nil {
		return nil, e
	}
	if len(rows) != len(chosen) {
		return w52Err(al.Invalid)
	}
	sums := []*big.Int{}
	actual := new(big.Int)
	prefix := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return w52Err(al.Canceled)
		}
		x, e := research45Ints(ctx, v, 64)
		if e != nil {
			return nil, e
		}
		if i == 0 {
			for range x {
				sums = append(sums, new(big.Int))
			}
		}
		if len(x) != len(sums) || chosen[i] < 0 || chosen[i] >= int64(len(x)) {
			return w52Err(al.Invalid)
		}
		for j, l := range x {
			if l < 0 {
				return w52Err(al.Invalid)
			}
			sums[j].Add(sums[j], w52Big(l))
		}
		actual.Add(actual, w52Big(x[chosen[i]]))
		best := 0
		for j := range sums {
			if sums[j].Cmp(sums[best]) < 0 {
				best = j
			}
		}
		prefix = append(prefix, al.Inputs{"round": int64(i), "chosen_loss": actual.String(), "best_fixed_ordinal": int64(best), "best_fixed_loss": sums[best].String(), "regret": new(big.Int).Sub(actual, sums[best]).String()})
	}
	return inferenceFinish(ctx, al.Inputs{"prefix": prefix})
}
