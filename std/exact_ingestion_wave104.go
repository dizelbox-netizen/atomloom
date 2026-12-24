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

func registerIngestionWave104(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "schema.audit_stable_field_id_compatibility", Version: "1.0.0", Inputs: al.Ports{"old": al.Records, "new": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: i104Compatibility},
		{Descriptor: al.Spec{Name: "records.migrate_stable_field_id_rows", Version: "1.0.0", Inputs: al.Ports{"writer": al.Records, "reader": al.Records, "rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: i104Migrate},
		{Descriptor: al.Spec{Name: "records.apply_signed_bag_multiplicity_delta_int", Version: "1.0.0", Inputs: al.Ports{"base": al.Records, "delta": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: i104BagApply},
		{Descriptor: al.Spec{Name: "records.incremental_bag_inner_join_delta_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "left_delta": al.Records, "right": al.Records, "right_delta": al.Records, "left_key": al.String, "right_key": al.String}, Output: al.Object, Effect: al.Pure}, Apply: i104Inner},
		{Descriptor: al.Spec{Name: "records.incremental_bag_left_outer_join_delta_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "left_delta": al.Records, "right": al.Records, "right_delta": al.Records, "left_key": al.String, "right_key": al.String}, Output: al.Object, Effect: al.Pure}, Apply: i104Outer},
		{Descriptor: al.Spec{Name: "records.incremental_bag_group_extrema_delta_int", Version: "1.0.0", Inputs: al.Ports{"base": al.Records, "delta": al.Records, "group_field": al.String, "value_field": al.String}, Output: al.Object, Effect: al.Pure}, Apply: i104Group},
		{Descriptor: al.Spec{Name: "records.incremental_distinct_projection_support_int", Version: "1.0.0", Inputs: al.Ports{"base": al.Records, "delta": al.Records, "fields": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: i104Distinct},
		{Descriptor: al.Spec{Name: "records.incremental_bag_top_k_membership_int", Version: "1.0.0", Inputs: al.Ports{"base": al.Records, "delta": al.Records, "score_field": al.String, "k": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: i104Top},
		{Descriptor: al.Spec{Name: "records.audit_partition_commit_batches_int", Version: "1.0.0", Inputs: al.Ports{"frontiers": al.Records, "transactions": al.Records, "batches": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: i104Barrier},
		{Descriptor: al.Spec{Name: "records.replay_versioned_before_image_transactions_int", Version: "1.0.0", Inputs: al.Ports{"base": al.Records, "transactions": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: i104CDC},
		{Descriptor: al.Spec{Name: "records.propagate_declared_lineage_mass_int", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Array, "sources": al.Records, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: i104Lineage},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func i104Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func i104String(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\ufffd') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func i104Rows(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func i104Wire(v any) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > 2048 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func i104Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}

type i104Field struct {
	id                             int64
	name, kind                     string
	required, nullable, hasDefault bool
	def                            any
}

func i104Kind(k string, v any) bool {
	if v == nil {
		return false
	}
	return al.Matches(al.Kind(k), v)
}
func i104Schema(ctx context.Context, v any) (map[int64]i104Field, error) {
	rows, e := i104Rows(v, 64)
	if e != nil {
		return nil, e
	}
	o := map[int64]i104Field{}
	names := map[string]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 7 {
			return nil, al.Reject(al.Invalid)
		}
		id, a := r["id"].(int64)
		name, e := i104String(r["name"])
		if e != nil {
			return nil, e
		}
		kind, b := r["kind"].(string)
		req, c := r["required"].(bool)
		nul, d := r["nullable"].(bool)
		has, f := r["has_default"].(bool)
		def, g := r["default"]
		if !a || id < 1 || !b || !c || !d || !f || !g || names[name] {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok := o[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		switch kind {
		case "int64", "bool", "string", "object", "array", "records":
		default:
			return nil, al.Reject(al.Invalid)
		}
		if !has && def != nil || has && ((def == nil && !nul) || (def != nil && !i104Kind(kind, def))) {
			return nil, al.Reject(al.Invalid)
		}
		if _, e = i104Wire(def); e != nil {
			return nil, e
		}
		names[name] = true
		o[id] = i104Field{id, name, kind, req, nul, has, def}
	}
	return o, nil
}
func i104IDs(m map[int64]i104Field) []int64 {
	o := make([]int64, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Slice(o, func(i, j int) bool { return o[i] < o[j] })
	return o
}
func i104Direction(w, r map[int64]i104Field) al.Inputs {
	problems := []any{}
	for _, id := range i104IDs(r) {
		x := r[id]
		y, ok := w[id]
		add := func(reason string) { problems = append(problems, al.Inputs{"id": id, "reason": reason}) }
		if !ok {
			if x.required && !x.hasDefault {
				add("missing_required")
			}
			continue
		}
		if y.kind != x.kind && !(y.kind == "records" && x.kind == "array") {
			add("kind")
		}
		if y.nullable && !x.nullable {
			add("nullable")
		}
		if !y.required && x.required && !x.hasDefault {
			add("optional_writer")
		}
	}
	return al.Inputs{"compatible": len(problems) == 0, "issues": problems}
}
func i104Compatibility(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 2); e != nil {
		return nil, e
	}
	o, e := i104Schema(ctx, in["old"])
	if e != nil {
		return nil, e
	}
	n, e := i104Schema(ctx, in["new"])
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"old_to_new": i104Direction(o, n), "new_to_old": i104Direction(n, o)})
}
func i104Migrate(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 3); e != nil {
		return nil, e
	}
	w, e := i104Schema(ctx, in["writer"])
	if e != nil {
		return nil, e
	}
	r, e := i104Schema(ctx, in["reader"])
	if e != nil {
		return nil, e
	}
	if !i104Direction(w, r)["compatible"].(bool) {
		return nil, al.Reject(al.Conflict)
	}
	raw, e := i104Rows(in["rows"], 128)
	if e != nil {
		return nil, e
	}
	rows, retired := []any{}, []any{}
	for _, id := range i104IDs(w) {
		if _, ok := r[id]; !ok {
			retired = append(retired, id)
		}
	}
	for _, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, ok := z.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, e = i104Wire(x); e != nil {
			return nil, e
		}
		present := map[int64]any{}
		for id, f := range w {
			v, ok := x[f.name]
			if !ok {
				if f.required {
					return nil, al.Reject(al.Invalid)
				}
				continue
			}
			if v == nil && !f.nullable || v != nil && !i104Kind(f.kind, v) {
				return nil, al.Reject(al.Invalid)
			}
			present[id] = v
		}
		if len(present) != len(x) {
			return nil, al.Reject(al.Invalid)
		}
		out := al.Inputs{}
		for _, id := range i104IDs(r) {
			f := r[id]
			if v, ok := present[id]; ok {
				out[f.name] = v
			} else if f.hasDefault {
				out[f.name] = f.def
			}
		}
		rows = append(rows, out)
	}
	return wave12Finish(ctx, al.Inputs{"rows": rows, "retired_field_ids": retired})
}

const i104Multiplicity int64 = 1000000

type i104Entry struct {
	row al.Inputs
	n   int64
}
type i104Bag map[string]i104Entry

func i104ParseBag(ctx context.Context, v any, delta bool) (i104Bag, error) {
	rows, e := i104Rows(v, 64)
	if e != nil {
		return nil, e
	}
	o := i104Bag{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		x, p := r["row"].(al.Inputs)
		n, q := r["count"].(int64)
		if !p || !q || n == 0 || !delta && n < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if n > i104Multiplicity || n < -i104Multiplicity {
			return nil, al.Reject(al.Limit)
		}
		k, e := i104Wire(x)
		if e != nil {
			return nil, e
		}
		if _, ok = o[k]; ok {
			return nil, al.Reject(al.Invalid)
		}
		o[k] = i104Entry{x, n}
	}
	return o, nil
}
func i104Advance(base, d i104Bag) (i104Bag, error) {
	o := i104Bag{}
	for k, v := range base {
		o[k] = v
	}
	for _, k := range i104Keys(d) {
		v := d[k]
		n := o[k].n + v.n
		if n < 0 {
			return nil, al.Reject(al.Conflict)
		}
		if n > i104Multiplicity {
			return nil, al.Reject(al.Limit)
		}
		if n == 0 {
			delete(o, k)
		} else {
			o[k] = i104Entry{v.row, n}
		}
	}
	if len(o) > 64 {
		return nil, al.Reject(al.Limit)
	}
	return o, nil
}
func i104Pair(ctx context.Context, base, delta any) (i104Bag, i104Bag, error) {
	b, e := i104ParseBag(ctx, base, false)
	if e != nil {
		return nil, nil, e
	}
	d, e := i104ParseBag(ctx, delta, true)
	if e != nil {
		return nil, nil, e
	}
	a, e := i104Advance(b, d)
	return b, a, e
}
func i104BagWire(m i104Bag) []any {
	o := []any{}
	for _, k := range i104Keys(m) {
		v := m[k]
		if v.n != 0 {
			o = append(o, al.Inputs{"row": v.row, "count": v.n})
		}
	}
	return o
}
func i104Diff(b, a i104Bag) i104Bag {
	o := i104Bag{}
	for k, v := range b {
		o[k] = i104Entry{v.row, -v.n}
	}
	for k, v := range a {
		o[k] = i104Entry{v.row, o[k].n + v.n}
	}
	return o
}
func i104BagApply(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 2); e != nil {
		return nil, e
	}
	_, a, e := i104Pair(ctx, in["base"], in["delta"])
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"state": i104BagWire(a)})
}
func i104JoinKey(row al.Inputs, k string) (string, bool, error) {
	v, ok := row[k]
	if !ok {
		return "", false, al.Reject(al.Invalid)
	}
	if v == nil {
		return "", false, nil
	}
	switch v.(type) {
	case string, bool, int64:
	default:
		return "", false, al.Reject(al.Invalid)
	}
	s, e := i104Wire(v)
	return s, true, e
}
func i104JoinState(ctx context.Context, l, r i104Bag, lk, rk string, outer bool) (i104Bag, error) {
	o := i104Bag{}
	keyed := map[string][]i104Entry{}
	for _, k := range i104Keys(r) {
		v := r[k]
		id, ok, e := i104JoinKey(v.row, rk)
		if e != nil {
			return nil, e
		}
		if ok {
			keyed[id] = append(keyed[id], v)
		}
	}
	for _, k := range i104Keys(l) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := l[k]
		id, valid, e := i104JoinKey(v.row, lk)
		if e != nil {
			return nil, e
		}
		list := keyed[id]
		if !valid {
			list = nil
		}
		if len(list) == 0 && outer {
			x := al.Inputs{"left": v.row, "right": nil}
			key, e := i104JoinWire(x)
			if e != nil {
				return nil, e
			}
			o[key] = i104Entry{x, v.n}
		}
		for _, w := range list {
			x := al.Inputs{"left": v.row, "right": w.row}
			key, e := i104JoinWire(x)
			if e != nil {
				return nil, e
			}
			o[key] = i104Entry{x, v.n * w.n}
		}
	}
	return o, nil
}
func i104JoinWire(v al.Inputs) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > 4160 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func i104Join(ctx context.Context, in al.Inputs, outer bool) (any, error) {
	if e := i104Start(ctx, in, 6); e != nil {
		return nil, e
	}
	lk, e := i104String(in["left_key"])
	if e != nil {
		return nil, e
	}
	rk, e := i104String(in["right_key"])
	if e != nil {
		return nil, e
	}
	lb, la, e := i104Pair(ctx, in["left"], in["left_delta"])
	if e != nil {
		return nil, e
	}
	rb, ra, e := i104Pair(ctx, in["right"], in["right_delta"])
	if e != nil {
		return nil, e
	}
	// Validate before/after key shape even when the signed delta is empty.
	for _, z := range []struct {
		bag   i104Bag
		field string
	}{{lb, lk}, {la, lk}, {rb, rk}, {ra, rk}} {
		for _, v := range z.bag {
			if _, _, e := i104JoinKey(v.row, z.field); e != nil {
				return nil, e
			}
		}
	}
	if !outer {
		// Bilinear exact delta: dL⋈R + L⋈dR + dL⋈dR.
		dl, dr := i104Diff(lb, la), i104Diff(rb, ra)
		for k, v := range dl {
			if v.n == 0 {
				delete(dl, k)
			}
		}
		for k, v := range dr {
			if v.n == 0 {
				delete(dr, k)
			}
		}
		delta := i104Bag{}
		for _, z := range [][2]i104Bag{{dl, rb}, {lb, dr}, {dl, dr}} {
			term, e := i104JoinState(ctx, z[0], z[1], lk, rk, false)
			if e != nil {
				return nil, e
			}
			for k, v := range term {
				delta[k] = i104Entry{v.row, delta[k].n + v.n}
			}
		}
		return wave12Finish(ctx, al.Inputs{"delta": i104BagWire(delta)})
	}
	// Outer null extension is non-linear in right support. Compare explicit bounded before/after views.
	b, e := i104JoinState(ctx, lb, rb, lk, rk, outer)
	if e != nil {
		return nil, e
	}
	a, e := i104JoinState(ctx, la, ra, lk, rk, outer)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"delta": i104BagWire(i104Diff(b, a))})
}
func i104Inner(ctx context.Context, in al.Inputs) (any, error) { return i104Join(ctx, in, false) }
func i104Outer(ctx context.Context, in al.Inputs) (any, error) { return i104Join(ctx, in, true) }

type i104Agg struct {
	key      any
	n        int64
	sum      *big.Int
	min, max int64
}

func i104GroupState(ctx context.Context, b i104Bag, g, v string) (map[string]al.Inputs, error) {
	groups := map[string]*i104Agg{}
	for _, x := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		key, ok, e := i104JoinKey(x.row, g)
		if e != nil {
			return nil, e
		}
		if !ok {
			key = "null"
		}
		n, p := x.row[v].(int64)
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		a := groups[key]
		if a == nil {
			a = &i104Agg{x.row[g], 0, new(big.Int), n, n}
			groups[key] = a
		}
		a.n += x.n
		a.sum.Add(a.sum, new(big.Int).Mul(big.NewInt(n), big.NewInt(x.n)))
		if n < a.min {
			a.min = n
		}
		if n > a.max {
			a.max = n
		}
	}
	o := map[string]al.Inputs{}
	for k, a := range groups {
		o[k] = al.Inputs{"key": a.key, "count": a.n, "sum": a.sum.String(), "min": a.min, "max": a.max}
	}
	return o, nil
}
func i104Group(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 4); e != nil {
		return nil, e
	}
	g, e := i104String(in["group_field"])
	if e != nil {
		return nil, e
	}
	v, e := i104String(in["value_field"])
	if e != nil {
		return nil, e
	}
	b, a, e := i104Pair(ctx, in["base"], in["delta"])
	if e != nil {
		return nil, e
	}
	x, e := i104GroupState(ctx, b, g, v)
	if e != nil {
		return nil, e
	}
	y, e := i104GroupState(ctx, a, g, v)
	if e != nil {
		return nil, e
	}
	keys := map[string]bool{}
	for k := range x {
		keys[k] = true
	}
	for k := range y {
		keys[k] = true
	}
	o := []any{}
	for _, k := range i104Keys(keys) {
		p, q := x[k], y[k]
		pw, _ := json.Marshal(p)
		qw, _ := json.Marshal(q)
		if string(pw) == string(qw) {
			continue
		}
		var left, right any
		if p != nil {
			left = p
		}
		if q != nil {
			right = q
		}
		o = append(o, al.Inputs{"before": left, "after": right})
	}
	return wave12Finish(ctx, al.Inputs{"changes": o})
}
func i104Fields(v any) ([]string, error) {
	a, e := i104Rows(v, 64)
	if e != nil {
		return nil, e
	}
	if len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	o := []string{}
	seen := map[string]bool{}
	for _, raw := range a {
		s, e := i104String(raw)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		o = append(o, s)
	}
	return o, nil
}
func i104Project(ctx context.Context, b i104Bag, fs []string) (i104Bag, error) {
	o := i104Bag{}
	for _, v := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := al.Inputs{}
		for _, f := range fs {
			x, ok := v.row[f]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			r[f] = x
		}
		k, e := i104Wire(r)
		if e != nil {
			return nil, e
		}
		o[k] = i104Entry{r, o[k].n + v.n}
	}
	return o, nil
}
func i104Distinct(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 3); e != nil {
		return nil, e
	}
	fs, e := i104Fields(in["fields"])
	if e != nil {
		return nil, e
	}
	b, a, e := i104Pair(ctx, in["base"], in["delta"])
	if e != nil {
		return nil, e
	}
	x, e := i104Project(ctx, b, fs)
	if e != nil {
		return nil, e
	}
	y, e := i104Project(ctx, a, fs)
	if e != nil {
		return nil, e
	}
	changes := []any{}
	for _, k := range i104Keys(i104Diff(x, y)) {
		u, v := x[k], y[k]
		if u.n == v.n {
			continue
		}
		d := int64(0)
		if u.n == 0 {
			d = 1
		} else if v.n == 0 {
			d = -1
		}
		row := u.row
		if row == nil {
			row = v.row
		}
		changes = append(changes, al.Inputs{"row": row, "before_support": u.n, "after_support": v.n, "membership_delta": d})
	}
	return wave12Finish(ctx, al.Inputs{"changes": changes})
}
func i104TopState(ctx context.Context, b i104Bag, f string, k int64) (i104Bag, error) {
	keys := i104Keys(b)
	scores := map[string]int64{}
	for _, x := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := b[x].row[f].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		scores[x] = v
	}
	sort.SliceStable(keys, func(i, j int) bool { return scores[keys[i]] > scores[keys[j]] })
	o := i104Bag{}
	for _, x := range keys {
		if k == 0 {
			break
		}
		v := b[x]
		if v.n > k {
			v.n = k
		}
		k -= v.n
		o[x] = v
	}
	return o, nil
}
func i104Top(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 4); e != nil {
		return nil, e
	}
	f, e := i104String(in["score_field"])
	if e != nil {
		return nil, e
	}
	k, ok := in["k"].(int64)
	if !ok || k < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if k > 1000000 {
		return nil, al.Reject(al.Limit)
	}
	b, a, e := i104Pair(ctx, in["base"], in["delta"])
	if e != nil {
		return nil, e
	}
	x, e := i104TopState(ctx, b, f, k)
	if e != nil {
		return nil, e
	}
	y, e := i104TopState(ctx, a, f, k)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"delta": i104BagWire(i104Diff(x, y))})
}

type i104Span struct{ start, end int64 }
type i104Tx struct {
	part      map[string]bool
	committed bool
}

func i104Barrier(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 3); e != nil {
		return nil, e
	}
	fr, e := i104Rows(in["frontiers"], 32)
	if e != nil {
		return nil, e
	}
	tr, e := i104Rows(in["transactions"], 64)
	if e != nil {
		return nil, e
	}
	ba, e := i104Rows(in["batches"], 128)
	if e != nil {
		return nil, e
	}
	fronts := map[string]i104Span{}
	tx := map[string]i104Tx{}
	for _, raw := range fr {
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := i104String(r["partition"])
		if e != nil {
			return nil, e
		}
		a, x := r["start"].(int64)
		b, y := r["end"].(int64)
		if !x || !y || a > b {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok = fronts[p]; ok {
			return nil, al.Reject(al.Invalid)
		}
		fronts[p] = i104Span{a, b}
	}
	for _, raw := range tr {
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := i104String(r["tx"])
		if e != nil {
			return nil, e
		}
		ps, e := i104Fields(r["partitions"])
		if e != nil {
			return nil, e
		}
		commit, p := r["committed"].(bool)
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok = tx[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		z := map[string]bool{}
		for _, p := range ps {
			if _, ok = fronts[p]; !ok {
				return nil, al.Reject(al.Invalid)
			}
			z[p] = true
		}
		tx[id] = i104Tx{z, commit}
	}
	received := map[[2]string]bool{}
	spans := map[string][]i104Span{}
	mismatch := []any{}
	type mismatchRow struct{ tx, p string }
	bad := []mismatchRow{}
	for _, raw := range ba {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := i104String(r["tx"])
		if e != nil {
			return nil, e
		}
		p, e := i104String(r["partition"])
		if e != nil {
			return nil, e
		}
		t, ok := tx[id]
		if !ok || !t.part[p] {
			return nil, al.Reject(al.Invalid)
		}
		a, x := r["start"].(int64)
		b, y := r["end"].(int64)
		commit, z := r["committed"].(bool)
		key := [2]string{id, p}
		if !x || !y || !z || a >= b || received[key] {
			return nil, al.Reject(al.Invalid)
		}
		received[key] = true
		if commit != t.committed {
			bad = append(bad, mismatchRow{id, p})
		}
		if commit {
			spans[p] = append(spans[p], i104Span{a, b})
		}
	}
	missing := []any{}
	for _, id := range i104Keys(tx) {
		for _, p := range i104Keys(tx[id].part) {
			if !received[[2]string{id, p}] {
				missing = append(missing, al.Inputs{"tx": id, "partition": p})
			}
		}
	}
	sort.Slice(bad, func(i, j int) bool { return bad[i].tx < bad[j].tx || bad[i].tx == bad[j].tx && bad[i].p < bad[j].p })
	for _, b := range bad {
		mismatch = append(mismatch, al.Inputs{"tx": b.tx, "partition": b.p})
	}
	gaps, overlaps, outside := []any{}, []any{}, []any{}
	for _, p := range i104Keys(fronts) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := fronts[p]
		s := spans[p]
		sort.Slice(s, func(i, j int) bool { return s[i].start < s[j].start || s[i].start == s[j].start && s[i].end < s[j].end })
		// Sweep the clipped claimed committed range, retaining each outside raw interval.
		cursor := f.start
		for _, x := range s {
			if x.start < f.start || x.end > f.end {
				outside = append(outside, al.Inputs{"partition": p, "start": x.start, "end": x.end})
			}
			a, b := x.start, x.end
			if a < f.start {
				a = f.start
			}
			if b > f.end {
				b = f.end
			}
			if a >= b {
				continue
			}
			if a > cursor {
				gaps = append(gaps, al.Inputs{"partition": p, "start": cursor, "end": a})
			}
			if a < cursor {
				end := b
				if end > cursor {
					end = cursor
				}
				overlaps = append(overlaps, al.Inputs{"partition": p, "start": a, "end": end})
			}
			if b > cursor {
				cursor = b
			}
		}
		if cursor < f.end {
			gaps = append(gaps, al.Inputs{"partition": p, "start": cursor, "end": f.end})
		}
	}
	return wave12Finish(ctx, al.Inputs{"valid": len(missing)+len(mismatch)+len(gaps)+len(overlaps)+len(outside) == 0, "missing": missing, "status_mismatch": mismatch, "gaps": gaps, "overlaps": overlaps, "outside": outside})
}

type i104Version struct {
	version int64
	value   al.Inputs
}

func i104Image(v any) (i104Version, bool, error) {
	if v == nil {
		return i104Version{}, false, nil
	}
	x, ok := v.(al.Inputs)
	if !ok || len(x) != 2 {
		return i104Version{}, false, al.Reject(al.Invalid)
	}
	n, p := x["version"].(int64)
	value, q := x["value"].(al.Inputs)
	if !p || !q || n < 1 {
		return i104Version{}, false, al.Reject(al.Invalid)
	}
	if _, e := i104Wire(value); e != nil {
		return i104Version{}, false, e
	}
	return i104Version{n, value}, true, nil
}
func i104Same(a, b i104Version) bool {
	x, _ := json.Marshal(a.value)
	y, _ := json.Marshal(b.value)
	return a.version == b.version && string(x) == string(y)
}
func i104CDC(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := i104Rows(in["base"], 64)
	if e != nil {
		return nil, e
	}
	tx, e := i104Rows(in["transactions"], 64)
	if e != nil {
		return nil, e
	}
	state := map[string]i104Version{}
	seen := map[string]bool{}
	receipts := []any{}
	total := 0
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := i104String(r["id"])
		if e != nil {
			return nil, e
		}
		v, ok, e := i104Image(al.Inputs{"version": r["version"], "value": r["value"]})
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok = state[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		state[id] = v
	}
	for _, z := range tx {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := i104String(r["tx"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		events, e := i104Rows(r["events"], 64)
		if e != nil {
			return nil, e
		}
		if len(events) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		total += len(events)
		if total > 256 {
			return nil, al.Reject(al.Limit)
		}
		// A failed run exposes no state; all events applied to a new local map only.
		for _, z := range events {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			ev, ok := z.(al.Inputs)
			if !ok || len(ev) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			key, e := i104String(ev["id"])
			if e != nil {
				return nil, e
			}
			bv, bp := ev["before"]
			av, ap := ev["after"]
			if !bp || !ap {
				return nil, al.Reject(al.Invalid)
			}
			b, hasB, e := i104Image(bv)
			if e != nil {
				return nil, e
			}
			a, hasA, e := i104Image(av)
			if e != nil {
				return nil, e
			}
			if !hasA && !hasB {
				return nil, al.Reject(al.Invalid)
			}
			prev, exists := state[key]
			if hasB != exists || hasB && !i104Same(b, prev) {
				return nil, al.Reject(al.Conflict)
			}
			if !hasA {
				delete(state, key)
			} else {
				if !hasB && a.version != 1 || hasB && (b.version == int64(1<<63-1) || a.version != b.version+1) {
					return nil, al.Reject(al.Conflict)
				}
				state[key] = a
			}
			if len(state) > 64 {
				return nil, al.Reject(al.Limit)
			}
		}
		receipts = append(receipts, al.Inputs{"tx": id, "event_count": int64(len(events)), "row_count": int64(len(state))})
	}
	out := []any{}
	for _, id := range i104Keys(state) {
		v := state[id]
		out = append(out, al.Inputs{"id": id, "version": v.version, "value": v.value})
	}
	return wave12Finish(ctx, al.Inputs{"state": out, "receipts": receipts})
}

type i104Edge struct {
	to string
	w  *big.Rat
}

func i104Lineage(ctx context.Context, in al.Inputs) (any, error) {
	if e := i104Start(ctx, in, 3); e != nil {
		return nil, e
	}
	nodes, e := i104Fields(in["nodes"])
	if e != nil {
		return nil, e
	}
	if len(nodes) > 32 {
		return nil, al.Reject(al.Limit)
	}
	sort.Strings(nodes)
	sr, e := i104Rows(in["sources"], 32)
	if e != nil {
		return nil, e
	}
	er, e := i104Rows(in["edges"], 128)
	if e != nil {
		return nil, e
	}
	indeg := map[string]int{}
	out := map[string][]i104Edge{}
	weights := map[string]*big.Rat{}
	mass := map[string]map[string]*big.Rat{}
	sources := map[string]bool{}
	initial := new(big.Rat)
	for _, n := range nodes {
		indeg[n] = 0
		weights[n] = new(big.Rat)
		mass[n] = map[string]*big.Rat{}
	}
	seen := map[[2]string]bool{}
	for _, z := range er {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := i104String(r["from"])
		if e != nil {
			return nil, e
		}
		b, e := i104String(r["to"])
		if e != nil {
			return nil, e
		}
		if _, ok = indeg[a]; !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok = indeg[b]; !ok || a == b {
			return nil, al.Reject(al.Invalid)
		}
		key := [2]string{a, b}
		if seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		n, p := r["numerator"].(int64)
		d, q := r["denominator"].(int64)
		if !p || !q || n <= 0 || d <= 0 || n > d {
			return nil, al.Reject(al.Invalid)
		}
		if d > 1000000 {
			return nil, al.Reject(al.Limit)
		}
		w := new(big.Rat).SetFrac64(n, d)
		weights[a].Add(weights[a], w)
		if weights[a].Cmp(big.NewRat(1, 1)) > 0 {
			return nil, al.Reject(al.Conflict)
		}
		indeg[b]++
		out[a] = append(out[a], i104Edge{b, w})
	}
	for _, z := range sr {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := i104String(r["node"])
		if e != nil {
			return nil, e
		}
		n, p := r["amount"].(int64)
		v, ok := indeg[s]
		if !p || !ok || v != 0 || n < 0 || sources[s] {
			return nil, al.Reject(al.Invalid)
		}
		if n > 1000000000000 {
			return nil, al.Reject(al.Limit)
		}
		sources[s] = true
		if n > 0 {
			mass[s][s] = new(big.Rat).SetInt64(n)
		}
		initial.Add(initial, new(big.Rat).SetInt64(n))
	}
	done := map[string]bool{}
	result := map[string]al.Inputs{}
	retainedTotal := new(big.Rat)
	for range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := ""
		for _, n := range nodes {
			if !done[n] && indeg[n] == 0 {
				s = n
				break
			}
		}
		if s == "" {
			return nil, al.Reject(al.Conflict)
		}
		done[s] = true
		sum, retained := new(big.Rat), new(big.Rat)
		by := []any{}
		remainder := new(big.Rat).Sub(big.NewRat(1, 1), weights[s])
		for _, src := range i104Keys(mass[s]) {
			m := mass[s][src]
			sum.Add(sum, m)
			held := new(big.Rat).Mul(m, remainder)
			retained.Add(retained, held)
			by = append(by, al.Inputs{"source": src, "received": m.RatString(), "retained": held.RatString()})
			for _, edge := range out[s] {
				target := mass[edge.to]
				if target[src] == nil {
					target[src] = new(big.Rat)
				}
				target[src].Add(target[src], new(big.Rat).Mul(m, edge.w))
			}
		}
		retainedTotal.Add(retainedTotal, retained)
		result[s] = al.Inputs{"node": s, "received": sum.RatString(), "retained": retained.RatString(), "by_source": by}
		for _, edge := range out[s] {
			indeg[edge.to]--
		}
	}
	rows := []any{}
	for _, n := range nodes {
		rows = append(rows, result[n])
	}
	if retainedTotal.Cmp(initial) != 0 {
		return nil, al.Reject(al.Conflict)
	}
	return wave12Finish(ctx, al.Inputs{"nodes": rows, "source_total": initial.RatString(), "retained_total": retainedTotal.RatString()})
}
