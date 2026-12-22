package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordShapeAtoms(t *testing.T) {
	var r al.Registry
	if e := registerRecordShape(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "records."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	input := []any{al.Inputs{"a": int64(math.MaxInt64), "b": nil, "junk": "one"}, al.Inputs{"a": false, "b": "two", "junk": "two"}}
	missing := []any{al.Inputs{"a": nil}, al.Inputs{"b": "second"}}
	nested := al.Inputs{"n": int64(math.MinInt64)}
	project := func(rows []any, cols al.Inputs) al.Inputs { return al.Inputs{"rows": rows, "columns": cols} }
	drop := func(rows []any, cols []any, policy string) al.Inputs {
		return al.Inputs{"rows": rows, "columns": cols, "missing": policy}
	}
	fill := func(rows []any, defaults al.Inputs) al.Inputs { return al.Inputs{"rows": rows, "defaults": defaults} }
	tooWide := al.Inputs{}
	for k := 0; k < recordShapeMaxColumns; k++ {
		tooWide[fmt.Sprintf("col%d", k)] = int64(k)
	}
	many := make([]any, recordShapeMaxRows+1)
	for i := range many {
		many[i] = al.Inputs{}
	}
	for _, tc := range []struct {
		op   string
		in   al.Inputs
		want []any
		code al.Code
	}{
		{"project_mapping", project(input, al.Inputs{"a": "b", "b": "a", "copy": "a"}), []any{al.Inputs{"a": nil, "b": int64(math.MaxInt64), "copy": int64(math.MaxInt64)}, al.Inputs{"a": "two", "b": false, "copy": false}}, ""},
		{"project_mapping", project(missing, al.Inputs{"x": "a"}), nil, al.Invalid},
		{"project_mapping", project([]any{}, al.Inputs{"x": "a"}), []any{}, ""},
		{"project_mapping", project(input, al.Inputs{"x": false}), nil, al.Invalid},
		{"project_mapping", project(input, al.Inputs{"": "a"}), nil, al.Invalid},
		{"drop_columns", drop(input, []any{"b", "junk"}, "error"), []any{al.Inputs{"a": int64(math.MaxInt64)}, al.Inputs{"a": false}}, ""},
		{"drop_columns", drop(missing, []any{"a"}, "ignore"), []any{al.Inputs{}, al.Inputs{"b": "second"}}, ""},
		{"drop_columns", drop(missing, []any{"a"}, "error"), nil, al.Invalid},
		{"drop_columns", drop(input, []any{"a", "a"}, "ignore"), nil, al.Invalid},
		{"drop_columns", drop(input, []any{"a"}, "implicit"), nil, al.Invalid},
		{"fill_missing", fill(missing, al.Inputs{"a": nested, "b": nil}), []any{al.Inputs{"a": nil, "b": nil}, al.Inputs{"a": nested, "b": "second"}}, ""},
		{"fill_missing", fill(input, al.Inputs{"a": nil, "b": false}), input, ""},
		{"fill_missing", fill(input, al.Inputs{}), nil, al.Invalid},
		{"fill_missing", fill(input, al.Inputs{strings.Repeat("a", 257): nil}), nil, al.Limit},
		{"fill_missing", fill(many, al.Inputs{"a": nil}), nil, al.Limit},
		{"fill_missing", fill([]any{tooWide}, al.Inputs{"new": nil}), nil, al.Limit},
		{"fill_missing", fill(many[:2], al.Inputs{"new": strings.Repeat("z", recordShapeMaxOutputBytes/2)}), nil, al.Limit},
	} {
		got, e := call(tc.op, tc.in)
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s want %s got %T (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
	if len(input[0].(al.Inputs)) != 3 || len(missing[0].(al.Inputs)) != 1 || !reflect.DeepEqual(input[0].(al.Inputs)["a"], int64(math.MaxInt64)) {
		t.Fatal("snapshot was mutated")
	}
}

func TestExpandArrayFieldPreservesCorrelationAndOrder(t *testing.T) {
	invoke := func(rows []any, item string) (any, error) {
		return (al.Compiler{Atoms: Registry().Snapshot()}).Invoke(context.Background(), "records.expand_array_field@1.0.0",
			al.Inputs{"rows": rows, "field": "images", "item_field": item, "index_field": "position"}, al.Limits{})
	}
	joined := []any{al.Inputs{"id": "A", "images": []any{"alpha", nil}},
		al.Inputs{"id": "B", "images": []any{}}, al.Inputs{"id": "C", "images": []any{al.Inputs{"nested": int64(math.MaxInt64)}}}}
	want := []any{al.Inputs{"id": "A", "image": "alpha", "position": int64(0)},
		al.Inputs{"id": "A", "image": nil, "position": int64(1)},
		al.Inputs{"id": "C", "image": al.Inputs{"nested": int64(math.MaxInt64)}, "position": int64(0)}}
	got, err := invoke(joined, "image")
	if err != nil || !reflect.DeepEqual(got, want) || len(joined[0].(al.Inputs)["images"].([]any)) != 2 {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		row  al.Inputs
		item string
		code al.Code
	}{
		{al.Inputs{"id": "A"}, "image", al.Invalid},
		{al.Inputs{"images": nil}, "image", al.Invalid},
		{al.Inputs{"images": []any{}, "position": nil}, "image", al.Invalid},
		{al.Inputs{"images": []any{}}, "position", al.Invalid},
		{al.Inputs{"images": make([]any, recordShapeMaxRows+1)}, "image", al.Limit},
		{al.Inputs{"images": []any{strings.Repeat("a", 300000), strings.Repeat("b", 300000), strings.Repeat("c", 300000), strings.Repeat("d", 300000)}}, "image", al.Limit},
	} {
		got, err := invoke([]any{tc.row}, tc.item)
		if got != nil || !al.Is(err, tc.code) {
			t.Fatal(tc.code, err)
		}
	}
}
