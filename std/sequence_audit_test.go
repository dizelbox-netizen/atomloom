package std

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSequenceAuditAtoms(t *testing.T) {
	var r al.Registry
	if e := registerSequenceAudit(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op, field string, rows []any, first, last int64) (any, error) {
		return c.Invoke(context.Background(), "records."+op+"@1.0.0", al.Inputs{"rows": rows, "field": field, "first": first, "last": last}, al.Limits{Bytes: 4 << 20})
	}
	const lo = int64(math.MinInt64)
	const hi = int64(math.MaxInt64)
	record := func(n int64) al.Inputs {
		return al.Inputs{"seq": n, "value": al.Inputs{"b": []any{nil, hi}, "a": false}}
	}
	gap := func(a, b int64) al.Inputs { return al.Inputs{"first": a, "last": b} }
	input := []any{record(6), record(-2), record(2), record(2), record(-1)}
	wantRows := []any{record(-2), record(-1), record(2), record(6)}
	ordered, e := call("sequence_dedup", "seq", input, -2, 6)
	if e != nil || !reflect.DeepEqual(ordered, wantRows) {
		t.Fatal(ordered, e)
	}
	gaps, e := call("sequence_gaps", "seq", ordered.([]any), -2, 6)
	if e != nil || !reflect.DeepEqual(gaps, []any{gap(0, 1), gap(3, 5)}) {
		t.Fatal(gaps, e)
	}
	empty := []any{}
	for _, tc := range []struct {
		op, field   string
		rows        []any
		first, last int64
		want        []any
		code        al.Code
	}{
		{"sequence_gaps", "seq", input, -2, 6, nil, al.Conflict},
		{"sequence_dedup", "seq", []any{record(2), al.Inputs{"seq": int64(2), "value": nil}}, 2, 2, nil, al.Conflict},
		{"sequence_dedup", "seq", empty, lo, hi, empty, ""},
		{"sequence_gaps", "seq", empty, lo, hi, []any{gap(lo, hi)}, ""},
		{"sequence_gaps", "seq", []any{record(hi), record(lo)}, lo, hi, []any{gap(lo+1, hi-1)}, ""},
		{"sequence_gaps", "seq", []any{record(lo + 1), record(hi - 1)}, lo, hi, []any{gap(lo, lo), gap(lo+2, hi-2), gap(hi, hi)}, ""},
		{"sequence_gaps", "seq", []any{record(hi)}, hi, hi, empty, ""},
		{"sequence_gaps", "seq", []any{record(lo)}, lo, lo, empty, ""},
		{"sequence_gaps", "seq", []any{record(3), record(1), record(2)}, 1, 3, empty, ""},
		{"sequence_gaps", "seq", []any{record(0)}, 1, 3, nil, al.Invalid},
		{"sequence_gaps", "seq", []any{record(4)}, 1, 3, nil, al.Invalid},
		{"sequence_dedup", "seq", []any{al.Inputs{"seq": "1"}}, 1, 3, nil, al.Invalid},
		{"sequence_dedup", "seq", []any{al.Inputs{"seq": nil}}, 1, 3, nil, al.Invalid},
		{"sequence_dedup", "seq", []any{al.Inputs{}}, 1, 3, nil, al.Invalid},
		{"sequence_gaps", "seq", empty, 1, 0, nil, al.Invalid},
		{"sequence_gaps", "", empty, 0, 0, nil, al.Invalid},
		{"sequence_gaps", strings.Repeat("f", 257), empty, 0, 0, nil, al.Limit},
		{"sequence_gaps", "seq", slices.Repeat([]any{record(2)}, sequenceAuditMaxRows+1), 0, 3, nil, al.Limit},
		{"sequence_dedup", "seq", []any{al.Inputs{"seq": int64(1), "text": strings.Repeat("p", sequenceAuditMaxOutput)}}, 0, 3, nil, al.Limit},
	} {
		got, e := call(tc.op, tc.field, tc.rows, tc.first, tc.last)
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatalf("%s want %s got %T (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
	if !reflect.DeepEqual(input[0], record(6)) {
		t.Fatal("input was reordered")
	}
}
