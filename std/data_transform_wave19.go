package std

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
)

func registerDataTransformWave19(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.compose_ordinal_lineage", Version: "1.0.0", Inputs: al.Ports{"first": al.Records, "second": al.Records, "source_count": al.Int, "middle_count": al.Int, "target_count": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: composeOrdinalLineage},
		{Descriptor: al.Spec{Name: "records.propagate_lineage_labels", Version: "1.0.0", Inputs: al.Ports{"labels": al.Array, "links": al.Records, "target_count": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: propagateLineageLabels},
		{Descriptor: al.Spec{Name: "records.partition_json_byte_batches", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "max_bytes": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: partitionJSONByteBatches},
		{Descriptor: al.Spec{Name: "records.fingerprint_selected_fields", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: fingerprintSelectedFields},
		{Descriptor: al.Spec{Name: "records.find_compound_key_collisions", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: findCompoundKeyCollisions},
		{Descriptor: al.Spec{Name: "records.profile_functional_dependencies", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "determinants": al.Array, "dependents": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: profileFunctionalDependencies},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave19Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave19Count(v any) (int64, error) {
	n, ok := v.(int64)
	if !ok || n < 0 || n > 4096 {
		return 0, al.Reject(al.Invalid)
	}
	return n, nil
}

type wave19Edge struct{ a, b int64 }

func wave19Edges(ctx context.Context, v any, a, b int64) ([]wave19Edge, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, e
	}
	out := make([]wave19Edge, 0, len(rows))
	seen := map[wave19Edge]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		x, p := r["from"].(int64)
		y, q := r["to"].(int64)
		if !p || !q || x < 0 || x >= a || y < 0 || y >= b {
			return nil, al.Reject(al.Invalid)
		}
		k := wave19Edge{x, y}
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		out = append(out, k)
	}
	return out, nil
}
func composeOrdinalLineage(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave19Start(ctx, in, 5); e != nil {
		return nil, e
	}
	a, e := wave19Count(in["source_count"])
	if e != nil {
		return nil, e
	}
	b, e := wave19Count(in["middle_count"])
	if e != nil {
		return nil, e
	}
	c, e := wave19Count(in["target_count"])
	if e != nil {
		return nil, e
	}
	x, e := wave19Edges(ctx, in["first"], a, b)
	if e != nil {
		return nil, e
	}
	y, e := wave19Edges(ctx, in["second"], b, c)
	if e != nil {
		return nil, e
	}
	idx := map[int64][]int64{}
	for _, edge := range y {
		idx[edge.a] = append(idx[edge.a], edge.b)
	}
	out := make([]any, 0)
	for _, edge := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, target := range idx[edge.b] {
			if len(out) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"source": edge.a, "middle": edge.b, "target": target})
		}
	}
	return wave12Finish(ctx, out)
}
func wave19Scalar(v any) (string, error) {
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
func propagateLineageLabels(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave19Start(ctx, in, 3); e != nil {
		return nil, e
	}
	labels, ok := in["labels"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(labels) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	target, e := wave19Count(in["target_count"])
	if e != nil {
		return nil, e
	}
	wire := make([]string, len(labels))
	for i, v := range labels {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, e := wave19Scalar(v)
		if e != nil {
			return nil, e
		}
		wire[i] = s
	}
	links, e := wave19Edges(ctx, in["links"], int64(len(labels)), target)
	if e != nil {
		return nil, e
	}
	type group struct {
		labels []any
		ord    []any
		seen   map[string]bool
	}
	groups := make([]group, int(target))
	for i := range groups {
		groups[i] = group{[]any{}, []any{}, map[string]bool{}}
	}
	for _, l := range links {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := &groups[l.b]
		g.ord = append(g.ord, l.a)
		if !g.seen[wire[l.a]] {
			g.seen[wire[l.a]] = true
			g.labels = append(g.labels, labels[l.a])
		}
	}
	out := make([]any, 0, len(groups))
	for i, g := range groups {
		out = append(out, al.Inputs{"target_ordinal": int64(i), "sources": g.ord, "labels": g.labels})
	}
	return wave12Finish(ctx, out)
}
func partitionJSONByteBatches(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave19Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	cap, ok := in["max_bytes"].(int64)
	if !ok || cap < 2 || cap > wave12Wire {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	start, size := 0, int64(2)
	add := func(end int) {
		out = append(out, al.Inputs{"start_ordinal": int64(start), "end_ordinal": int64(end), "json_bytes": size, "rows": rows[start:end]})
	}
	for i, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b, e := json.Marshal(r)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		n := int64(len(b))
		if n+2 > cap {
			return nil, al.Reject(al.Limit)
		}
		extra := n
		if i > start {
			extra++
		}
		if size+extra > cap {
			add(i)
			start = i
			size = 2 + n
		} else {
			size += extra
		}
	}
	if start < len(rows) {
		add(len(rows))
	}
	return wave12Finish(ctx, out)
}
func wave19Names(v any) ([]string, error) {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 16 {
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
func fingerprintSelectedFields(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave19Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	fields, e := wave19Names(in["fields"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		cells := make([]any, 0, len(fields))
		for _, f := range fields {
			v, p := r[f]
			cells = append(cells, al.Inputs{"field": f, "present": p, "value": v})
		}
		b, e := json.Marshal(cells)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		h := sha256.New()
		h.Write([]byte("atomloom:selected-fields:v1\x00"))
		h.Write(b)
		out = append(out, al.Inputs{"ordinal": int64(i), "sha256": hex.EncodeToString(h.Sum(nil))})
	}
	return wave12Finish(ctx, out)
}
func wave19Tuple(r al.Inputs, fields []string) ([]any, string, error) {
	v := make([]any, 0, len(fields))
	for _, f := range fields {
		x, p := r[f]
		if !p {
			return nil, "", al.Reject(al.Invalid)
		}
		if _, e := wave19Scalar(x); e != nil {
			return nil, "", e
		}
		v = append(v, x)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	return v, string(b), nil
}
func findCompoundKeyCollisions(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave19Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	fields, e := wave19Names(in["fields"])
	if e != nil {
		return nil, e
	}
	type group struct{ v, ord []any }
	groups := map[string]*group{}
	order := make([]string, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, k, e := wave19Tuple(raw.(al.Inputs), fields)
		if e != nil {
			return nil, e
		}
		g := groups[k]
		if g == nil {
			g = &group{v, []any{}}
			groups[k] = g
			order = append(order, k)
		}
		g.ord = append(g.ord, int64(i))
	}
	out := make([]any, 0)
	for _, k := range order {
		g := groups[k]
		if len(g.ord) > 1 {
			out = append(out, al.Inputs{"key": g.v, "ordinals": g.ord})
		}
	}
	return wave12Finish(ctx, out)
}
func profileFunctionalDependencies(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave19Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	a, e := wave19Names(in["determinants"])
	if e != nil {
		return nil, e
	}
	b, e := wave19Names(in["dependents"])
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	for _, f := range a {
		seen[f] = true
	}
	for _, f := range b {
		if seen[f] {
			return nil, al.Reject(al.Invalid)
		}
	}
	type group struct {
		key, first   []any
		firstWire    string
		firstOrdinal int64
		conflict     any
		distinct     map[string]bool
		count        int64
	}
	groups := map[string]*group{}
	order := make([]string, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		av, k, e := wave19Tuple(r, a)
		if e != nil {
			return nil, e
		}
		bv, w, e := wave19Tuple(r, b)
		if e != nil {
			return nil, e
		}
		g := groups[k]
		if g == nil {
			g = &group{key: av, first: bv, firstWire: w, firstOrdinal: int64(i), distinct: map[string]bool{}}
			groups[k] = g
			order = append(order, k)
		}
		g.count++
		g.distinct[w] = true
		if w != g.firstWire && g.conflict == nil {
			g.conflict = int64(i)
		}
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		g := groups[k]
		out = append(out, al.Inputs{"determinant": g.key, "first_dependent": g.first, "first_ordinal": g.firstOrdinal, "first_conflict_ordinal": g.conflict, "count": g.count, "distinct_dependents": int64(len(g.distinct))})
	}
	return wave12Finish(ctx, out)
}
