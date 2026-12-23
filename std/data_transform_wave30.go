package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave30(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.enumerate_frequent_itemsets_int", Version: "1.0.0", Inputs: al.Ports{"transactions": al.Records, "max_size": al.Int, "min_support": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: enumerateFrequentItemsets},
		{Descriptor: al.Spec{Name: "records.evaluate_itemset_association_rules_int", Version: "1.0.0", Inputs: al.Ports{"transactions": al.Records, "rules": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: evaluateItemsetAssociationRules},
		{Descriptor: al.Spec{Name: "records.build_itemset_inclusion_edges", Version: "1.0.0", Inputs: al.Ports{"sets": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: buildItemsetInclusionEdges},
		{Descriptor: al.Spec{Name: "records.select_diverse_itemset_coverage_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "weights": al.Records, "limit": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: selectDiverseItemsetCoverage},
		{Descriptor: al.Spec{Name: "records.compute_itemset_closures", Version: "1.0.0", Inputs: al.Ports{"transactions": al.Records, "queries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: computeItemsetClosures},
		{Descriptor: al.Spec{Name: "records.compare_itemset_support_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "queries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: compareItemsetSupport},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave30Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

type wave30Set struct {
	items   []string
	members map[string]bool
}

func wave30ReadSet(raw any, cap int, nonempty bool) (wave30Set, error) {
	a, ok := raw.([]any)
	if !ok || nonempty && len(a) == 0 {
		return wave30Set{}, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return wave30Set{}, al.Reject(al.Limit)
	}
	s := wave30Set{make([]string, 0, len(a)), map[string]bool{}}
	for _, raw := range a {
		x, e := wave12Text(raw)
		if e != nil {
			return wave30Set{}, e
		}
		if s.members[x] {
			return wave30Set{}, al.Reject(al.Conflict)
		}
		s.members[x] = true
		s.items = append(s.items, x)
	}
	sort.Strings(s.items)
	return s, nil
}
func wave30Transactions(ctx context.Context, raw any) ([]wave30Set, int, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, 0, e
	}
	out := make([]wave30Set, 0, len(rows))
	refs := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, 0, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 1 {
			return nil, 0, al.Reject(al.Invalid)
		}
		s, e := wave30ReadSet(r["items"], 64, false)
		if e != nil {
			return nil, 0, e
		}
		refs += len(s.items)
		if refs > 32768 {
			return nil, 0, al.Reject(al.Limit)
		}
		out = append(out, s)
	}
	return out, refs, nil
}
func wave30Contains(s wave30Set, q []string) bool {
	for _, x := range q {
		if !s.members[x] {
			return false
		}
	}
	return true
}
func wave30Values(xs []string) []any {
	a := make([]any, len(xs))
	for i, x := range xs {
		a[i] = x
	}
	return a
}
func wave30Key(xs []string) string { b, _ := json.Marshal(xs); return string(b) }
func enumerateFrequentItemsets(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave30Start(ctx, in, 3); e != nil {
		return nil, e
	}
	ts, _, e := wave30Transactions(ctx, in["transactions"])
	if e != nil {
		return nil, e
	}
	size, p := in["max_size"].(int64)
	support, q := in["min_support"].(int64)
	if !p || !q || size < 1 || size > 3 || support < 1 {
		return nil, al.Reject(al.Invalid)
	}
	type item struct {
		values []string
		count  int64
	}
	m := map[string]*item{}
	work := 0
	for _, t := range ts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var gen func(int, []string) error
		gen = func(start int, path []string) error {
			for j := start; j < len(t.items); j++ {
				if ctx.Err() != nil {
					return al.Reject(al.Canceled)
				}
				work++
				if work > 1<<20 {
					return al.Reject(al.Limit)
				}
				next := append(append([]string{}, path...), t.items[j])
				k := wave30Key(next)
				g := m[k]
				if g == nil {
					if len(m) == 32768 {
						return al.Reject(al.Limit)
					}
					g = &item{values: next}
					m[k] = g
				}
				g.count++
				if int64(len(next)) < size {
					if e := gen(j+1, next); e != nil {
						return e
					}
				}
			}
			return nil
		}
		if e := gen(0, nil); e != nil {
			return nil, e
		}
	}
	found := make([]*item, 0)
	for _, v := range m {
		if v.count >= support {
			if len(found) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			found = append(found, v)
		}
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i].values, found[j].values
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		for k := range a {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return false
	})
	out := make([]any, 0, len(found))
	for _, v := range found {
		out = append(out, al.Inputs{"items": wave30Values(v.values), "support": v.count})
	}
	return wave12Finish(ctx, out)
}
func wave30Ratio(num, den int64) any {
	if den == 0 {
		return nil
	}
	r := new(big.Rat).SetFrac(big.NewInt(num), big.NewInt(den))
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
}
func evaluateItemsetAssociationRules(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave30Start(ctx, in, 2); e != nil {
		return nil, e
	}
	ts, _, e := wave30Transactions(ctx, in["transactions"])
	if e != nil {
		return nil, e
	}
	if len(ts) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	rules, e := wave12Rows(in["rules"])
	if e != nil {
		return nil, e
	}
	if len(rules) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rules))
	seen := map[[2]string]bool{}
	work := 0
	total := int64(len(ts))
	for i, raw := range rules {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := wave30ReadSet(r["antecedent"], 16, true)
		if e != nil {
			return nil, e
		}
		b, e := wave30ReadSet(r["consequent"], 16, true)
		if e != nil {
			return nil, e
		}
		for _, x := range a.items {
			if b.members[x] {
				return nil, al.Reject(al.Invalid)
			}
		}
		k := [2]string{wave30Key(a.items), wave30Key(b.items)}
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		work += len(ts) * (len(a.items) + len(b.items))
		if work > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		ac, bc, joint := int64(0), int64(0), int64(0)
		for _, t := range ts {
			p, q := wave30Contains(t, a.items), wave30Contains(t, b.items)
			if p {
				ac++
			}
			if q {
				bc++
			}
			if p && q {
				joint++
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "antecedent_count": ac, "consequent_count": bc, "joint_count": joint, "total": total, "support": wave30Ratio(joint, total), "confidence": wave30Ratio(joint, ac), "lift": wave30Ratio(joint*total, ac*bc)})
	}
	return wave12Finish(ctx, out)
}
func buildItemsetInclusionEdges(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave30Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["sets"])
	if e != nil {
		return nil, e
	}
	if len(rows) > 64 {
		return nil, al.Reject(al.Limit)
	}
	names := make([]string, 0, len(rows))
	sets := make([]wave30Set, 0, len(rows))
	seenNames, seenSets := map[string]bool{}, map[string]bool{}
	for _, raw := range rows {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		n, e := wave12Text(r["name"])
		if e != nil {
			return nil, e
		}
		s, e := wave30ReadSet(r["items"], 64, false)
		if e != nil {
			return nil, e
		}
		k := wave30Key(s.items)
		if seenNames[n] || seenSets[k] {
			return nil, al.Reject(al.Conflict)
		}
		seenNames[n], seenSets[k] = true, true
		names = append(names, n)
		sets = append(sets, s)
	}
	relation := make([][]bool, len(sets))
	for i, a := range sets {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		relation[i] = make([]bool, len(sets))
		for j, b := range sets {
			relation[i][j] = len(a.items) < len(b.items) && wave30Contains(b, a.items)
		}
	}
	out := make([]any, 0)
	for i, a := range relation {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, p := range a {
			if !p {
				continue
			}
			direct := true
			for k := range relation {
				if relation[i][k] && relation[k][j] {
					direct = false
					break
				}
			}
			if direct {
				out = append(out, al.Inputs{"subset": names[i], "superset": names[j], "subset_ordinal": int64(i), "superset_ordinal": int64(j)})
			}
		}
	}
	return wave12Finish(ctx, out)
}
func selectDiverseItemsetCoverage(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave30Start(ctx, in, 3); e != nil {
		return nil, e
	}
	sets, refs, e := wave30Transactions(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["weights"])
	if e != nil {
		return nil, e
	}
	limit, ok := in["limit"].(int64)
	if !ok || limit < 1 || limit > 128 {
		return nil, al.Reject(al.Invalid)
	}
	if int64(refs)*limit > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	weights := map[string]int64{}
	for _, raw := range rows {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		item, e := wave12Text(r["item"])
		if e != nil {
			return nil, e
		}
		w, p := r["weight"].(int64)
		if !p || w < 1 {
			return nil, al.Reject(al.Invalid)
		}
		if _, p := weights[item]; p {
			return nil, al.Reject(al.Conflict)
		}
		weights[item] = w
	}
	for _, s := range sets {
		for _, x := range s.items {
			if _, p := weights[x]; !p {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	covered := map[string]bool{}
	selected := map[int]bool{}
	out := make([]any, 0)
	for step := int64(0); step < limit; step++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := -1
		gain := new(big.Int)
		for i, s := range sets {
			if selected[i] {
				continue
			}
			g := new(big.Int)
			for _, x := range s.items {
				if !covered[x] {
					g.Add(g, big.NewInt(weights[x]))
				}
			}
			if g.Cmp(gain) > 0 {
				best = i
				gain = g
			}
		}
		if best < 0 {
			break
		}
		newItems := make([]any, 0)
		for _, x := range sets[best].items {
			if !covered[x] {
				covered[x] = true
				newItems = append(newItems, x)
			}
		}
		selected[best] = true
		out = append(out, al.Inputs{"ordinal": int64(best), "marginal_weight": gain.String(), "new_items": newItems, "covered_count": int64(len(covered))})
	}
	return wave12Finish(ctx, out)
}
func wave30Queries(raw any) ([]wave30Set, error) {
	a, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]wave30Set, 0, len(a))
	seen := map[string]bool{}
	for _, raw := range a {
		s, e := wave30ReadSet(raw, 16, false)
		if e != nil {
			return nil, e
		}
		k := wave30Key(s.items)
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		out = append(out, s)
	}
	return out, nil
}
func computeItemsetClosures(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave30Start(ctx, in, 2); e != nil {
		return nil, e
	}
	ts, refs, e := wave30Transactions(ctx, in["transactions"])
	if e != nil {
		return nil, e
	}
	qs, e := wave30Queries(in["queries"])
	if e != nil {
		return nil, e
	}
	if len(qs)*(refs+len(ts)*16) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(qs))
	for i, q := range qs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var closure []string
		count := int64(0)
		for _, t := range ts {
			if !wave30Contains(t, q.items) {
				continue
			}
			if count == 0 {
				closure = append([]string{}, t.items...)
			} else {
				keep := closure[:0]
				for _, x := range closure {
					if t.members[x] {
						keep = append(keep, x)
					}
				}
				closure = keep
			}
			count++
		}
		var value any
		if count > 0 {
			value = wave30Values(closure)
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "support": count, "closure": value})
	}
	return wave12Finish(ctx, out)
}
func compareItemsetSupport(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave30Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, _, e := wave30Transactions(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, _, e := wave30Transactions(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if len(a) == 0 || len(b) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	qs, e := wave30Queries(in["queries"])
	if e != nil {
		return nil, e
	}
	if len(qs)*(len(a)+len(b))*16 > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(qs))
	for i, q := range qs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, r := int64(0), int64(0)
		for _, s := range a {
			if wave30Contains(s, q.items) {
				l++
			}
		}
		for _, s := range b {
			if wave30Contains(s, q.items) {
				r++
			}
		}
		ln, rn := int64(len(a)), int64(len(b))
		out = append(out, al.Inputs{"ordinal": int64(i), "left_count": l, "right_count": r, "left_total": ln, "right_total": rn, "difference": wave30Ratio(r*ln-l*rn, ln*rn)})
	}
	return wave12Finish(ctx, out)
}
