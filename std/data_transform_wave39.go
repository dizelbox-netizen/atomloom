package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerDataTransformWave39(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_pairwise_preference_counts_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "rankings": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildPairwisePreferenceCounts},
		{Descriptor: al.Spec{Name: "records.aggregate_ranked_preference_scores_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "rankings": al.Records, "scores": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: aggregateRankedPreferenceScores},
		{Descriptor: al.Spec{Name: "records.compute_preference_strong_paths_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "rankings": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: computePreferenceStrongPaths},
		{Descriptor: al.Spec{Name: "records.aggregate_ranked_preference_elimination_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "rankings": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: aggregateRankedPreferenceElimination},
		{Descriptor: al.Spec{Name: "records.compute_preference_majority_components_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "rankings": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: computePreferenceMajorityComponents},
		{Descriptor: al.Spec{Name: "records.compute_ranked_preference_pairwise_agreement_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Array, "pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: computeRankedPreferencePairwiseAgreement},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave39Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave39Candidates(v any) ([]string, map[string]int, error) {
	cs, e := wave12Names(v, 64, false)
	if e != nil {
		return nil, nil, e
	}
	idx := map[string]int{}
	for i, x := range cs {
		idx[x] = i
	}
	return cs, idx, nil
}
func wave39Ranking(v any, idx map[string]int) ([]int, []int, error) {
	xs, e := wave12Names(v, 64, false)
	if e != nil {
		return nil, nil, e
	}
	if len(xs) != len(idx) {
		return nil, nil, al.Reject(al.Invalid)
	}
	order, pos := make([]int, len(xs)), make([]int, len(xs))
	for i, x := range xs {
		j, ok := idx[x]
		if !ok {
			return nil, nil, al.Reject(al.Invalid)
		}
		order[i] = j
		pos[j] = i
	}
	return order, pos, nil
}

type wave39Rank struct {
	order, pos []int
	weight     int64
}

func wave39Read(ctx context.Context, in al.Inputs) ([]string, []wave39Rank, error) {
	cs, idx, e := wave39Candidates(in["candidates"])
	if e != nil {
		return nil, nil, e
	}
	rows, e := wave12Rows(in["rankings"])
	if e != nil {
		return nil, nil, e
	}
	if len(rows) == 0 || len(rows) > 256 {
		return nil, nil, al.Reject(al.Invalid)
	}
	out := make([]wave39Rank, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		w, ok := r["weight"].(int64)
		if len(r) != 2 || !ok || w <= 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		order, pos, e := wave39Ranking(r["ranking"], idx)
		if e != nil {
			return nil, nil, e
		}
		out = append(out, wave39Rank{order, pos, w})
	}
	return cs, out, nil
}
func wave39Zeros(n int) []*big.Int {
	a := make([]*big.Int, n)
	for i := range a {
		a[i] = new(big.Int)
	}
	return a
}
func wave39Counts(ctx context.Context, n int, rs []wave39Rank) ([][]*big.Int, error) {
	out := make([][]*big.Int, n)
	for i := range out {
		out[i] = wave39Zeros(n)
	}
	for _, r := range rs {
		w := big.NewInt(r.weight)
		for i := 0; i < n; i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for j := i + 1; j < n; j++ {
				a, b := r.order[i], r.order[j]
				out[a][b].Add(out[a][b], w)
			}
		}
	}
	return out, nil
}
func buildPairwisePreferenceCounts(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave39Start(ctx, in, 2); e != nil {
		return nil, e
	}
	cs, rs, e := wave39Read(ctx, in)
	if e != nil {
		return nil, e
	}
	counts, e := wave39Counts(ctx, len(cs), rs)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	for i, a := range cs {
		for j := i + 1; j < len(cs); j++ {
			out = append(out, al.Inputs{"left": a, "right": cs[j], "left_preferred": counts[i][j].String(), "right_preferred": counts[j][i].String()})
		}
	}
	return wave12Finish(ctx, out)
}
func aggregateRankedPreferenceScores(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave39Start(ctx, in, 3); e != nil {
		return nil, e
	}
	cs, rs, e := wave39Read(ctx, in)
	if e != nil {
		return nil, e
	}
	raw, ok := in["scores"].([]any)
	if !ok || len(raw) != len(cs) {
		return nil, al.Reject(al.Invalid)
	}
	scores := make([]int64, len(raw))
	for i, x := range raw {
		v, ok := x.(int64)
		if !ok || v < 0 || i > 0 && v > scores[i-1] {
			return nil, al.Reject(al.Invalid)
		}
		scores[i] = v
	}
	totals := wave39Zeros(len(cs))
	for _, r := range rs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i, c := range r.order {
			totals[c].Add(totals[c], new(big.Int).Mul(big.NewInt(scores[i]), big.NewInt(r.weight)))
		}
	}
	out := make([]any, 0, len(cs))
	for i, c := range cs {
		out = append(out, al.Inputs{"candidate": c, "score": totals[i].String()})
	}
	return wave12Finish(ctx, out)
}
func computePreferenceStrongPaths(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave39Start(ctx, in, 2); e != nil {
		return nil, e
	}
	cs, rs, e := wave39Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(cs)
	counts, e := wave39Counts(ctx, n, rs)
	if e != nil {
		return nil, e
	}
	paths := make([][]*big.Int, n)
	for i := range paths {
		paths[i] = wave39Zeros(n)
		for j := 0; j < n; j++ {
			if counts[i][j].Cmp(counts[j][i]) > 0 {
				paths[i][j].Set(counts[i][j])
			}
		}
	}
	for k := 0; k < n; k++ {
		for i := 0; i < n; i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if i == k {
				continue
			}
			for j := 0; j < n; j++ {
				if j == i || j == k {
					continue
				}
				v := paths[i][k]
				if paths[k][j].Cmp(v) < 0 {
					v = paths[k][j]
				}
				if v.Cmp(paths[i][j]) > 0 {
					paths[i][j].Set(v)
				}
			}
		}
	}
	out := make([]any, 0)
	for i, a := range cs {
		for j := i + 1; j < n; j++ {
			out = append(out, al.Inputs{"left": a, "right": cs[j], "left_to_right": paths[i][j].String(), "right_to_left": paths[j][i].String()})
		}
	}
	return wave12Finish(ctx, out)
}
func aggregateRankedPreferenceElimination(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave39Start(ctx, in, 2); e != nil {
		return nil, e
	}
	cs, rs, e := wave39Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(cs)
	active := make([]bool, n)
	for i := range active {
		active[i] = true
	}
	total := new(big.Int)
	for _, r := range rs {
		total.Add(total, big.NewInt(r.weight))
	}
	rounds := make([]any, 0, n)
	var winner any
	status := "tie"
	for step := 0; step < n; step++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		counts := wave39Zeros(n)
		for _, r := range rs {
			for _, j := range r.order {
				if active[j] {
					counts[j].Add(counts[j], big.NewInt(r.weight))
					break
				}
			}
		}
		minIdx, maxIdx := -1, -1
		minTies := 0
		votes := make([]any, 0)
		for j, c := range cs {
			if !active[j] {
				continue
			}
			v := counts[j]
			votes = append(votes, al.Inputs{"candidate": c, "weight": v.String()})
			if minIdx < 0 || v.Cmp(counts[minIdx]) < 0 {
				minIdx = j
				minTies = 1
			} else if v.Cmp(counts[minIdx]) == 0 {
				minTies++
			}
			if maxIdx < 0 || v.Cmp(counts[maxIdx]) > 0 {
				maxIdx = j
			}
		}
		r := al.Inputs{"counts": votes, "eliminated": nil}
		if new(big.Int).Lsh(new(big.Int).Set(counts[maxIdx]), 1).Cmp(total) > 0 {
			winner = cs[maxIdx]
			status = "majority"
			rounds = append(rounds, r)
			break
		}
		if minTies != 1 {
			rounds = append(rounds, r)
			break
		}
		active[minIdx] = false
		r["eliminated"] = cs[minIdx]
		rounds = append(rounds, r)
	}
	return wave12Finish(ctx, al.Inputs{"rounds": rounds, "status": status, "winner": winner})
}
func computePreferenceMajorityComponents(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave39Start(ctx, in, 2); e != nil {
		return nil, e
	}
	cs, rs, e := wave39Read(ctx, in)
	if e != nil {
		return nil, e
	}
	n := len(cs)
	counts, e := wave39Counts(ctx, n, rs)
	if e != nil {
		return nil, e
	}
	reach := make([][]bool, n)
	for i := range reach {
		reach[i] = make([]bool, n)
		for j := 0; j < n; j++ {
			reach[i][j] = i == j || counts[i][j].Cmp(counts[j][i]) > 0
		}
	}
	for k := 0; k < n; k++ {
		for i := 0; i < n; i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for j := 0; j < n; j++ {
				reach[i][j] = reach[i][j] || reach[i][k] && reach[k][j]
			}
		}
	}
	ids := make([]int, n)
	for i := range ids {
		ids[i] = -1
	}
	groups := make([][]int, 0)
	for i := 0; i < n; i++ {
		if ids[i] >= 0 {
			continue
		}
		group := make([]int, 0)
		for j := i; j < n; j++ {
			if reach[i][j] && reach[j][i] {
				ids[j] = len(groups)
				group = append(group, j)
			}
		}
		groups = append(groups, group)
	}
	out := make([]any, 0, len(groups))
	for k, g := range groups {
		members := make([]any, 0, len(g))
		incoming := map[int]bool{}
		for _, j := range g {
			members = append(members, cs[j])
			for i := 0; i < n; i++ {
				if ids[i] != k && counts[i][j].Cmp(counts[j][i]) > 0 {
					incoming[ids[i]] = true
				}
			}
		}
		out = append(out, al.Inputs{"members": members, "incoming_components": int64(len(incoming))})
	}
	return wave12Finish(ctx, out)
}
func computeRankedPreferencePairwiseAgreement(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave39Start(ctx, in, 2); e != nil {
		return nil, e
	}
	cs, idx, e := wave39Candidates(in["candidates"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["pairs"])
	if e != nil {
		return nil, e
	}
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		_, l, e := wave39Ranking(r["left"], idx)
		if e != nil {
			return nil, e
		}
		_, rr, e := wave39Ranking(r["right"], idx)
		if e != nil {
			return nil, e
		}
		var agree, disagree int64
		for j := range cs {
			for k := j + 1; k < len(cs); k++ {
				if (l[j] < l[k]) == (rr[j] < rr[k]) {
					agree++
				} else {
					disagree++
				}
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "agreeing_pairs": agree, "disagreeing_pairs": disagree})
	}
	return wave12Finish(ctx, out)
}
