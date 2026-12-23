package std

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave18(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.materialize_experiment_grid_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "cases": al.Array, "variants": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: materializeExperimentGrid},
		{Descriptor: al.Spec{Name: "records.pair_experiment_scores_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "cases": al.Array, "left": al.String, "right": al.String}, Output: al.Records, Effect: al.Pure}, Apply: pairExperimentScores},
		{Descriptor: al.Spec{Name: "records.compare_experiment_win_matrix_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "cases": al.Array, "variants": al.Array, "higher_is_better": al.Bool}, Output: al.Records, Effect: al.Pure}, Apply: compareExperimentWinMatrix},
		{Descriptor: al.Spec{Name: "records.case_regret_vectors_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "cases": al.Array, "variants": al.Array, "higher_is_better": al.Bool}, Output: al.Records, Effect: al.Pure}, Apply: caseRegretVectors},
		{Descriptor: al.Spec{Name: "records.materialize_group_fold_split", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "assignments": al.Records, "group_field": al.String, "holdout_fold": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: materializeGroupFoldSplit},
		{Descriptor: al.Spec{Name: "records.select_stratified_quota_sample", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "quotas": al.Records, "id_field": al.String, "stratum_field": al.String, "namespace": al.String}, Output: al.Records, Effect: al.Pure}, Apply: selectStratifiedQuotaSample},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave18Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave18Names(v any, cap int) ([]string, error) {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]string, 0, len(a))
	seen := map[string]bool{}
	for _, raw := range a {
		s, e := wave12Text(raw)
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

type wave18Cell struct{ c, v string }

func wave18Scores(ctx context.Context, raw any, cs, vs []string) (map[wave18Cell]int64, error) {
	if len(cs)*len(vs) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	cset, vset := map[string]bool{}, map[string]bool{}
	for _, c := range cs {
		cset[c] = true
	}
	for _, v := range vs {
		vset[v] = true
	}
	m := map[wave18Cell]int64{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		c, e := wave12Text(r["case"])
		if e != nil {
			return nil, e
		}
		v, e := wave12Text(r["variant"])
		if e != nil {
			return nil, e
		}
		s, ok := r["score"].(int64)
		if !ok || !cset[c] || !vset[v] {
			return nil, al.Reject(al.Invalid)
		}
		k := wave18Cell{c, v}
		if _, p := m[k]; p {
			return nil, al.Reject(al.Conflict)
		}
		m[k] = s
	}
	return m, nil
}
func wave18Roster(ctx context.Context, in al.Inputs, n int) ([]string, []string, map[wave18Cell]int64, error) {
	if e := wave18Start(ctx, in, n); e != nil {
		return nil, nil, nil, e
	}
	cs, e := wave18Names(in["cases"], 4096)
	if e != nil {
		return nil, nil, nil, e
	}
	vs, e := wave18Names(in["variants"], 32)
	if e != nil {
		return nil, nil, nil, e
	}
	m, e := wave18Scores(ctx, in["rows"], cs, vs)
	return cs, vs, m, e
}
func materializeExperimentGrid(ctx context.Context, in al.Inputs) (any, error) {
	cs, vs, m, e := wave18Roster(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(cs)*len(vs))
	for _, c := range cs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, v := range vs {
			s, p := m[wave18Cell{c, v}]
			var score any
			if p {
				score = s
			}
			out = append(out, al.Inputs{"case": c, "variant": v, "present": p, "score": score})
		}
	}
	return wave12Finish(ctx, out)
}
func pairExperimentScores(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave18Start(ctx, in, 4); e != nil {
		return nil, e
	}
	cs, e := wave18Names(in["cases"], 4096)
	if e != nil {
		return nil, e
	}
	a, e := wave12Text(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave12Text(in["right"])
	if e != nil {
		return nil, e
	}
	if a == b {
		return nil, al.Reject(al.Invalid)
	}
	m, e := wave18Scores(ctx, in["rows"], cs, []string{a, b})
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(cs))
	for _, c := range cs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, p := m[wave18Cell{c, a}]
		r, q := m[wave18Cell{c, b}]
		if !p || !q {
			return nil, al.Reject(al.Conflict)
		}
		out = append(out, al.Inputs{"case": c, "left": l, "right": r})
	}
	return wave12Finish(ctx, out)
}
func compareExperimentWinMatrix(ctx context.Context, in al.Inputs) (any, error) {
	cs, vs, m, e := wave18Roster(ctx, in, 4)
	if e != nil {
		return nil, e
	}
	higher, ok := in["higher_is_better"].(bool)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	for i, a := range vs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, b := range vs[i+1:] {
			wins, ties, losses, missing := int64(0), int64(0), int64(0), int64(0)
			for _, c := range cs {
				x, p := m[wave18Cell{c, a}]
				y, q := m[wave18Cell{c, b}]
				if !p || !q {
					missing++
				} else if x == y {
					ties++
				} else if (x > y) == higher {
					wins++
				} else {
					losses++
				}
			}
			out = append(out, al.Inputs{"left_variant": a, "right_variant": b, "wins": wins, "ties": ties, "losses": losses, "missing": missing})
		}
	}
	return wave12Finish(ctx, out)
}
func caseRegretVectors(ctx context.Context, in al.Inputs) (any, error) {
	cs, vs, m, e := wave18Roster(ctx, in, 4)
	if e != nil {
		return nil, e
	}
	higher, ok := in["higher_is_better"].(bool)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	for _, c := range cs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var best int64
		found := false
		for _, v := range vs {
			s, p := m[wave18Cell{c, v}]
			if p && (!found || (higher && s > best) || (!higher && s < best)) {
				best = s
				found = true
			}
		}
		for _, v := range vs {
			s, p := m[wave18Cell{c, v}]
			var score, baseline, regret any
			if found {
				baseline = best
			}
			if p {
				score = s
				regret = new(big.Int).Abs(new(big.Int).Sub(big.NewInt(best), big.NewInt(s))).String()
			}
			out = append(out, al.Inputs{"case": c, "variant": v, "score": score, "best": baseline, "regret": regret})
		}
	}
	return wave12Finish(ctx, out)
}
func materializeGroupFoldSplit(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave18Start(ctx, in, 4); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	assign, e := wave12Rows(in["assignments"])
	if e != nil {
		return nil, e
	}
	field, e := wave12Text(in["group_field"])
	if e != nil {
		return nil, e
	}
	target, ok := in["holdout_fold"].(int64)
	if !ok || target < 0 || target > 127 {
		return nil, al.Reject(al.Invalid)
	}
	m := map[string]int64{}
	for _, raw := range assign {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		g, e := wave12Text(r["group"])
		if e != nil {
			return nil, e
		}
		f, ok := r["fold"].(int64)
		if !ok || f < 0 || f > 127 {
			return nil, al.Reject(al.Invalid)
		}
		if _, p := m[g]; p {
			return nil, al.Reject(al.Conflict)
		}
		m[g] = f
	}
	train, holdout := make([]any, 0), make([]any, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		g, e := wave12Text(r[field])
		if e != nil {
			return nil, e
		}
		f, ok := m[g]
		if !ok {
			return nil, al.Reject(al.Conflict)
		}
		x := al.Inputs{"ordinal": int64(i), "row": r}
		if f == target {
			holdout = append(holdout, x)
		} else {
			train = append(train, x)
		}
	}
	return wave12Finish(ctx, al.Inputs{"train": train, "holdout": holdout})
}
func wave18Hash(namespace, stratum, id string) [32]byte {
	h := sha256.New()
	h.Write([]byte("atomloom:stratified-quota:v1\x00"))
	var size [8]byte
	for _, s := range []string{namespace, stratum, id} {
		binary.BigEndian.PutUint64(size[:], uint64(len(s)))
		h.Write(size[:])
		h.Write([]byte(s))
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}
func selectStratifiedQuotaSample(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave18Start(ctx, in, 5); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	quotas, e := wave12Rows(in["quotas"])
	if e != nil {
		return nil, e
	}
	idField, e := wave12Text(in["id_field"])
	if e != nil {
		return nil, e
	}
	sf, e := wave12Text(in["stratum_field"])
	if e != nil {
		return nil, e
	}
	namespace, e := wave12Text(in["namespace"])
	if e != nil {
		return nil, e
	}
	order := make([]string, 0, len(quotas))
	q := map[string]int{}
	total := 0
	for _, raw := range quotas {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := wave12Text(r["stratum"])
		if e != nil {
			return nil, e
		}
		n, ok := r["count"].(int64)
		if !ok || n < 0 || n > 4096 {
			return nil, al.Reject(al.Invalid)
		}
		if _, p := q[s]; p {
			return nil, al.Reject(al.Conflict)
		}
		total += int(n)
		if total > 4096 {
			return nil, al.Reject(al.Limit)
		}
		order = append(order, s)
		q[s] = int(n)
	}
	type item struct {
		id      string
		ordinal int
		hash    [32]byte
	}
	groups := map[string][]item{}
	ids := map[string]bool{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		id, e := wave12Text(r[idField])
		if e != nil {
			return nil, e
		}
		s, e := wave12Text(r[sf])
		if e != nil {
			return nil, e
		}
		if _, ok := q[s]; !ok {
			return nil, al.Reject(al.Invalid)
		}
		if ids[id] {
			return nil, al.Reject(al.Conflict)
		}
		ids[id] = true
		groups[s] = append(groups[s], item{id, i, wave18Hash(namespace, s, id)})
	}
	out := make([]any, 0, total)
	for _, s := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		items := groups[s]
		if len(items) < q[s] {
			return nil, al.Reject(al.Conflict)
		}
		sort.Slice(items, func(i, j int) bool {
			c := bytes.Compare(items[i].hash[:], items[j].hash[:])
			if c != 0 {
				return c < 0
			}
			return items[i].id < items[j].id
		})
		for _, v := range items[:q[s]] {
			out = append(out, al.Inputs{"ordinal": int64(v.ordinal), "row": rows[v.ordinal]})
		}
	}
	return wave12Finish(ctx, out)
}
