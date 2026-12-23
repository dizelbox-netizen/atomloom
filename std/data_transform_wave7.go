package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"
)

const wave7Limit = 4096
const wave7Wire = 1 << 20

func registerDataTransformWave7(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.gather_ordinal_plan", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "ordinals": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: gatherOrdinalPlan},
		{Descriptor: al.Spec{Name: "records.partition_ordinal_mask", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "mask": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: partitionOrdinalMask},
		{Descriptor: al.Spec{Name: "records.compress_equal_runs", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: compressEqualRuns},
		{Descriptor: al.Spec{Name: "records.expand_equal_runs", Version: "1.0.0", Inputs: al.Ports{"runs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: expandEqualRuns},
		{Descriptor: al.Spec{Name: "records.partition_by_time_boundaries_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String, "boundaries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: partitionTimeBoundaries},
		{Descriptor: al.Spec{Name: "records.to_sparse_columns", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fields": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: toSparseColumns},
		{Descriptor: al.Spec{Name: "records.from_sparse_columns", Version: "1.0.0", Inputs: al.Ports{"table": al.Object}, Output: al.Records, Effect: al.Pure}, Apply: fromSparseColumns},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave7Text(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave7Cap(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > wave7Wire {
		return al.Reject(al.Limit)
	}
	return nil
}
func wave7Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := wave7Cap(v); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave7Records(v any) ([]any, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave7Limit {
		return nil, al.Reject(al.Limit)
	}
	for _, r := range rows {
		if _, ok := r.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return rows, nil
}

type wave7Out struct {
	rows []any
	size int
}

func wave7New() *wave7Out { return &wave7Out{rows: make([]any, 0), size: 2} }
func (o *wave7Out) add(v any) error {
	if len(o.rows) >= wave7Limit {
		return al.Reject(al.Limit)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	o.size += len(b)
	if len(o.rows) > 0 {
		o.size++
	}
	if o.size > wave7Wire {
		return al.Reject(al.Limit)
	}
	o.rows = append(o.rows, v)
	return nil
}
func gatherOrdinalPlan(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave7Records(in["rows"])
	if e != nil {
		return nil, e
	}
	ord, ok := in["ordinals"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(ord) > wave7Limit {
		return nil, al.Reject(al.Limit)
	}
	if e := wave7Cap(rows); e != nil {
		return nil, e
	}
	out := wave7New()
	for i, raw := range ord {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j, ok := raw.(int64)
		if !ok || j < 0 || j >= int64(len(rows)) {
			return nil, al.Reject(al.Invalid)
		}
		if e := out.add(al.Inputs{"draw_ordinal": int64(i), "source_ordinal": j, "row": rows[j]}); e != nil {
			return nil, e
		}
	}
	return wave7Finish(ctx, out.rows)
}
func partitionOrdinalMask(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave7Records(in["rows"])
	if e != nil {
		return nil, e
	}
	mask, ok := in["mask"].([]any)
	if !ok || len(mask) != len(rows) {
		return nil, al.Reject(al.Invalid)
	}
	if e := wave7Cap(rows); e != nil {
		return nil, e
	}
	selected, rejected := wave7New(), wave7New()
	for i, v := range mask {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b, ok := v.(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		target := rejected
		if b {
			target = selected
		}
		if e := target.add(al.Inputs{"ordinal": int64(i), "row": rows[i]}); e != nil {
			return nil, e
		}
	}
	return wave7Finish(ctx, al.Inputs{"selected": selected.rows, "rejected": rejected.rows})
}
func compressEqualRuns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave7Records(in["rows"])
	if e != nil {
		return nil, e
	}
	if e := wave7Cap(rows); e != nil {
		return nil, e
	}
	out := wave7New()
	for i := 0; i < len(rows); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := i + 1
		for j < len(rows) && reflect.DeepEqual(rows[i], rows[j]) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			j++
		}
		if e := out.add(al.Inputs{"count": int64(j - i), "row": rows[i]}); e != nil {
			return nil, e
		}
		i = j
	}
	return wave7Finish(ctx, out.rows)
}
func expandEqualRuns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	runs, e := wave7Records(in["runs"])
	if e != nil {
		return nil, e
	}
	if e := wave7Cap(runs); e != nil {
		return nil, e
	}
	out := wave7New()
	var previous al.Inputs
	for _, raw := range runs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		run := raw.(al.Inputs)
		if len(run) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		count, cok := run["count"].(int64)
		row, rok := run["row"].(al.Inputs)
		if !cok || !rok || count <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		if count > int64(wave7Limit-len(out.rows)) {
			return nil, al.Reject(al.Limit)
		}
		if previous != nil && reflect.DeepEqual(previous, row) {
			return nil, al.Reject(al.Invalid)
		}
		previous = row
		for j := int64(0); j < count; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if e := out.add(row); e != nil {
				return nil, e
			}
		}
	}
	return wave7Finish(ctx, out.rows)
}
func partitionTimeBoundaries(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave7Records(in["rows"])
	if e != nil {
		return nil, e
	}
	if e := wave7Cap(rows); e != nil {
		return nil, e
	}
	field, e := wave7Text(in["field"])
	if e != nil {
		return nil, e
	}
	raw, ok := in["boundaries"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) >= wave7Limit {
		return nil, al.Reject(al.Limit)
	}
	cuts := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || i > 0 && n <= cuts[i-1] {
			return nil, al.Reject(al.Invalid)
		}
		cuts[i] = n
	}
	buckets := make([][]any, len(cuts)+1)
	for i := range buckets {
		buckets[i] = make([]any, 0)
	}
	for i, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t, ok := r.(al.Inputs)[field].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		j := sort.Search(len(cuts), func(j int) bool { return cuts[j] > t })
		buckets[j] = append(buckets[j], al.Inputs{"ordinal": int64(i), "row": r})
	}
	out := wave7New()
	for i, b := range buckets {
		var start, end any
		if i > 0 {
			start = cuts[i-1]
		}
		if i < len(cuts) {
			end = cuts[i]
		}
		if e := out.add(al.Inputs{"bucket": int64(i), "start": start, "end": end, "rows": b}); e != nil {
			return nil, e
		}
	}
	return wave7Finish(ctx, out.rows)
}
func toSparseColumns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave7Records(in["rows"])
	if e != nil {
		return nil, e
	}
	if e := wave7Cap(rows); e != nil {
		return nil, e
	}
	raw, ok := in["fields"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	cols := make([]any, 0, len(raw))
	cells := 0
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		name, e := wave7Text(v)
		if e != nil {
			return nil, e
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		indices, values := make([]any, 0), make([]any, 0)
		for i, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if x, ok := raw.(al.Inputs)[name]; ok {
				cells++
				if cells > 65536 {
					return nil, al.Reject(al.Limit)
				}
				indices = append(indices, int64(i))
				values = append(values, x)
			}
		}
		cols = append(cols, al.Inputs{"field": name, "ordinals": indices, "values": values})
	}
	return wave7Finish(ctx, al.Inputs{"row_count": int64(len(rows)), "columns": cols})
}
func fromSparseColumns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	table, ok := in["table"].(al.Inputs)
	if !ok || len(table) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	if e := wave7Cap(table); e != nil {
		return nil, e
	}
	n, nok := table["row_count"].(int64)
	raw, rok := table["columns"].([]any)
	if !nok || !rok || n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if n > wave7Limit || len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	rows := make([]any, int(n))
	for i := range rows {
		rows[i] = al.Inputs{}
	}
	seen := map[string]bool{}
	cells := 0
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c, ok := v.(al.Inputs)
		if !ok || len(c) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, e := wave7Text(c["field"])
		if e != nil {
			return nil, e
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		ord, ook := c["ordinals"].([]any)
		vals, vok := c["values"].([]any)
		if !ook || !vok || len(ord) != len(vals) {
			return nil, al.Reject(al.Invalid)
		}
		cells += len(ord)
		if cells > 65536 {
			return nil, al.Reject(al.Limit)
		}
		previous := int64(-1)
		for i, v := range ord {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			j, ok := v.(int64)
			if !ok || j <= previous || j < 0 || j >= n {
				return nil, al.Reject(al.Invalid)
			}
			rows[j].(al.Inputs)[name] = vals[i]
			previous = j
		}
	}
	return wave7Finish(ctx, rows)
}
