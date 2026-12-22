package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordPivotAtoms(t *testing.T) {
	var r al.Registry
	if e := registerRecordPivot(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, rows, keys, fields []any) (any, error) {
		return c.Invoke(context.Background(), "records."+op+"@1.0.0", al.Inputs{"rows": rows, "keys": keys, "fields": fields}, al.Limits{Bytes: 4 << 20})
	}
	keys, fields := []any{"id", "active"}, []any{"notes", "count"}
	wide := func(id, flag, notes, count any) al.Inputs {
		return al.Inputs{"id": id, "active": flag, "notes": notes, "count": count}
	}
	long := func(tuple []any, field string, value any) al.Inputs {
		return al.Inputs{"key": tuple, "field": field, "value": value}
	}
	nested := al.Inputs{"data": []any{nil, int64(math.MinInt64)}}
	a := wide(int64(1), true, nested, int64(math.MaxInt64))
	b := wide("1", true, "text", nil)
	d := wide(nil, false, nil, int64(0))
	got, e := call("unpivot_fields", []any{a, b, d}, keys, fields)
	first, second, third := []any{int64(1), true}, []any{"1", true}, []any{nil, false}
	want := []any{long(first, "notes", nested), long(first, "count", int64(math.MaxInt64)), long(second, "notes", "text"), long(second, "count", nil), long(third, "notes", nil), long(third, "count", int64(0))}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	round, e := call("pivot_fields", got.([]any), keys, fields)
	if e != nil || !reflect.DeepEqual(round, []any{a, b, d}) {
		t.Fatal(round, e)
	}
	reordered := []any{want[3], want[5], want[1], want[2], want[4], want[0]}
	round, e = call("pivot_fields", reordered, keys, fields)
	if e != nil || !reflect.DeepEqual(round, []any{b, d, a}) {
		t.Fatal(round, e)
	}
	extra := wide("extra", false, "ok", int64(1))
	extra["ignore"] = "not selected"
	s, e := call("unpivot_fields", []any{extra}, keys, fields)
	if e != nil {
		t.Fatal(e)
	}
	round, e = call("pivot_fields", s.([]any), keys, fields)
	if e != nil || len(round.([]any)[0].(al.Inputs)) != 4 || len(extra) != 5 {
		t.Fatal(round, e)
	}
	many := make([]any, recordPivotMaxWide+1)
	for i := range many {
		many[i] = wide(int64(i), false, nil, nil)
	}
	for _, tc := range []struct {
		op                       string
		rows, keys, fields, want []any
		code                     al.Code
	}{
		{"unpivot_fields", []any{}, keys, fields, []any{}, ""},
		{"pivot_fields", []any{}, keys, fields, []any{}, ""},
		{"unpivot_fields", []any{a, a}, keys, fields, nil, al.Conflict},
		{"unpivot_fields", []any{al.Inputs{"id": int64(1), "active": true, "count": nil}}, keys, fields, nil, al.Invalid},
		{"unpivot_fields", []any{al.Inputs{"notes": nil, "active": true, "count": nil}}, keys, fields, nil, al.Invalid},
		{"unpivot_fields", []any{wide(al.Inputs{}, true, nil, nil)}, keys, fields, nil, al.Invalid},
		{"unpivot_fields", []any{wide(strings.Repeat("x", recordPivotMaxKeyString+1), false, nil, nil)}, keys, fields, nil, al.Limit},
		{"unpivot_fields", many, keys, fields, nil, al.Limit},
		{"unpivot_fields", []any{a}, keys, []any{"notes", "id"}, nil, al.Invalid},
		{"unpivot_fields", []any{a}, keys, []any{"notes", "notes"}, nil, al.Invalid},
		{"pivot_fields", append(append([]any{}, want...), want[3]), keys, fields, nil, al.Conflict},
		{"pivot_fields", want[:5], keys, fields, nil, al.Invalid},
		{"pivot_fields", []any{long(first, "extra", nil)}, keys, fields, nil, al.Invalid},
		{"pivot_fields", []any{long([]any{true}, "notes", nil)}, keys, fields, nil, al.Invalid},
		{"pivot_fields", []any{al.Inputs{"key": first, "field": "notes", "unknown": nil}}, keys, fields, nil, al.Invalid},
		{"pivot_fields", []any{long(first, "notes", strings.Repeat("x", recordPivotMaxOutput)), long(first, "count", nil)}, keys, fields, nil, al.Limit},
	} {
		got, e := call(tc.op, tc.rows, tc.keys, tc.fields)
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatalf("%s: want %s; got %T (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: want %v; got %v (%v)", tc.op, tc.want, got, e)
		}
	}
}
