package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func jsonPathClient(t *testing.T) al.Compiler {
	t.Helper()
	var r al.Registry
	if err := registerJSONPaths(&r); err != nil {
		t.Fatal(err)
	}
	return al.Compiler{Atoms: r.Snapshot()}
}

func TestJSONPointerGet(t *testing.T) {
	c := jsonPathClient(t)
	document := al.Inputs{
		"":       al.Inputs{"section/with~sign": []any{nil, int64(math.MaxInt64)}},
		"~1":     "one-pass",
		"ü":      "exact Unicode",
		"01":     "object key, not index",
		"null":   nil,
		"space~": true,
	}
	for _, tc := range []struct {
		path, kind string
		value      any
		code       al.Code
	}{
		{"", "object", document, ""},
		{"/", "object", document[""], ""},
		{"//section~1with~0sign/0", "null", nil, ""},
		{"//section~1with~0sign/1", "int64", int64(math.MaxInt64), ""},
		{"/~01", "string", "one-pass", ""},
		{"/ü", "string", "exact Unicode", ""},
		{"/01", "string", "object key, not index", ""},
		{"/space~0", "bool", true, ""},
		{"/%C3%BC", "missing", nil, ""},
		{"/null/child", "missing", nil, ""},
		{"//section~1with~0sign/2", "missing", nil, ""},
		{"//section~1with~0sign/999999999999999999999999999999", "missing", nil, ""},
		{"//section~1with~0sign/999999999999z", "", nil, al.Invalid},
		{"//section~1with~0sign/-", "", nil, al.Invalid},
		{"//section~1with~0sign/-1", "", nil, al.Invalid},
		{"//section~1with~0sign/00", "", nil, al.Invalid},
		{"//section~1with~0sign/+1", "", nil, al.Invalid},
		{"//section~1with~0sign/", "", nil, al.Invalid},
		{"/missing/~x", "", nil, al.Invalid},
		{"/trailing~", "", nil, al.Invalid},
		{"#/null", "", nil, al.Invalid},
		{"null", "", nil, al.Invalid},
		{strings.Repeat("/v", jsonPointerSegments+1), "", nil, al.Limit},
		{"/" + strings.Repeat("q", jsonPointerBytes), "", nil, al.Limit},
	} {
		t.Run(tc.path, func(t *testing.T) {
			got, e := c.Invoke(context.Background(), "json.pointer_get@1.0.0", al.Inputs{"document": document, "pointer": tc.path}, al.Limits{})
			if tc.code != "" {
				if !al.Is(e, tc.code) || got != nil {
					t.Fatalf("%#v %v; want %s", got, e, tc.code)
				}
				return
			}
			want := al.Inputs{"found": tc.kind != "missing", "kind": tc.kind, "value": tc.value}
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%#v %v; want %#v", got, e, want)
			}
		})
	}
}

func TestJSONPointerMutation(t *testing.T) {
	c := jsonPathClient(t)
	document := al.Inputs{"a": al.Inputs{"b": []any{nil, int64(math.MinInt64), "third"}}}
	wrap := func(x any) al.Inputs { return al.Inputs{"value": x} }
	nested := func(v ...any) al.Inputs { return al.Inputs{"a": al.Inputs{"b": v}} }
	for _, tc := range []struct {
		op, path    string
		replacement any
		want        al.Inputs
		code        al.Code
	}{
		{"replace", "/a/b/0", wrap(int64(math.MaxInt64)), nested(int64(math.MaxInt64), int64(math.MinInt64), "third"), ""},
		{"replace", "/a/b/1", wrap(nil), nested(nil, nil, "third"), ""},
		{"replace", "/a/b/2", wrap([]any{false}), nested(nil, int64(math.MinInt64), []any{false}), ""},
		{"replace", "", wrap(al.Inputs{"new": "root"}), al.Inputs{"new": "root"}, ""},
		{"replace", "", wrap(nil), nil, al.Invalid},
		{"replace", "/a/b/0", al.Inputs{}, nil, al.Invalid},
		{"replace", "/a/b/0", al.Inputs{"value": nil, "extra": false}, nil, al.Invalid},
		{"replace", "/a/b/3", wrap(nil), nil, al.Invalid},
		{"replace", "/missing/nested", wrap(nil), nil, al.Invalid},
		{"remove", "/a/b/1", nil, nested(nil, "third"), ""},
		{"remove", "/a/b", nil, al.Inputs{"a": al.Inputs{}}, ""},
		{"remove", "/a/b/0/x", nil, nil, al.Invalid},
		{"remove", "/a/b/-", nil, nil, al.Invalid},
		{"remove", "/a/b/3", nil, nil, al.Invalid},
		{"remove", "", nil, nil, al.Invalid},
	} {
		t.Run(tc.op+tc.path, func(t *testing.T) {
			in := al.Inputs{"document": document, "pointer": tc.path}
			if tc.op == "replace" {
				in["replacement"] = tc.replacement
			}
			got, e := c.Invoke(context.Background(), "json.pointer_"+tc.op+"@1.0.0", in, al.Limits{})
			if tc.code != "" {
				if !al.Is(e, tc.code) || got != nil {
					t.Fatalf("%#v %v; want %s", got, e, tc.code)
				}
			} else if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%#v %v; want %#v", got, e, tc.want)
			}
			if !reflect.DeepEqual(document, nested(nil, int64(math.MinInt64), "third")) {
				t.Fatal("input mutated")
			}
		})
	}
	out, e := jsonPointerRemove(al.Inputs{"document": al.Inputs{"items": []any{"a"}}, "pointer": "/items/0"})
	if e != nil || !reflect.DeepEqual(out, al.Inputs{"items": []any{}}) {
		t.Fatalf("splice to empty: %#v %v", out, e)
	}
}

func TestJSONPointerSize(t *testing.T) {
	c := jsonPathClient(t)
	cases := []struct {
		op string
		in al.Inputs
	}{
		{"get", al.Inputs{"document": al.Inputs{"text": strings.Repeat("a", jsonPointerDataBytes)}, "pointer": "/text"}},
		{"get", al.Inputs{"document": al.Inputs{"text": strings.Repeat("a", jsonPointerDataBytes-11)}, "pointer": ""}},
		{"replace", al.Inputs{"document": al.Inputs{"text": strings.Repeat("a", jsonPointerDataBytes/2)}, "pointer": "/text", "replacement": al.Inputs{"value": strings.Repeat("b", jsonPointerDataBytes/2)}}},
	}
	for _, tc := range cases {
		if got, e := c.Invoke(context.Background(), "json.pointer_"+tc.op+"@1.0.0", tc.in, al.Limits{}); !al.Is(e, al.Limit) || got != nil {
			t.Fatalf("%s: wanted limit, got %T %v", tc.op, got, e)
		}
	}
}
