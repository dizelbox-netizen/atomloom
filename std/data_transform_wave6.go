package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const wave6Limit = 4096
const wave6Wire = 1 << 20

func registerDataTransformWave6(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.materialize_ordinal_alignment", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: materializeOrdinalAlignment},
		{Descriptor: al.Spec{Name: "records.factor_common_fields", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: factorCommonFields},
		{Descriptor: al.Spec{Name: "records.top_per_group_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "score_field": al.String, "limit": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: topPerGroup},
		{Descriptor: al.Spec{Name: "records.interleave_batches", Version: "1.0.0", Inputs: al.Ports{"batches": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: interleaveBatches},
		{Descriptor: al.Spec{Name: "records.merge_sorted_runs_int", Version: "1.0.0", Inputs: al.Ports{"runs": al.Array, "field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: mergeSortedRuns},
		{Descriptor: al.Spec{Name: "records.nest_children_by_key", Version: "1.0.0", Inputs: al.Ports{"parents": al.Records, "children": al.Records, "parent_key": al.String, "child_key": al.String}, Output: al.Object, Effect: al.Pure}, Apply: nestChildrenByKey},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave6Text(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave6Cap(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > wave6Wire {
		return al.Reject(al.Limit)
	}
	return nil
}
func wave6Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := wave6Cap(v); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave6Records(v any) ([]any, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave6Limit {
		return nil, al.Reject(al.Limit)
	}
	for _, r := range rows {
		if _, ok := r.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return rows, nil
}
func materializeOrdinalAlignment(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	a, e := wave6Records(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave6Records(in["right"])
	if e != nil {
		return nil, e
	}
	pairs, e := wave6Records(in["pairs"])
	if e != nil {
		return nil, e
	}
	if e := wave6Cap([]any{a, b, pairs}); e != nil {
		return nil, e
	}
	la, lb := make([]bool, len(a)), make([]bool, len(b))
	na, nb := 0, 0
	out := make([]any, 0, len(pairs))
	for _, raw := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := raw.(al.Inputs)
		if len(p) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		l, lok := p["left_ordinal"]
		r, rok := p["right_ordinal"]
		if !lok || !rok || l == nil && r == nil {
			return nil, al.Reject(al.Invalid)
		}
		var lv, rv any
		if l != nil {
			i, ok := l.(int64)
			if !ok || i < 0 || i >= int64(len(a)) {
				return nil, al.Reject(al.Invalid)
			}
			if la[i] {
				return nil, al.Reject(al.Conflict)
			}
			la[i] = true
			na++
			lv = a[i]
		}
		if r != nil {
			i, ok := r.(int64)
			if !ok || i < 0 || i >= int64(len(b)) {
				return nil, al.Reject(al.Invalid)
			}
			if lb[i] {
				return nil, al.Reject(al.Conflict)
			}
			lb[i] = true
			nb++
			rv = b[i]
		}
		out = append(out, al.Inputs{"left_ordinal": l, "right_ordinal": r, "left": lv, "right": rv})
	}
	if na != len(a) || nb != len(b) {
		return nil, al.Reject(al.Invalid)
	}
	return wave6Finish(ctx, out)
}
func factorCommonFields(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave6Records(in["rows"])
	if e != nil {
		return nil, e
	}
	if e := wave6Cap(rows); e != nil {
		return nil, e
	}
	shared := al.Inputs{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		if len(row) > 128 {
			return nil, al.Reject(al.Limit)
		}
		if i == 0 {
			for k, v := range row {
				shared[k] = v
			}
			continue
		}
		for k, v := range shared {
			w, ok := row[k]
			if !ok || !reflect.DeepEqual(v, w) {
				delete(shared, k)
			}
		}
	}
	residual := make([]any, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := al.Inputs{}
		for k, v := range raw.(al.Inputs) {
			if _, ok := shared[k]; !ok {
				row[k] = v
			}
		}
		residual = append(residual, row)
	}
	return wave6Finish(ctx, al.Inputs{"shared": shared, "residual": residual})
}
func topPerGroup(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave6Records(in["rows"])
	if e != nil {
		return nil, e
	}
	if e := wave6Cap(rows); e != nil {
		return nil, e
	}
	gf, e := wave6Text(in["group_field"])
	if e != nil {
		return nil, e
	}
	sf, e := wave6Text(in["score_field"])
	if e != nil {
		return nil, e
	}
	limit, ok := in["limit"].(int64)
	if !ok || limit < 1 || limit > wave6Limit || gf == sf {
		return nil, al.Reject(al.Invalid)
	}
	type item struct {
		ordinal, score int64
		row            al.Inputs
	}
	groups := map[string][]item{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		g, e := wave6Text(r[gf])
		if e != nil {
			return nil, e
		}
		score, ok := r[sf].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		groups[g] = append(groups[g], item{int64(i), score, r})
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]any, 0, len(rows))
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		items := groups[k]
		sort.SliceStable(items, func(i, j int) bool { return items[i].score > items[j].score })
		for i, x := range items[:min(len(items), int(limit))] {
			out = append(out, al.Inputs{"group": k, "rank": int64(i + 1), "ordinal": x.ordinal, "row": x.row})
		}
	}
	return wave6Finish(ctx, out)
}
func interleaveBatches(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	batches, e := wave6Records(in["batches"])
	if e != nil {
		return nil, e
	}
	if len(batches) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if e := wave6Cap(batches); e != nil {
		return nil, e
	}
	type batch struct {
		source string
		rows   []any
	}
	all := make([]batch, 0, len(batches))
	used := map[string]bool{}
	total := 0
	for _, raw := range batches {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := wave6Text(r["source"])
		if e != nil {
			return nil, e
		}
		if used[s] {
			return nil, al.Reject(al.Conflict)
		}
		used[s] = true
		rows, e := wave6Records(r["rows"])
		if e != nil {
			return nil, e
		}
		total += len(rows)
		if total > wave6Limit {
			return nil, al.Reject(al.Limit)
		}
		all = append(all, batch{s, rows})
	}
	out := make([]any, 0, total)
	for j := 0; len(out) < total; j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, b := range all {
			if j < len(b.rows) {
				out = append(out, al.Inputs{"source": b.source, "ordinal": int64(j), "row": b.rows[j]})
			}
		}
	}
	return wave6Finish(ctx, out)
}
func mergeSortedRuns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	raw, ok := in["runs"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if e := wave6Cap(raw); e != nil {
		return nil, e
	}
	field, e := wave6Text(in["field"])
	if e != nil {
		return nil, e
	}
	type item struct {
		score int64
		row   al.Inputs
	}
	runs := make([][]item, len(raw))
	total := 0
	for i, r := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		rows, e := wave6Records(r)
		if e != nil {
			return nil, e
		}
		total += len(rows)
		if total > wave6Limit {
			return nil, al.Reject(al.Limit)
		}
		for _, v := range rows {
			row := v.(al.Inputs)
			score, ok := row[field].(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			run := runs[i]
			if len(run) > 0 && score < run[len(run)-1].score {
				return nil, al.Reject(al.Invalid)
			}
			runs[i] = append(run, item{score, row})
		}
	}
	pos := make([]int, len(runs))
	out := make([]any, 0, total)
	for len(out) < total {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := -1
		for i, r := range runs {
			if pos[i] < len(r) && (best < 0 || r[pos[i]].score < runs[best][pos[best]].score) {
				best = i
			}
		}
		j := pos[best]
		out = append(out, al.Inputs{"run_ordinal": int64(best), "row_ordinal": int64(j), "row": runs[best][j].row})
		pos[best]++
	}
	return wave6Finish(ctx, out)
}
func nestChildrenByKey(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	parents, e := wave6Records(in["parents"])
	if e != nil {
		return nil, e
	}
	children, e := wave6Records(in["children"])
	if e != nil {
		return nil, e
	}
	if e := wave6Cap([]any{parents, children}); e != nil {
		return nil, e
	}
	pk, e := wave6Text(in["parent_key"])
	if e != nil {
		return nil, e
	}
	ck, e := wave6Text(in["child_key"])
	if e != nil {
		return nil, e
	}
	indices := map[string]int{}
	groups := make([][]any, len(parents))
	for i, raw := range parents {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, e := wave6Text(raw.(al.Inputs)[pk])
		if e != nil {
			return nil, e
		}
		if _, dup := indices[k]; dup {
			return nil, al.Reject(al.Conflict)
		}
		indices[k] = i
		groups[i] = make([]any, 0)
	}
	orphans := make([]any, 0)
	for i, raw := range children {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, e := wave6Text(raw.(al.Inputs)[ck])
		if e != nil {
			return nil, e
		}
		child := al.Inputs{"ordinal": int64(i), "row": raw}
		if p, ok := indices[k]; ok {
			groups[p] = append(groups[p], child)
		} else {
			orphans = append(orphans, child)
		}
	}
	out := make([]any, 0, len(parents))
	for i, p := range parents {
		out = append(out, al.Inputs{"ordinal": int64(i), "row": p, "children": groups[i]})
	}
	return wave6Finish(ctx, al.Inputs{"parents": out, "orphans": orphans})
}
