package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCompoundReferenceExactClasses(t *testing.T) {
	keys := []any{
		al.Inputs{"child": "a", "reference": "x", "kind": "string"},
		al.Inputs{"child": "b", "reference": "y", "kind": "string"},
		al.Inputs{"child": "n", "reference": "seq", "kind": "int64"},
		al.Inputs{"child": "f", "reference": "enabled", "kind": "bool"},
	}
	p := al.Inputs{"x": "A|B", "y": "C", "seq": int64(math.MinInt64), "enabled": false, "note": "do not disclose"}
	q := al.Inputs{"x": "A", "y": "B|C", "seq": int64(math.MinInt64), "enabled": false}
	r := al.Inputs{"x": "X", "y": "Y", "seq": int64(math.MaxInt64), "enabled": true}
	references := []any{p, p, q, al.Inputs{"x": "X", "y": "Y", "seq": "9223372036854775807", "enabled": true}, r}
	children := []any{
		al.Inputs{"a": "A|B", "b": "C", "n": int64(math.MinInt64), "f": false}, al.Inputs{"a": "A", "b": "B|C", "n": int64(math.MinInt64), "f": false},
		al.Inputs{"a": "X", "b": "Y", "n": int64(math.MaxInt64), "f": true}, al.Inputs{"a": "X", "b": "Y", "n": int64(math.MaxInt64), "f": false},
		al.Inputs{"b": nil, "n": int64(0), "f": false}, al.Inputs{"a": nil},
		al.Inputs{"a": "X", "b": "Y", "n": "9223372036854775807", "f": true}, al.Inputs{"a": []any{"X"}, "b": "Y", "n": int64(0), "f": true},
	}
	c := al.Compiler{Atoms: Registry().Snapshot()}
	in := al.Inputs{"children": children, "references": references, "keys": keys, "witness_limit": int64(8)}
	out, e := c.Invoke(context.Background(), "quality.audit_compound_reference@1.0.0", in, al.Limits{})
	if e != nil {
		t.Fatal(e)
	}
	witness := func(side string, row int64, status string, key, matches any) al.Inputs {
		return al.Inputs{"side": side, "row": row, "status": status, "key_index": key, "match_count": matches}
	}
	want := al.Inputs{
		"child_counts": al.Inputs{"missing_field": int64(1), "null_field": int64(1), "type_mismatch": int64(1), "invalid_value": int64(1),
			"no_match": int64(1), "unique_match": int64(2), "duplicate_match": int64(1)},
		"reference_counts":           al.Inputs{"missing_field": int64(0), "null_field": int64(0), "type_mismatch": int64(1), "invalid_value": int64(0), "valid": int64(4)},
		"duplicate_reference_groups": int64(1), "witness_total": int64(9), "truncated": true,
		"witnesses": []any{witness("reference", 4, "type_mismatch", int64(3), nil), witness("child", 1, "duplicate_match", nil, int64(2)),
			witness("child", 2, "unique_match", nil, int64(1)), witness("child", 3, "unique_match", nil, int64(1)), witness("child", 4, "no_match", nil, int64(0)),
			witness("child", 5, "missing_field", int64(1), nil), witness("child", 6, "null_field", int64(1), nil), witness("child", 7, "type_mismatch", int64(3), nil)},
	}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("exact classification: %#v", out)
	}
	keys[0], keys[1] = keys[1], keys[0]
	out, e = c.Invoke(context.Background(), "quality.audit_compound_reference@1.0.0", in, al.Limits{})
	if e != nil {
		t.Fatal(e)
	}
	want["witnesses"].([]any)[5] = witness("child", 5, "null_field", int64(1), nil)
	want["witnesses"].([]any)[6] = witness("child", 6, "missing_field", int64(1), nil)
	if !reflect.DeepEqual(out, want) {
		t.Fatal("key order must choose the first key issue, never change sound tuples")
	}
}

func TestCompoundReferenceBoundsAndCancel(t *testing.T) {
	in := al.Inputs{"children": []any{}, "references": []any{}, "keys": []any{
		al.Inputs{"child": "a", "reference": "x", "kind": "string"}, al.Inputs{"child": "b", "reference": "y", "kind": "bool"},
	}, "witness_limit": int64(0)}
	ctx := context.Background()
	check := func(code al.Code) {
		t.Helper()
		out, e := auditCompoundReference(ctx, in)
		if !al.Is(e, code) || out != nil {
			t.Fatalf("expected whole refusal %s: %v", code, e)
		}
	}
	empty, e := auditCompoundReference(ctx, in)
	if e != nil || empty.(al.Inputs)["truncated"] != false {
		t.Fatal("empty")
	}
	keys := in["keys"]
	in["keys"] = []any{al.Inputs{"child": "a", "reference": "x", "kind": "string"}, al.Inputs{"child": "a", "reference": "y", "kind": "int64"}}
	check(al.Invalid)
	in["keys"] = []any{al.Inputs{"child": "a", "reference": "x", "kind": "string"}, al.Inputs{"child": "b", "reference": "x", "kind": "bool"}}
	check(al.Invalid)
	in["keys"] = make([]any, 9)
	check(al.Limit)
	in["keys"] = keys
	references := make([]any, 2049)
	for i := range references {
		references[i] = al.Inputs{"x": strings.Repeat("界", 170) + "ab", "y": true}
	}
	in["references"] = references
	check(al.Limit)
	in["references"] = references[:2048]
	in["children"] = []any{al.Inputs{"a": strings.Repeat("界", 170) + "ab", "b": true}}
	in["witness_limit"] = int64(64)
	out, e := auditCompoundReference(ctx, in)
	if e != nil || out.(al.Inputs)["duplicate_reference_groups"] != int64(1) ||
		out.(al.Inputs)["witnesses"].([]any)[0].(al.Inputs)["match_count"] != int64(2048) {
		t.Fatal("exact value/row/witness cap boundary")
	}
	in["witness_limit"] = int64(65)
	check(al.Limit)
	in["witness_limit"] = int64(-1)
	check(al.Invalid)
	in["witness_limit"] = int64(0)
	in["children"] = []any{al.Inputs{"a": strings.Repeat("x", 513)}}
	check(al.Limit)
	in["children"] = references
	check(al.Limit)
	in["children"] = []any{al.Inputs{"a": "x", "b": true}}
	out, e = auditCompoundReference(ctx, in)
	if e != nil || out.(al.Inputs)["truncated"] != true || len(out.(al.Inputs)["witnesses"].([]any)) != 0 {
		t.Fatal("zero evidence budget still counts")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	ctx = canceled
	check(al.Canceled)
}
