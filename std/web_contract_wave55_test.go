package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func w55TestRoute(id, method string, priority int64, tail bool, segments ...any) al.Inputs {
	if segments == nil {
		segments = []any{}
	}
	return al.Inputs{"id": id, "method": method, "priority": priority, "tail": tail, "segments": segments}
}
func w55TestParam(name string, values ...string) al.Inputs {
	return al.Inputs{"name": name, "values": w55Strings(values)}
}
func w55TestFile(offset int64, data string) al.Inputs {
	return al.Inputs{"offset": offset, "data_base64": data}
}
func TestWebContractWave55Exact(t *testing.T) {
	one := int64(1)
	two := int64(2)
	routes := []any{w55TestRoute("literal", "GET", 2, false, "items", "new"), w55TestRoute("enum", "GET", 1, false, "items", w55TestParam("id", "new", "old")), w55TestRoute("wild", "GET", 1, true, "items", w55TestParam("id")), w55TestRoute("post", "POST", 3, false, "items")}
	all := []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{w55Merge, al.Inputs{"document": `{"a":{"old":1,"nil":null},"z":[1,2]}`, "patch": `{"a":{"old":null,"new":2},"z":[3]}`}, al.Inputs{"document": al.Inputs{"a": al.Inputs{"nil": nil, "new": two}, "z": []any{int64(3)}}, "document_json": `{"a":{"new":2,"nil":null},"z":[3]}`}},
		{w55BuildMerge, al.Inputs{"before": `{"a":null,"b":1}`, "after": `{"a":null,"c":2}`}, al.Inputs{"representable": true, "patch": al.Inputs{"b": nil, "c": two}, "patch_json": `{"b":null,"c":2}`, "unrepresentable_paths": []any{}}},
		{w55BuildMerge, al.Inputs{"before": `{"x":0}`, "after": `{"x":{"a/b":null,"z":null}}`}, al.Inputs{"representable": false, "patch": nil, "patch_json": nil, "unrepresentable_paths": []any{"/x/a~1b", "/x/z"}}},
		{w55BuildMerge, al.Inputs{"before": "{}", "after": "null"}, al.Inputs{"representable": true, "patch": nil, "patch_json": "null", "unrepresentable_paths": []any{}}},
		{w55ApplyPatch, al.Inputs{"document": `{"a":[1,2,3]}`, "patch": `[{"op":"move","from":"/a/0","path":"/a/2"},{"op":"copy","from":"/a","path":"/b"},{"op":"replace","path":"/a/0","value":4},{"op":"test","path":"/b","value":[2,3,1]}]`}, al.Inputs{"document": al.Inputs{"a": []any{int64(4), int64(3), one}, "b": []any{two, int64(3), one}}, "document_json": `{"a":[4,3,1],"b":[2,3,1]}`, "operation_count": int64(4)}},
		{w55InvertPatch, al.Inputs{"document": `{"a":[1,2],"x":0}`, "patch": `[{"op":"move","from":"/a/0","path":"/a/-"},{"op":"copy","from":"/a/0","path":"/x"}]`}, al.Inputs{"document": al.Inputs{"a": []any{two, one}, "x": two}, "document_json": `{"a":[2,1],"x":2}`, "operation_count": two, "inverse": []any{al.Inputs{"op": "replace", "path": "/x", "value": int64(0)}, al.Inputs{"op": "remove", "path": "/a/1"}, al.Inputs{"op": "add", "path": "/a/0", "value": one}}, "inverse_json": `[{"op":"replace","path":"/x","value":0},{"op":"remove","path":"/a/1"},{"op":"add","path":"/a/0","value":1}]`}},
		{w55Intersect, al.Inputs{"routes": routes}, []any{al.Inputs{"left": "literal", "right": "enum", "method": "GET", "overlap": true, "witness": []any{"items", "new"}, "left_subset_of_right": true, "right_subset_of_left": false}, al.Inputs{"left": "literal", "right": "wild", "method": "GET", "overlap": true, "witness": []any{"items", "new"}, "left_subset_of_right": true, "right_subset_of_left": false}, al.Inputs{"left": "enum", "right": "wild", "method": "GET", "overlap": true, "witness": []any{"items", "new"}, "left_subset_of_right": true, "right_subset_of_left": false}}},
		{w55Dispatch, al.Inputs{"routes": routes, "method": "GET", "segments": []any{"items", "old"}}, al.Inputs{"matches": []any{al.Inputs{"id": "enum", "priority": one, "captures": al.Inputs{"id": "old"}, "tail": []any{}}, al.Inputs{"id": "wild", "priority": one, "captures": al.Inputs{"id": "old"}, "tail": []any{}}}, "top_priority_ids": []any{"enum", "wild"}, "winner": nil, "ambiguous": true}},
		{w55Exclusive, al.Inputs{"routes": routes}, []any{al.Inputs{"id": "literal", "method": "GET", "exclusive": false, "segments": nil}, al.Inputs{"id": "enum", "method": "GET", "exclusive": false, "segments": nil}, al.Inputs{"id": "wild", "method": "GET", "exclusive": true, "segments": []any{"items", "~0"}}, al.Inputs{"id": "post", "method": "POST", "exclusive": true, "segments": []any{"items"}}}},
		{w55Fragments, al.Inputs{"total_bytes": int64(4), "fragments": []any{w55TestFile(2, "Y2Q="), w55TestFile(0, "YWJj")}}, al.Inputs{"complete": true, "total_bytes": int64(4), "covered_bytes": int64(4), "missing_ranges": []any{}, "conflict_ranges": []any{}, "data_base64": "YWJjZA=="}},
		{w55Fragments, al.Inputs{"total_bytes": int64(5), "fragments": []any{w55TestFile(0, "YWI="), w55TestFile(1, "eA=="), w55TestFile(4, "eQ==")}}, al.Inputs{"complete": false, "total_bytes": int64(5), "covered_bytes": int64(3), "missing_ranges": []any{al.Inputs{"start": two, "end": int64(4)}}, "conflict_ranges": []any{al.Inputs{"start": one, "end": two}}, "data_base64": nil}},
	}
	for _, tt := range all {
		got, e := tt.fn(t.Context(), tt.in)
		if e != nil || !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("input %#v got %#v want %#v err=%v", tt.in, got, tt.want, e)
		}
	}
}
func TestWebContractWave55PatchRoundTrips(t *testing.T) {
	for _, tt := range []struct{ before, patch string }{
		{`{"a":[0,1,2,3]}`, `[{"op":"move","from":"/a/1","path":"/a/3"},{"op":"move","from":"/a/0","path":"/a/-"},{"op":"remove","path":"/a/1"},{"op":"add","path":"/a/0","value":null}]`},
		{`{"a":{"n":1},"b":{"n":2}}`, `[{"op":"move","from":"/a","path":"/b"},{"op":"copy","from":"/b","path":"/c"},{"op":"replace","path":"/b/n","value":9223372036854775807}]`},
		{`{"a":{"x":0},"keep":[1]}`, `[{"op":"move","from":"/a/x","path":""}]`},
		{`[1,2]`, `[{"op":"copy","from":"","path":"/-"},{"op":"replace","path":"/0","value":-9223372036854775808}]`},
		{`{"~a/b":1,"":null}`, `[{"op":"move","from":"/~0a~1b","path":"/"},{"op":"test","path":"/","value":1}]`},
		{`null`, `[{"op":"add","path":"","value":{"x":1}},{"op":"test","path":"/x","value":1}]`},
	} {
		got, e := w55InvertPatch(t.Context(), al.Inputs{"document": tt.before, "patch": tt.patch})
		if e != nil {
			t.Fatal(tt, e)
		}
		m := got.(al.Inputs)
		back, e := w55ApplyPatch(t.Context(), al.Inputs{"document": m["document_json"], "patch": m["inverse_json"]})
		if e != nil {
			t.Fatal(tt, m, e)
		}
		orig, e := al.Decode([]byte(tt.before))
		if e != nil || !reflect.DeepEqual(back.(al.Inputs)["document"], orig) {
			t.Fatal(tt, m, back, e)
		}
	}
}

