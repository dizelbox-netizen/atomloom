package std_test

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestDataQualityDiagnostics(t *testing.T) {
	row := func(i int, field, code string) al.Inputs {
		return al.Inputs{"row": int64(i), "field": field, "code": code}
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	table := []any{al.Inputs{"id": "one", "state": "new", "qty": int64(2)}, al.Inputs{"id": "one", "state": "new", "qty": "2"},
		al.Inputs{"id": "one", "state": "held", "qty": nil}, al.Inputs{"id": "\u00a0", "extra": true}, al.Inputs{"id": int64(1)}}
	d := row(1, "", "duplicate_key")
	d["first_row"] = int64(0)
	t1 := row(1, "qty", "type_mismatch")
	t1["expected"] = "int64"
	t1["actual"] = "string"
	t2 := row(2, "qty", "type_mismatch")
	t2["expected"] = "int64"
	t2["actual"] = "null"
	refs := []any{al.Inputs{"key": "one"}, al.Inputs{"key": "1"}}
	for _, tc := range []struct {
		op   string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"column_profile", al.Inputs{"rows": table, "field": "qty"}, al.Inputs{
			"rows": int64(5), "missing": int64(2), "null": int64(1), "blank": int64(0), "scalar_distinct": int64(2),
			"kinds": al.Inputs{"int64": int64(1), "string": int64(1), "bool": int64(0), "array": int64(0), "object": int64(0)}}, ""},
		{"column_profile", al.Inputs{"rows": table, "field": " "}, nil, al.Invalid},
		{"required_fields", al.Inputs{"rows": table, "fields": []any{"qty", "id"}}, []any{row(2, "qty", "null"), row(3, "id", "blank"), row(3, "qty", "missing"), row(4, "qty", "missing")}, ""},
		{"required_fields", al.Inputs{"rows": table, "fields": []any{"id", "id"}}, nil, al.Invalid},
		{"column_types", al.Inputs{"rows": table, "schema": al.Inputs{"qty": "int64"}}, []any{t1, t2}, ""},
		{"column_types", al.Inputs{"rows": table, "schema": al.Inputs{"qty": "integerish"}}, nil, al.Invalid},
		{"unexpected_columns", al.Inputs{"rows": table, "fields": []any{"state", "qty", "id"}}, []any{row(3, "extra", "unexpected")}, ""},
		{"unexpected_columns", al.Inputs{"rows": table, "fields": []any{}}, nil, al.Invalid},
		{"duplicate_keys", al.Inputs{"rows": table, "fields": []any{"state", "id"}}, []any{d, row(3, "id", "blank"), row(3, "state", "missing"), row(4, "state", "missing")}, ""},
		{"duplicate_keys", al.Inputs{"rows": table, "fields": []any{1}}, nil, al.Invalid},
		{"referential_integrity", al.Inputs{"rows": table, "field": "id", "reference": refs, "reference_field": "key"},
			[]any{row(3, "id", "blank"), row(4, "id", "unmatched_reference")}, ""},
		{"referential_integrity", al.Inputs{"rows": table, "field": "id", "reference": []any{refs[0], refs[0]}, "reference_field": "key"}, nil, al.Conflict},
		{"referential_integrity", al.Inputs{"rows": table, "field": "id", "reference": []any{al.Inputs{}}, "reference_field": "key"}, nil, al.Invalid},
	} {
		t.Run(tc.op+string(tc.code), func(t *testing.T) {
			out, err := c.Invoke(context.Background(), "quality."+tc.op+"@1.0.0", tc.in, al.Limits{})
			if tc.code != "" {
				if !al.Is(err, tc.code) {
					t.Fatalf("want %s got %v", tc.code, err)
				}
			} else if err != nil || !reflect.DeepEqual(out, tc.want) {
				t.Fatalf("want %#v got %#v (%v)", tc.want, out, err)
			}
		})
	}
}

func TestDataQualityIssueLimit(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	rows := make([]any, 4097)
	for i := range rows {
		rows[i] = al.Inputs{}
	}
	_, err := c.Invoke(context.Background(), "quality.required_fields@1.0.0", al.Inputs{"rows": rows, "fields": []any{"id"}}, al.Limits{})
	if !al.Is(err, al.Limit) {
		t.Fatal(err)
	}
}

func TestQualityIntRangeIssues(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	call := func(rows []any, field string, lo, hi int64) (any, error) {
		return c.Invoke(context.Background(), "quality.int_range_issues@1.0.0",
			al.Inputs{"rows": rows, "field": field, "min": lo, "max": hi}, al.Limits{Bytes: 4 << 20})
	}
	const f = "reading.raw"
	input := []any{
		al.Inputs{f: int64(10)}, al.Inputs{f: int64(20)}, al.Inputs{f: int64(9)},
		al.Inputs{f: int64(21)}, al.Inputs{}, al.Inputs{f: nil}, al.Inputs{f: "14"},
		al.Inputs{f: true}, al.Inputs{f: al.Inputs{"ignored": int64(100)}},
		al.Inputs{f: []any{int64(15)}},
	}
	want := []any{}
	for j, code := range []string{"below_min", "above_max", "missing", "null", "type_mismatch", "type_mismatch", "type_mismatch", "type_mismatch"} {
		want = append(want, al.Inputs{"row": int64(j + 2), "field": f, "code": code})
	}
	if got, err := call(input, f, 10, 20); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v (%v); want %v", got, err, want)
	}
	extreme := []any{al.Inputs{f: int64(math.MinInt64)}, al.Inputs{f: int64(math.MaxInt64)}}
	if got, err := call(extreme, f, math.MinInt64, math.MaxInt64); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("full interval: %v (%v)", got, err)
	}
	if got, err := call(extreme[:1], f, math.MinInt64, math.MinInt64); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("singleton: %v (%v)", got, err)
	}
	if got, err := call([]any{}, f, 20, 10); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("inverted: %v (%v)", got, err)
	}
	if got, err := call([]any{}, " ", 0, 1); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("blank field: %v (%v)", got, err)
	}
	missing := make([]any, 4097)
	for i := range missing {
		missing[i] = al.Inputs{}
	}
	if got, err := call(missing, f, 0, 0); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("too many findings: %v (%v)", got, err)
	}
}
