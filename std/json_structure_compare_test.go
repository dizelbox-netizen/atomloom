package std

import (
	"context"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONStructureComparisonFiniteOracle(t *testing.T) {
	object := func(fields al.Inputs, required []any, extra bool) al.Inputs {
		return al.Inputs{"type": "object", "fields": fields, "required": required, "allow_extra": extra}
	}
	intRule := al.Inputs{"type": "int64"}
	bases := []al.Inputs{
		{"type": "null"}, {"type": "int64"}, {"type": "int64", "nullable": true}, {"type": "string"}, {"type": "bool"},
		{"type": "array", "items": intRule}, {"type": "array", "items": al.Inputs{"type": "string"}},
		object(al.Inputs{"x": intRule}, []any{"x"}, false),
		object(al.Inputs{"x": intRule}, []any{}, true),
	}
	var schemas []al.Inputs
	for _, extra := range []bool{false, true} {
		schemas = append(schemas, object(al.Inputs{}, []any{}, extra))
		for _, r := range bases {
			schemas = append(schemas, object(al.Inputs{"x": r}, []any{}, extra), object(al.Inputs{"x": r}, []any{"x"}, extra))
		}
		schemas = append(schemas, object(al.Inputs{"y": intRule}, []any{}, extra))
	}
	values := []any{nil, int64(0), true, "", []any{}, []any{int64(0)}, []any{""}, []any{nil}, al.Inputs{}, al.Inputs{"x": int64(0)}, al.Inputs{"x": ""}, al.Inputs{"other": nil}}
	samples := []al.Inputs{{}}
	for _, v := range values {
		for _, w := range values {
			samples = append(samples, al.Inputs{"x": v, "y": w})
		}
		samples = append(samples, al.Inputs{"x": v}, al.Inputs{"y": v}, al.Inputs{"other": v}, al.Inputs{"x": v, "y": nil}, al.Inputs{"x": v, "other": nil}, al.Inputs{"y": v, "other": nil})
	}
	admitted := make([][]bool, len(schemas))
	for i, s := range schemas {
		n := 0
		r, e := compileJSONStructure(s, 1, &n)
		if e != nil {
			t.Fatal(e)
		}
		for _, sample := range samples {
			d := jsonStructureDiagnostics{}
			if e := d.check(r, sample, nil); e != nil {
				t.Fatal(e)
			}
			admitted[i] = append(admitted[i], len(d.rows) == 0)
		}
	}
	for i, a := range schemas {
		for j, b := range schemas {
			before, after := true, true
			for k := range samples {
				x, y := admitted[i][k], admitted[j][k]
				before = before && (!x || y)
				after = after && (!y || x)
			}
			got, e := compareJSONStructures(t.Context(), al.Inputs{"before": a, "after": b})
			if e != nil {
				t.Fatal(e)
			}
			m := got.(al.Inputs)
			if len(m) != 2 || m["before_in_after"] != before || m["after_in_before"] != after {
				t.Fatalf("pair %d,%d: got %v want %t,%t", i, j, m, before, after)
			}
		}
	}
}

func TestJSONStructureComparisonRefusal(t *testing.T) {
	good := al.Inputs{"type": "object", "fields": al.Inputs{}, "required": []any{}, "allow_extra": true}
	bad, e := al.Decode([]byte(`{"type":"object","fields":{"\ud800":{"type":"int64"}},"required":[],"allow_extra":true}`))
	if e != nil {
		t.Fatal(e)
	}
	if v, e := compareJSONStructures(t.Context(), al.Inputs{"before": good, "after": bad}); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal("ambiguous schema", e)
	}
	var deep any = al.Inputs{"type": "int64"}
	for i := 0; i < 17; i++ {
		deep = al.Inputs{"type": "array", "items": deep}
	}
	deepRoot := al.Inputs{"type": "object", "fields": al.Inputs{"x": deep}, "required": []any{}, "allow_extra": false}
	if v, e := compareJSONStructures(t.Context(), al.Inputs{"before": deepRoot, "after": good}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal("depth cap", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := compareJSONStructures(ctx, al.Inputs{"before": good, "after": good}); v != nil || !al.Is(e, al.Canceled) {
		t.Fatal("cancellation", e)
	}
}

func TestJSONStructureComparisonDirectionalCorners(t *testing.T) {
	obj := func(fields al.Inputs, required ...string) al.Inputs {
		names := []any{}
		for _, name := range required {
			names = append(names, name)
		}
		return al.Inputs{"type": "object", "fields": fields, "required": names, "allow_extra": false}
	}
	array := func(item al.Inputs, nullable bool) al.Inputs {
		return al.Inputs{"type": "array", "items": item, "nullable": nullable}
	}
	intRule := al.Inputs{"type": "int64"}
	maybeInt := al.Inputs{"type": "int64", "nullable": true}
	nullableRoot := obj(al.Inputs{})
	nullableRoot["nullable"] = true
	nestedStrict := array(array(intRule, false), false)
	nestedNullable := array(array(maybeInt, true), false)
	fields := al.Inputs{"x": intRule, "y": intRule}
	for _, c := range []struct {
		name             string
		before, after    al.Inputs
		forward, reverse bool
	}{
		{"nullable root", obj(al.Inputs{}), nullableRoot, true, false},
		{"nested array nullable element and container", obj(al.Inputs{"x": nestedStrict}, "x"), obj(al.Inputs{"x": nestedNullable}, "x"), true, false},
		{"nullable array outer only", obj(al.Inputs{"x": array(intRule, false)}, "x"), obj(al.Inputs{"x": array(intRule, true)}, "x"), true, false},
		{"null nullable equivalent", obj(al.Inputs{"x": al.Inputs{"type": "null"}}, "x"), obj(al.Inputs{"x": al.Inputs{"type": "null", "nullable": true}}, "x"), true, true},
		{"null contained by nullable int", obj(al.Inputs{"x": al.Inputs{"type": "null"}}, "x"), obj(al.Inputs{"x": maybeInt}, "x"), true, false},
		{"required different keys", obj(fields, "x"), obj(fields, "y"), false, false},
		{"additional required key", obj(fields, "x", "y"), obj(fields, "x"), true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, e := compareJSONStructures(t.Context(), al.Inputs{"before": c.before, "after": c.after})
			if e != nil {
				t.Fatal(e)
			}
			m := v.(al.Inputs)
			if m["before_in_after"] != c.forward || m["after_in_before"] != c.reverse {
				t.Fatalf("wrong directional result: %v", m)
			}
		})
	}
}