// A valid long dash append can expand by one byte when the generated
// inverse names ordinal 10. Test boundary positives and inverse refusal
// without rejecting the corresponding forward change.
func TestWebContractWave55InversePointerBounds(t *testing.T) {
	for _, n := range []int{4095, 4096} {
		parts := []string{strings.Repeat("/", 511) + "x", strings.Repeat("b", 1023), strings.Repeat("c", 1023), strings.Repeat("d", 1020+n-4095)}
		path := w55Pointer(parts) + "/-"
		if len(path) != n {
			t.Fatal(len(path), n)
		}
		arr := []any{}
		for i := 0; i < 10; i++ {
			arr = append(arr, int64(i))
		}
		var v any = arr
		for i := len(parts) - 1; i >= 0; i-- {
			v = al.Inputs{parts[i]: v}
		}
		root := v.(al.Inputs)
		root["source"] = int64(77)
		doc, e := json.Marshal(root)
		if e != nil {
			t.Fatal(e)
		}
		for _, op := range []string{"add", "copy", "move"} {
			r := al.Inputs{"op": op, "path": path}
			if op == "add" {
				r["value"] = int64(99)
			} else {
				r["from"] = "/source"
			}
			p, e := json.Marshal([]any{r})
			if e != nil {
				t.Fatal(e)
			}
			in := al.Inputs{"document": string(doc), "patch": string(p)}
			forward, e := w55ApplyPatch(t.Context(), in)
			if e != nil || forward == nil {
				t.Fatalf("%s len=%d forward %v", op, n, e)
			}
			got, e := w55InvertPatch(t.Context(), in)
			if n == 4096 {
				if got != nil || !al.Is(e, al.Limit) {
					t.Fatalf("%s invalid inverse got=%v err=%v", op, got != nil, e)
				}
				continue
			}
			if e != nil {
				t.Fatal(op, e)
			}
			m := got.(al.Inputs)
			strict := m["inverse"].([]any)[0].(al.Inputs)["path"].(string)
			if len(strict) != 4096 || !strings.HasSuffix(strict, "/10") {
				t.Fatal(op, len(strict))
			}
			back, e := w55ApplyPatch(t.Context(), al.Inputs{"document": m["document_json"], "patch": m["inverse_json"]})
			if e != nil || !reflect.DeepEqual(back.(al.Inputs)["document"], root) {
				t.Fatal(op, e)
			}
		}
	}
}
func TestWebContractWave55Refusals(t *testing.T) {
	for _, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{w55Merge, al.Inputs{"document": `{"a":1,"a":2}`, "patch": "{}"}, al.Invalid},
		{w55Merge, al.Inputs{"document": "1.0", "patch": "{}"}, al.Invalid},
		{w55ApplyPatch, al.Inputs{"document": `[1]`, "patch": `[{"op":"add","path":"/01","value":2}]`}, al.Invalid},
		{w55ApplyPatch, al.Inputs{"document": `{"a":1}`, "patch": `[{"op":"remove","path":""}]`}, al.Invalid},
		{w55ApplyPatch, al.Inputs{"document": `{"a":{}}`, "patch": `[{"op":"move","from":"/a","path":"/a/x"}]`}, al.Invalid},
		{w55ApplyPatch, al.Inputs{"document": `{"a":1}`, "patch": `[{"op":"add","path":"/b","value":2},{"op":"test","path":"/a","value":true}]`}, al.Conflict},
		{w55ApplyPatch, al.Inputs{"document": `{"a":[1]}`, "patch": `[{"op":"replace","path":"/a/-","value":2}]`}, al.Invalid},
		{w55ApplyPatch, al.Inputs{"document": `{}`, "patch": `[{"op":"add","path":"/a/b","value":2}]`}, al.Invalid},
		{w55InvertPatch, al.Inputs{"document": `{}`, "patch": `[{"op":"add","path":"/x","value":1,"extra":0}]`}, al.Invalid},
		{w55Intersect, al.Inputs{"routes": []any{w55TestRoute("bad", "get", 0, false)}}, al.Invalid},
		{w55Dispatch, al.Inputs{"routes": []any{}, "method": "GET", "segments": []any{"%2F"}}, al.Invalid},
		{w55Exclusive, al.Inputs{"routes": []any{w55TestRoute("x", "GET", 0, false, w55TestParam("a", "x", "x"))}}, al.Invalid},
		{w55Fragments, al.Inputs{"total_bytes": int64(1), "fragments": []any{w55TestFile(0, "YR==")}}, al.Invalid},
		{w55Fragments, al.Inputs{"total_bytes": int64(1), "fragments": []any{w55TestFile(1, "YQ==")}}, al.Invalid},
		{w55Fragments, al.Inputs{"total_bytes": int64(262145), "fragments": []any{}}, al.Limit},
	} {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, tt.code) {
			t.Fatal(tt.in, got, e, tt.code)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := w55Read(ctx, "{}"); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
}
