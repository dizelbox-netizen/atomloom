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

func observedSchemaTestCompiler(t *testing.T) al.Compiler {
	t.Helper()
	var r al.Registry
	if e := registerObservedSchema(&r); e != nil {
		t.Fatal(e)
	}
	return al.Compiler{Atoms: r.Snapshot()}
}

func schemaProfile(name string, rows, present int64, kinds al.Inputs) al.Inputs {
	return al.Inputs{"field": name, "rows": rows, "present": present, "missing": rows - present, "kinds": kinds}
}

func TestObservedSchemaExactPresenceAndTypeSets(t *testing.T) {
	c := observedSchemaTestCompiler(t)
	ctx := context.Background()
	b := []any{
		al.Inputs{"z": nil, "label": "discarded value", "sample": int64(math.MinInt64), "gone": al.Inputs{"nested": false}, "constant": true},
		al.Inputs{"sample": int64(math.MaxInt64), "constant": false, "mixed": al.Inputs{"a": int64(1)}},
		al.Inputs{"z": nil, "sample": int64(0), "constant": false, "mixed": []any{al.Inputs{"a": int64(1)}}},
	}
	a := []any{
		al.Inputs{"z": nil, "label": "again", "sample": "not coerced", "constant": false, "mixed": al.Inputs{}, "new": true},
		al.Inputs{"z": false, "constant": false, "mixed": []any{}, "new": true},
	}
	n := func(k string, v int64) al.Inputs { return al.Inputs{k: v} }
	out, e := c.Invoke(ctx, "quality.observed_schema@1.0.0", al.Inputs{"rows": b}, al.Limits{})
	wantProfile := []any{
		schemaProfile("constant", 3, 3, n("bool", 3)),
		schemaProfile("gone", 3, 1, n("object", 1)),
		schemaProfile("label", 3, 1, n("string", 1)),
		schemaProfile("mixed", 3, 2, al.Inputs{"array": int64(1), "object": int64(1)}),
		schemaProfile("sample", 3, 3, n("int64", 3)),
		schemaProfile("z", 3, 2, n("null", 2)),
	}
	if e != nil || !reflect.DeepEqual(out, wantProfile) {
		t.Fatalf("got %#v %v", out, e)
	}
	diff, e := c.Invoke(ctx, "quality.compare_observed_schema@1.0.0", al.Inputs{"before": b, "after": a}, al.Limits{})
	row := func(field, status string, changes []any, before, after any) al.Inputs {
		return al.Inputs{"field": field, "status": status, "changes": changes, "before": before, "after": after}
	}
	wantDiff := []any{
		row("gone", "removed", []any{}, wantProfile[1], nil),
		row("mixed", "changed", []any{"presence"}, wantProfile[3], schemaProfile("mixed", 2, 2, al.Inputs{"object": int64(1), "array": int64(1)})),
		row("new", "added", []any{}, nil, schemaProfile("new", 2, 2, n("bool", 2))),
		row("sample", "changed", []any{"presence", "kinds"}, wantProfile[4], schemaProfile("sample", 2, 1, n("string", 1))),
		row("z", "changed", []any{"presence", "kinds"}, wantProfile[5], schemaProfile("z", 2, 2, al.Inputs{"null": int64(1), "bool": int64(1)})),
	}
	if e != nil || !reflect.DeepEqual(diff, wantDiff) {
		t.Fatalf("diff %#v %v", diff, e)
	}
	// Different frequencies (including explicitly null frequencies) are not
	// drift as long as kinds and required/optional flags are identical.
	b = []any{al.Inputs{"x": nil}, al.Inputs{"x": int64(1)}}
	a = []any{al.Inputs{"x": int64(12)}, al.Inputs{"x": nil}, al.Inputs{"x": nil}}
	diff, e = c.Invoke(ctx, "quality.compare_observed_schema@1.0.0", al.Inputs{"before": b, "after": a}, al.Limits{})
	if e != nil || !reflect.DeepEqual(diff, []any{}) {
		t.Fatalf("frequency-only difference %#v %v", diff, e)
	}
	out, e = c.Invoke(ctx, "quality.observed_schema@1.0.0", al.Inputs{"rows": []any{}}, al.Limits{})
	if e != nil || !reflect.DeepEqual(out, []any{}) {
		t.Fatalf("empty schema %#v %v", out, e)
	}
}

func TestObservedSchemaBounds(t *testing.T) {
	c := observedSchemaTestCompiler(t)
	ctx := context.Background()
	call := func(rows []any) (any, error) {
		return c.Invoke(ctx, "quality.observed_schema@1.0.0", al.Inputs{"rows": rows}, al.Limits{})
	}
	wide := func(prefix string, n int) al.Inputs {
		out := al.Inputs{}
		for i := 0; i < n; i++ {
			out[fmt.Sprintf("%s-%d", prefix, i)] = nil
		}
		return out
	}
	many := make([]any, observedSchemaRows+1)
	for i := range many {
		many[i] = al.Inputs{}
	}
	tooManyCells := make([]any, observedSchemaCells/observedSchemaRowFields+1)
	for i := range tooManyCells {
		tooManyCells[i] = wide("c", observedSchemaRowFields)
	}
	for _, tc := range []struct {
		rows []any
		code al.Code
	}{
		{[]any{al.Inputs{"": true}}, al.Invalid},
		{[]any{al.Inputs{strings.Repeat("x", observedSchemaFieldBytes+1): true}}, al.Limit},
		{[]any{wide("a", observedSchemaRowFields+1)}, al.Limit},
		{[]any{wide("a", 128), wide("b", 128), wide("c", 1)}, al.Limit},
		{many, al.Limit},
		{tooManyCells, al.Limit},
	} {
		out, e := call(tc.rows)
		if out != nil || !al.Is(e, tc.code) {
			t.Fatalf("want %s got %T %v", tc.code, out, e)
		}
	}
	out, e := c.Invoke(ctx, "quality.compare_observed_schema@1.0.0", al.Inputs{
		"before": []any{wide("a", 128), wide("b", 128)},
		"after":  []any{wide("c", 1)},
	}, al.Limits{})
	if out != nil || !al.Is(e, al.Limit) {
		t.Fatalf("union cap %T %v", out, e)
	}
}
