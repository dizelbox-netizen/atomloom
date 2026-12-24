package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func w85TI(v ...int64) []any {
	o := make([]any, len(v))
	for i, x := range v {
		o[i] = x
	}
	return o
}
func w85TA(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w85TE(c []any, v any) al.Inputs { return al.Inputs{"coordinate": c, "value": v} }
func TestTensorWave85(t *testing.T) {
	a, i := w85TA, w85TI
	l := al.Inputs{"shape": i(2, 2), "labels": a("x", "k"), "values": i(1, 2, 3, 4)}
	r := al.Inputs{"shape": i(2, 2), "labels": a("k", "y"), "values": i(5, 6, 7, 8)}
	ls := al.Inputs{"shape": i(2, 2), "labels": a("x", "k"), "entries": a(w85TE(i(0, 0), int64(1)), w85TE(i(1, 1), int64(4)))}
	rs := al.Inputs{"shape": i(2, 2), "labels": a("k", "y"), "entries": a(w85TE(i(0, 1), int64(6)), w85TE(i(1, 0), int64(7)))}
	for _, c := range []struct {
		fn    func(context.Context, al.Inputs) (any, error)
		in    al.Inputs
		field string
		want  any
	}{
		{w85Audit, al.Inputs{"shape": i(2, 2), "strides": i(0, 1), "offset": int64(0), "storage_count": int64(2)}, "alias", al.Inputs{"first": i(0, 0), "second": i(1, 0), "storage_index": int64(0)}},
		{w85Materialize, al.Inputs{"shape": i(2, 2), "strides": i(-2, 1), "offset": int64(2), "storage": i(10, 11, 12, 13)}, "values", a("12", "13", "10", "11")},
		{w85Dense, al.Inputs{"left": l, "right": r, "output_labels": a("x", "y")}, "values", a("19", "22", "43", "50")},
		{w85Coalesce, al.Inputs{"shape": i(2, 2), "entries": a(w85TE(i(0, 1), int64(1)), w85TE(i(0, 1), int64(-1)))}, "entries", a()},
		{w85Sparse, al.Inputs{"left": ls, "right": rs, "output_labels": a("x", "y")}, "entries", a(w85TE(i(0, 1), "6"), w85TE(i(1, 0), "28"))},
		{w85Chunks, al.Inputs{"shape": i(3), "chunk_shape": i(2), "halo": i(1)}, "chunks", a(al.Inputs{"core_start": i(0), "core_end": i(2), "halo_start": i(0), "halo_end": i(3)}, al.Inputs{"core_start": i(2), "core_end": i(3), "halo_start": i(1), "halo_end": i(3)})},
		{w85Stitch, al.Inputs{"shape": i(2), "chunks": a(al.Inputs{"start": i(1), "end": i(2), "values": i(3)}, al.Inputs{"start": i(0), "end": i(1), "values": i(2)})}, "values", a("2", "3")},
		{w85Scatter, al.Inputs{"shape": i(2), "entries": a(w85TE(i(1), int64(-4)), w85TE(i(1), int64(-2))), "reducer": "max"}, "values", a(nil, "-2")},
		{w85Scan, al.Inputs{"shape": i(2, 2), "values": i(9223372036854775807, 2, 9223372036854775807, 4), "axis": int64(0)}, "values", a("9223372036854775807", "2", "18446744073709551614", "6")},
		{w85Ragged, al.Inputs{"offsets": i(0, 0, 2), "values": i(-3, 8), "reducer": "min"}, "values", a(nil, "-3")},
		{w85Rects, al.Inputs{"shape": i(2, 2), "values": i(1, 2, 3, 4), "queries": a(al.Inputs{"start": i(0, 1), "end": i(2, 2)})}, "sums", a("6")},
	} {
		v, e := c.fn(context.Background(), c.in)
		if e != nil || !reflect.DeepEqual(v.(al.Inputs)[c.field], c.want) {
			t.Fatalf("%s: %v %v, want %v", c.field, v, e, c.want)
		}
	}
}
func TestTensorWave85Refusals(t *testing.T) {
	for _, c := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w85Materialize, al.Inputs{"shape": w85TI(2), "strides": w85TI(9223372036854775807), "offset": int64(1), "storage": w85TI(1, 2)}},
		{w85Stitch, al.Inputs{"shape": w85TI(2), "chunks": w85TA(al.Inputs{"start": w85TI(0), "end": w85TI(2), "values": w85TI(1, 2)}, al.Inputs{"start": w85TI(1), "end": w85TI(2), "values": w85TI(3)})}},
		{w85Ragged, al.Inputs{"offsets": w85TI(0, 2, 1), "values": w85TI(1), "reducer": "sum"}},
		{w85Scatter, al.Inputs{"shape": w85TI(1), "entries": w85TA(w85TE(w85TI(0), int64(1)), w85TE(w85TI(0), int64(2))), "reducer": "error"}},
	} {
		if _, e := c.fn(context.Background(), c.in); e == nil {
			t.Fatal("expected refusal")
		}
	}
}
