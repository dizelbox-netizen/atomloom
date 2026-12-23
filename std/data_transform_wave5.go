package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"reflect"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const wave5Limit = 4096
const wave5Wire = 1 << 20

func registerDataTransformWave5(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.cartesian_dimensions", Version: "1.0.0", Inputs: al.Ports{"dimensions": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: cartesianDimensions},
		{Descriptor: al.Spec{Name: "records.merge_sparse_fragments", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: mergeSparseFragments},
		{Descriptor: al.Spec{Name: "records.materialize_sequence_grid_int", Version: "1.0.0", Inputs: al.Ports{"first": al.Int, "last": al.Int, "rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: materializeSequenceGrid},
		{Descriptor: al.Spec{Name: "records.explode_parallel_arrays", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: explodeParallelArrays},
		{Descriptor: al.Spec{Name: "records.scatter_by_ordinal", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "size": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: scatterByOrdinal},
		{Descriptor: al.Spec{Name: "records.split_intervals_by_boundaries_int", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records, "boundaries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: splitIntervalsByBoundaries},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave5Text(v any, empty bool) (string, error) {
	s, ok := v.(string)
	if !ok || !empty && s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave5Cap(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > wave5Wire {
		return al.Reject(al.Limit)
	}
	return nil
}
func wave5Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := wave5Cap(v); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}

type wave5Rows struct {
	rows  []any
	bytes int
}

func (r *wave5Rows) add(v any) error {
	if len(r.rows) >= wave5Limit {
		return al.Reject(al.Limit)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	r.bytes += len(b)
	if len(r.rows) > 0 {
		r.bytes++
	}
	if r.bytes > wave5Wire {
		return al.Reject(al.Limit)
	}
	r.rows = append(r.rows, v)
	return nil
}
func wave5New() *wave5Rows { return &wave5Rows{rows: make([]any, 0), bytes: 2} }
func cartesianDimensions(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, ok := in["dimensions"].([]any)
	if len(in) != 1 || !ok || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 16 {
		return nil, al.Reject(al.Limit)
	}
	type dim struct {
		name   string
		values []any
	}
	dims := make([]dim, 0, len(raw))
	names := map[string]bool{}
	product := 1
	for _, x := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		name, e := wave5Text(r["name"], false)
		if e != nil {
			return nil, e
		}
		if names[name] {
			return nil, al.Reject(al.Conflict)
		}
		names[name] = true
		values, vok := r["values"].([]any)
		if !vok || len(values) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(values) > 128 || product > wave5Limit/len(values) {
			return nil, al.Reject(al.Limit)
		}
		seen := map[any]bool{}
		for _, v := range values {
			switch x := v.(type) {
			case string:
				if _, e := wave5Text(x, true); e != nil {
					return nil, e
				}
			case nil, bool, int64:
			default:
				return nil, al.Reject(al.Invalid)
			}
			if seen[v] {
				return nil, al.Reject(al.Conflict)
			}
			seen[v] = true
		}
		product *= len(values)
		dims = append(dims, dim{name, values})
	}
	// Last declared dimension varies fastest.
	out := wave5New()
	for i := 0; i < product; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := i
		r := al.Inputs{}
		for k := len(dims) - 1; k >= 0; k-- {
			d := dims[k]
			r[d.name] = d.values[j%len(d.values)]
			j /= len(d.values)
		}
		if e := out.add(r); e != nil {
			return nil, e
		}
	}
	return wave5Finish(ctx, out.rows)
}
func mergeSparseFragments(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave5Limit {
		return nil, al.Reject(al.Limit)
	}
	if e := wave5Cap(rows); e != nil {
		return nil, e
	}
	groups := map[string]al.Inputs{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave5Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		f, fok := r["fields"].(al.Inputs)
		if !fok {
			return nil, al.Reject(al.Invalid)
		}
		if len(f) > 128 {
			return nil, al.Reject(al.Limit)
		}
		g := groups[k]
		if g == nil {
			g = al.Inputs{}
			groups[k] = g
		}
		for name, v := range f {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if _, e := wave5Text(name, false); e != nil {
				return nil, e
			}
			if old, exists := g[name]; exists {
				if !reflect.DeepEqual(old, v) {
					return nil, al.Reject(al.Conflict)
				}
			} else {
				if len(g) >= 128 {
					return nil, al.Reject(al.Limit)
				}
				g[name] = v
			}
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := wave5New()
	for _, k := range keys {
		if e := out.add(al.Inputs{"key": k, "fields": groups[k]}); e != nil {
			return nil, e
		}
	}
	return wave5Finish(ctx, out.rows)
}
func materializeSequenceGrid(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	first, fok := in["first"].(int64)
	last, lok := in["last"].(int64)
	rows, ok := in["rows"].([]any)
	if len(in) != 3 || !fok || !lok || !ok || first > last {
		return nil, al.Reject(al.Invalid)
	}
	n := new(big.Int).Sub(big.NewInt(last), big.NewInt(first))
	n.Add(n, big.NewInt(1))
	if n.Cmp(big.NewInt(wave5Limit)) > 0 || len(rows) > wave5Limit {
		return nil, al.Reject(al.Limit)
	}
	if e := wave5Cap(rows); e != nil {
		return nil, e
	}
	values := map[int64]any{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		seq, sok := r["sequence"].(int64)
		v, vok := r["payload"]
		if !sok || !vok || seq < first || seq > last {
			return nil, al.Reject(al.Invalid)
		}
		if _, dup := values[seq]; dup {
			return nil, al.Reject(al.Conflict)
		}
		values[seq] = v
	}
	out := wave5New()
	for i := int64(0); i < n.Int64(); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		seq := first + i
		v, present := values[seq]
		if e := out.add(al.Inputs{"sequence": seq, "present": present, "payload": v}); e != nil {
			return nil, e
		}
	}
	return wave5Finish(ctx, out.rows)
}
func explodeParallelArrays(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	raw, fok := in["fields"].([]any)
	if len(in) != 2 || !ok || !fok || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave5Limit || len(raw) > 16 {
		return nil, al.Reject(al.Limit)
	}
	if e := wave5Cap(rows); e != nil {
		return nil, e
	}
	fields := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, v := range raw {
		s, e := wave5Text(v, false)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		fields = append(fields, s)
	}
	out := wave5New()
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		arrays := make([][]any, len(fields))
		n := -1
		for j, f := range fields {
			a, ok := r[f].([]any)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if n < 0 {
				n = len(a)
			} else if n != len(a) {
				return nil, al.Reject(al.Invalid)
			}
			arrays[j] = a
		}
		for j := 0; j < n; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			vals := al.Inputs{}
			for k, f := range fields {
				vals[f] = arrays[k][j]
			}
			if e := out.add(al.Inputs{"row_ordinal": int64(i), "element_ordinal": int64(j), "values": vals}); e != nil {
				return nil, e
			}
		}
	}
	return wave5Finish(ctx, out.rows)
}
func scatterByOrdinal(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	size, sok := in["size"].(int64)
	if len(in) != 2 || !ok || !sok || size < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if size > wave5Limit || len(rows) > wave5Limit {
		return nil, al.Reject(al.Limit)
	}
	if e := wave5Cap(rows); e != nil {
		return nil, e
	}
	values := map[int64]any{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		i, iok := r["ordinal"].(int64)
		v, vok := r["value"]
		if !iok || !vok || i < 0 || i >= size {
			return nil, al.Reject(al.Invalid)
		}
		if _, dup := values[i]; dup {
			return nil, al.Reject(al.Conflict)
		}
		values[i] = v
	}
	out := wave5New()
	for i := int64(0); i < size; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := values[i]
		if e := out.add(al.Inputs{"ordinal": i, "present": ok, "value": v}); e != nil {
			return nil, e
		}
	}
	return wave5Finish(ctx, out.rows)
}
func splitIntervalsByBoundaries(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["intervals"].([]any)
	raw, rok := in["boundaries"].([]any)
	if len(in) != 2 || !ok || !rok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave5Limit || len(raw) > wave5Limit {
		return nil, al.Reject(al.Limit)
	}
	cuts := make([]int64, len(raw))
	for i, v := range raw {
		x, ok := v.(int64)
		if !ok || i > 0 && x <= cuts[i-1] {
			return nil, al.Reject(al.Invalid)
		}
		cuts[i] = x
	}
	out := wave5New()
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, aok := r["start"].(int64)
		b, bok := r["end"].(int64)
		if !aok || !bok || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		j := sort.Search(len(cuts), func(j int) bool { return cuts[j] > a })
		cursor := a
		piece := int64(0)
		for j < len(cuts) && cuts[j] < b {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if e := out.add(al.Inputs{"interval_ordinal": int64(i), "piece": piece, "start": cursor, "end": cuts[j]}); e != nil {
				return nil, e
			}
			cursor = cuts[j]
			piece++
			j++
		}
		if e := out.add(al.Inputs{"interval_ordinal": int64(i), "piece": piece, "start": cursor, "end": b}); e != nil {
			return nil, e
		}
	}
	return wave5Finish(ctx, out.rows)
}
