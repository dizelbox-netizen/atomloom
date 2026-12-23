package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

const wave11Limit = 4096
const wave11Wire = 1 << 20

func registerDataTransformWave11(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.assign_stratified_folds", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fold_count": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: assignStratifiedFolds},
		{Descriptor: al.Spec{Name: "records.prorate_interval_amount_int", Version: "1.0.0", Inputs: al.Ports{"start": al.Int, "end": al.Int, "amount": al.Int, "boundaries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: prorateIntervalAmount},
		{Descriptor: al.Spec{Name: "records.group_rank_intervals_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupRankIntervals},
		{Descriptor: al.Spec{Name: "records.group_pairwise_deltas_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupPairwiseDeltas},
		{Descriptor: al.Spec{Name: "records.group_cumulative_shares_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupCumulativeShares},
		{Descriptor: al.Spec{Name: "records.interpolate_missing_group_values_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: interpolateMissingGroupValues},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave11Text(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave11Rows(v any) ([]any, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave11Limit {
		return nil, al.Reject(al.Limit)
	}
	for _, r := range rows {
		if _, ok := r.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return rows, nil
}
func wave11Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > wave11Wire {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave11Ratio(q *big.Rat) al.Inputs {
	return al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
}
func assignStratifiedFolds(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave11Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	folds, ok := in["fold_count"].(int64)
	if !ok || folds < 2 || folds > 128 {
		return nil, al.Reject(al.Invalid)
	}
	counts := map[string]int64{}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := wave11Text(r["stratum"])
		if e != nil {
			return nil, e
		}
		n := counts[s]
		counts[s]++
		out = append(out, al.Inputs{"ordinal": int64(i), "fold": n % folds, "stratum_ordinal": n})
	}
	return wave11Finish(ctx, out)
}
func prorateIntervalAmount(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	start, aok := in["start"].(int64)
	end, bok := in["end"].(int64)
	amount, vok := in["amount"].(int64)
	raw, ok := in["boundaries"].([]any)
	if !aok || !bok || !vok || !ok || start >= end {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) >= wave11Limit {
		return nil, al.Reject(al.Limit)
	}
	cuts := make([]int64, 0, len(raw)+2)
	cuts = append(cuts, start)
	for _, v := range raw {
		n, ok := v.(int64)
		if !ok || n <= cuts[len(cuts)-1] || n >= end {
			return nil, al.Reject(al.Invalid)
		}
		cuts = append(cuts, n)
	}
	cuts = append(cuts, end)
	denominator := new(big.Int).Sub(big.NewInt(end), big.NewInt(start))
	magnitude := new(big.Int).Abs(big.NewInt(amount))
	remaining := new(big.Int).Set(magnitude)
	type piece struct {
		i   int
		rem *big.Int
	}
	pieces := make([]piece, len(cuts)-1)
	allocated := make([]*big.Int, len(pieces))
	for i := range pieces {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		width := new(big.Int).Sub(big.NewInt(cuts[i+1]), big.NewInt(cuts[i]))
		num := new(big.Int).Mul(width, magnitude)
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(num, denominator, rem)
		allocated[i] = q
		remaining.Sub(remaining, q)
		pieces[i] = piece{i, rem}
	}
	if !remaining.IsInt64() || remaining.Sign() < 0 || remaining.Int64() > int64(len(pieces)) {
		return nil, al.Reject(al.Failed)
	}
	sort.SliceStable(pieces, func(i, j int) bool { return pieces[i].rem.Cmp(pieces[j].rem) > 0 })
	for i := int64(0); i < remaining.Int64(); i++ {
		q := allocated[pieces[i].i]
		q.Add(q, big.NewInt(1))
	}
	out := make([]any, 0, len(pieces))
	for i, q := range allocated {
		if amount < 0 {
			q.Neg(q)
		}
		if !q.IsInt64() {
			return nil, al.Reject(al.Failed)
		}
		out = append(out, al.Inputs{"piece": int64(i), "start": cuts[i], "end": cuts[i+1], "amount": q.Int64()})
	}
	return wave11Finish(ctx, out)
}

type wave11Val struct {
	key   string
	value int64
}

func wave11Values(ctx context.Context, raw any) ([]wave11Val, error) {
	rows, e := wave11Rows(raw)
	if e != nil {
		return nil, e
	}
	out := make([]wave11Val, len(rows))
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave11Text(r["key"])
		if e != nil {
			return nil, e
		}
		n, ok := r["value"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = wave11Val{k, n}
	}
	return out, nil
}
func groupRankIntervals(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave11Values(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	groups := map[string][]int{}
	for i, r := range rows {
		groups[r.key] = append(groups[r.key], i)
	}
	out := make([]any, len(rows))
	for _, g := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sort.SliceStable(g, func(i, j int) bool { return rows[g[i]].value < rows[g[j]].value })
		for i := 0; i < len(g); {
			j := i + 1
			for j < len(g) && rows[g[j]].value == rows[g[i]].value {
				j++
			}
			for _, k := range g[i:j] {
				out[k] = al.Inputs{"ordinal": int64(k), "rank_first": int64(i + 1), "rank_last": int64(j), "group_count": int64(len(g))}
			}
			i = j
		}
	}
	return wave11Finish(ctx, out)
}
func groupPairwiseDeltas(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave11Values(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	groups := map[string][]int{}
	pairs := 0
	for i, r := range rows {
		pairs += len(groups[r.key])
		if pairs > wave11Limit {
			return nil, al.Reject(al.Limit)
		}
		groups[r.key] = append(groups[r.key], i)
	}
	out := make([]any, 0, pairs)
	for i, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[r.key]
		j := sort.SearchInts(g, i+1)
		for _, k := range g[j:] {
			d := new(big.Int).Sub(big.NewInt(rows[k].value), big.NewInt(r.value))
			out = append(out, al.Inputs{"earlier": int64(i), "later": int64(k), "delta": d.String()})
		}
	}
	return wave11Finish(ctx, out)
}
func groupCumulativeShares(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave11Values(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	totals := map[string]*big.Int{}
	running := map[string]*big.Int{}
	for _, r := range rows {
		if r.value < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if totals[r.key] == nil {
			totals[r.key] = new(big.Int)
			running[r.key] = new(big.Int)
		}
		totals[r.key].Add(totals[r.key], big.NewInt(r.value))
	}
	out := make([]any, 0, len(rows))
	for i, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, d := running[r.key], totals[r.key]
		n.Add(n, big.NewInt(r.value))
		var share any
		if d.Sign() != 0 {
			share = wave11Ratio(new(big.Rat).SetFrac(n, d))
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "cumulative": n.String(), "group_total": d.String(), "share": share})
	}
	return wave11Finish(ctx, out)
}
func interpolateMissingGroupValues(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave11Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	type id struct {
		key string
		at  int64
	}
	type sample struct {
		id      id
		ordinal int64
		value   any
	}
	all := make([]sample, len(rows))
	known := map[string][]sample{}
	seen := map[id]bool{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave11Text(r["key"])
		if e != nil {
			return nil, e
		}
		at, ok := r["at"].(int64)
		v, present := r["value"]
		_, integer := v.(int64)
		if !ok || !present || v != nil && !integer {
			return nil, al.Reject(al.Invalid)
		}
		x := id{k, at}
		if seen[x] {
			return nil, al.Reject(al.Conflict)
		}
		seen[x] = true
		s := sample{x, int64(i), v}
		all[i] = s
		if v != nil {
			known[k] = append(known[k], s)
		}
	}
	for _, g := range known {
		sort.Slice(g, func(i, j int) bool { return g[i].id.at < g[j].id.at })
	}
	out := make([]any, 0, len(all))
	for _, s := range all {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		state := "unbracketed"
		var value, left, right any
		if s.value != nil {
			state = "observed"
			value = wave11Ratio(new(big.Rat).SetInt64(s.value.(int64)))
		} else {
			g := known[s.id.key]
			i := sort.Search(len(g), func(i int) bool { return g[i].id.at > s.id.at })
			if i > 0 && i < len(g) {
				a, b := g[i-1], g[i]
				state = "interpolated"
				left, right = a.ordinal, b.ordinal
				width := new(big.Int).Sub(big.NewInt(b.id.at), big.NewInt(a.id.at))
				offset := new(big.Int).Sub(big.NewInt(s.id.at), big.NewInt(a.id.at))
				delta := new(big.Int).Sub(big.NewInt(b.value.(int64)), big.NewInt(a.value.(int64)))
				num := new(big.Int).Mul(big.NewInt(a.value.(int64)), width)
				num.Add(num, new(big.Int).Mul(delta, offset))
				value = wave11Ratio(new(big.Rat).SetFrac(num, width))
			}
		}
		out = append(out, al.Inputs{"ordinal": s.ordinal, "state": state, "value": value, "left_ordinal": left, "right_ordinal": right})
	}
	return wave11Finish(ctx, out)
}
