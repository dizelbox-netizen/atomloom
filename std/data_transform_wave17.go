package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerDataTransformWave17(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.resolve_weighted_scalar_votes", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "weights": al.Records, "min_weight": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: resolveWeightedScalarVotes},
		{Descriptor: al.Spec{Name: "records.source_overlap_matrix", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "sources": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: sourceOverlapMatrix},
		{Descriptor: al.Spec{Name: "records.match_weighted_field_evidence", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "fields": al.Records, "min_weight": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: matchWeightedFieldEvidence},
		{Descriptor: al.Spec{Name: "records.match_mutual_best_pairs_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: matchMutualBestPairs},
		{Descriptor: al.Spec{Name: "records.group_field_presence_patterns", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: groupFieldPresencePatterns},
		{Descriptor: al.Spec{Name: "records.keyed_numeric_change_vectors_int", Version: "1.0.0", Inputs: al.Ports{"before": al.Records, "after": al.Records, "key_field": al.String, "fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: keyedNumericChangeVectors},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave17Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave17Scalar(v any) (string, error) {
	switch v.(type) {
	case nil, bool, int64, string:
	default:
		return "", al.Reject(al.Invalid)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > 4096 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func wave17Names(raw any, cap int) ([]string, error) {
	a, ok := raw.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]string, 0, len(a))
	seen := map[string]bool{}
	for _, v := range a {
		s, e := wave12Text(v)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}
func wave17Weights(raw any, field string, cap int) ([]string, map[string]int64, int64, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, nil, 0, e
	}
	if len(rows) == 0 {
		return nil, nil, 0, al.Reject(al.Invalid)
	}
	if len(rows) > cap {
		return nil, nil, 0, al.Reject(al.Limit)
	}
	names := make([]string, 0, len(rows))
	m := map[string]int64{}
	total := int64(0)
	for _, raw := range rows {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, nil, 0, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r[field])
		if e != nil {
			return nil, nil, 0, e
		}
		w, ok := r["weight"].(int64)
		if !ok || w < 1 || w > 1000000 {
			return nil, nil, 0, al.Reject(al.Invalid)
		}
		if _, p := m[k]; p {
			return nil, nil, 0, al.Reject(al.Conflict)
		}
		names = append(names, k)
		m[k] = w
		total += w
	}
	return names, m, total, nil
}
func resolveWeightedScalarVotes(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave17Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	_, weights, total, e := wave17Weights(in["weights"], "source", 32)
	if e != nil {
		return nil, e
	}
	threshold, ok := in["min_weight"].(int64)
	if !ok || threshold < 1 || threshold > total {
		return nil, al.Reject(al.Invalid)
	}
	type group struct {
		sources map[string]bool
		weights map[string]int64
		values  map[string]any
		seen    int64
	}
	groups := map[string]*group{}
	order := make([]string, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		s, e := wave12Text(r["source"])
		if e != nil {
			return nil, e
		}
		w, ok := weights[s]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v, ok := r["value"]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		wire, e := wave17Scalar(v)
		if e != nil {
			return nil, e
		}
		g := groups[k]
		if g == nil {
			g = &group{map[string]bool{}, map[string]int64{}, map[string]any{}, 0}
			groups[k] = g
			order = append(order, k)
		}
		if g.sources[s] {
			return nil, al.Reject(al.Conflict)
		}
		g.sources[s] = true
		g.weights[wire] += w
		g.values[wire] = v
		g.seen += w
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[k]
		best := int64(0)
		tie := false
		winner := ""
		for v, w := range g.weights {
			if w > best {
				best = w
				winner = v
				tie = false
			} else if w == best {
				tie = true
			}
		}
		resolved := !tie && best >= threshold
		var value any
		if resolved {
			value = g.values[winner]
		}
		out = append(out, al.Inputs{"key": k, "resolved": resolved, "value": value, "best_weight": best, "observed_weight": g.seen, "tied": tie})
	}
	return wave12Finish(ctx, out)
}
func sourceOverlapMatrix(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave17Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	sources, e := wave17Names(in["sources"], 32)
	if e != nil {
		return nil, e
	}
	sets := map[string]map[string]bool{}
	for _, s := range sources {
		sets[s] = map[string]bool{}
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		s, e := wave12Text(r["source"])
		if e != nil {
			return nil, e
		}
		m, ok := sets[s]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if m[k] {
			return nil, al.Reject(al.Conflict)
		}
		m[k] = true
	}
	out := make([]any, 0)
	for i, s := range sources {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, t := range sources[i+1:] {
			a, b := sets[s], sets[t]
			n := 0
			for k := range a {
				if b[k] {
					n++
				}
			}
			out = append(out, al.Inputs{"left_source": s, "right_source": t, "left_count": int64(len(a)), "right_count": int64(len(b)), "intersection": int64(n), "union": int64(len(a) + len(b) - n)})
		}
	}
	return wave12Finish(ctx, out)
}
func matchWeightedFieldEvidence(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave17Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := wave12Rows(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave12Rows(in["right"])
	if e != nil {
		return nil, e
	}
	fields, weights, total, e := wave17Weights(in["fields"], "field", 16)
	if e != nil {
		return nil, e
	}
	threshold, ok := in["min_weight"].(int64)
	if !ok || threshold < 1 || threshold > total {
		return nil, al.Reject(al.Invalid)
	}
	if int64(len(a))*int64(len(b))*int64(len(fields)) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	type cell struct {
		p    bool
		wire string
	}
	parse := func(rows []any) ([][]cell, error) {
		out := make([][]cell, len(rows))
		for i, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r := raw.(al.Inputs)
			out[i] = make([]cell, len(fields))
			for j, f := range fields {
				v, p := r[f]
				if !p {
					continue
				}
				s, e := wave17Scalar(v)
				if e != nil {
					return nil, e
				}
				out[i][j] = cell{true, s}
			}
		}
		return out, nil
	}
	l, e := parse(a)
	if e != nil {
		return nil, e
	}
	r, e := parse(b)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	for i, x := range l {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, y := range r {
			matched, comparable := int64(0), int64(0)
			matchedFields := make([]any, 0)
			for n, f := range fields {
				if x[n].p && y[n].p {
					comparable += weights[f]
					if x[n].wire == y[n].wire {
						matched += weights[f]
						matchedFields = append(matchedFields, f)
					}
				}
			}
			if matched >= threshold {
				if len(out) == 4096 {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"left_ordinal": int64(i), "right_ordinal": int64(j), "matched_weight": matched, "comparable_weight": comparable, "matched_fields": matchedFields})
			}
		}
	}
	return wave12Finish(ctx, out)
}
func matchMutualBestPairs(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave17Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["pairs"])
	if e != nil {
		return nil, e
	}
	type pair struct{ l, r int64 }
	type choice struct {
		score int64
		i     int
		tie   bool
	}
	seen := map[pair]bool{}
	left, right := map[int64]choice{}, map[int64]choice{}
	keys := make([]pair, len(rows))
	update := func(m map[int64]choice, k, score int64, i int) {
		old, ok := m[k]
		if !ok || score > old.score {
			m[k] = choice{score, i, false}
		} else if score == old.score {
			old.tie = true
			m[k] = old
		}
	}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		l, p := r["left_ordinal"].(int64)
		rr, q := r["right_ordinal"].(int64)
		score, z := r["score"].(int64)
		if !p || !q || !z || l < 0 || rr < 0 {
			return nil, al.Reject(al.Invalid)
		}
		k := pair{l, rr}
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		keys[i] = k
		update(left, l, score, i)
		update(right, rr, score, i)
	}
	out := make([]any, 0)
	for i, k := range keys {
		a, b := left[k.l], right[k.r]
		if !a.tie && !b.tie && a.i == i && b.i == i {
			out = append(out, al.Inputs{"pair_ordinal": int64(i), "left_ordinal": k.l, "right_ordinal": k.r, "score": a.score})
		}
	}
	return wave12Finish(ctx, out)
}
func groupFieldPresencePatterns(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave17Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	g, e := wave12Text(in["group_field"])
	if e != nil {
		return nil, e
	}
	fields, e := wave17Names(in["fields"], 16)
	if e != nil {
		return nil, e
	}
	type key struct{ g, p string }
	seen := map[key]int{}
	out := make([]any, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		group, e := wave12Text(r[g])
		if e != nil {
			return nil, e
		}
		pattern := make([]byte, len(fields))
		for i, f := range fields {
			v, p := r[f]
			if !p {
				pattern[i] = 'M'
			} else if v == nil {
				pattern[i] = 'N'
			} else {
				pattern[i] = 'V'
			}
		}
		k := key{group, string(pattern)}
		i, p := seen[k]
		if !p {
			seen[k] = len(out)
			out = append(out, al.Inputs{"key": group, "pattern": k.p, "count": int64(1)})
		} else {
			m := out[i].(al.Inputs)
			m["count"] = m["count"].(int64) + 1
		}
	}
	return wave12Finish(ctx, out)
}
func keyedNumericChangeVectors(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave17Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := wave12Rows(in["before"])
	if e != nil {
		return nil, e
	}
	b, e := wave12Rows(in["after"])
	if e != nil {
		return nil, e
	}
	key, e := wave12Text(in["key_field"])
	if e != nil {
		return nil, e
	}
	fields, e := wave17Names(in["fields"], 16)
	if e != nil {
		return nil, e
	}
	if len(a)*len(fields) > 32768 || len(b)*len(fields) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	index := func(rows []any) (map[string]al.Inputs, error) {
		m := map[string]al.Inputs{}
		for _, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r := raw.(al.Inputs)
			k, e := wave12Text(r[key])
			if e != nil {
				return nil, e
			}
			if _, p := m[k]; p {
				return nil, al.Reject(al.Conflict)
			}
			for _, f := range fields {
				if _, ok := r[f].(int64); !ok {
					return nil, al.Reject(al.Invalid)
				}
			}
			m[k] = r
		}
		return m, nil
	}
	x, e := index(a)
	if e != nil {
		return nil, e
	}
	y, e := index(b)
	if e != nil {
		return nil, e
	}
	if len(x) != len(y) {
		return nil, al.Reject(al.Conflict)
	}
	out := make([]any, 0, len(a))
	for _, raw := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k := r[key].(string)
		s, ok := y[k]
		if !ok {
			return nil, al.Reject(al.Conflict)
		}
		changes := make([]any, 0, len(fields))
		for _, f := range fields {
			old, n := r[f].(int64), s[f].(int64)
			d := new(big.Int).Sub(big.NewInt(n), big.NewInt(old))
			changes = append(changes, al.Inputs{"field": f, "before": old, "after": n, "delta": d.String()})
		}
		out = append(out, al.Inputs{"key": k, "changes": changes})
	}
	return wave12Finish(ctx, out)
}
