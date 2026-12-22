package std

import (
	"context"
	"reflect"
	"strconv"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONThreeWayMerge(t *testing.T) {
	var r al.Registry
	if err := registerJSONThreeWayMerge(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(b, l, r al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "json.merge_three_way@1.0.0", al.Inputs{"base": b, "left": l, "right": r}, al.Limits{Bytes: 4 << 20})
	}
	i := func(x int64) any { return x }
	m := func(u, v int64) al.Inputs { return al.Inputs{"u": u, "v": v} }
	p := func(s ...any) []any { return s }
	merged := func(doc al.Inputs) al.Inputs { return al.Inputs{"status": "merged", "document": doc} }
	conflict := func(paths ...any) al.Inputs { return al.Inputs{"status": "conflict", "paths": paths} }
	for _, tc := range []struct {
		name       string
		b, l, r, w al.Inputs
	}{
		{"disjoint and identical delete", al.Inputs{"a/b": m(1, 2), "": nil, "list": p(i(1)), "keep": i(0)},
			al.Inputs{"a/b": m(3, 2), "list": p(i(1)), "keep": i(0)}, al.Inputs{"a/b": m(1, 4), "list": p(i(2)), "keep": i(0)},
			merged(al.Inputs{"a/b": m(3, 4), "list": p(i(2)), "keep": i(0)})},
		{"shortest ancestor and disjoint conflicts", al.Inputs{"a/b": m(1, 2), "": nil, "list": p(i(1), i(2)), "keep": "alone"},
			al.Inputs{"list": p(i(3), i(2)), "keep": "alone"}, al.Inputs{"a/b": m(3, 4), "": true, "list": p(i(1), i(4)), "keep": "alone"},
			conflict(p(""), p("a/b"), p("list"))},
		{"presence differs from null", al.Inputs{"x": true}, al.Inputs{}, al.Inputs{"x": nil}, conflict(p("x"))},
		{"same replacement with null", al.Inputs{"x": true}, al.Inputs{"x": nil}, al.Inputs{"x": nil}, merged(al.Inputs{"x": nil})},
		{"new objects are opaque", al.Inputs{}, al.Inputs{"x": al.Inputs{"a": true}}, al.Inputs{"x": al.Inputs{"b": true}}, conflict(p("x"))},
		{"type change against deep edit", al.Inputs{"x": al.Inputs{"a": al.Inputs{"b": false}}}, al.Inputs{"x": true},
			al.Inputs{"x": al.Inputs{"a": al.Inputs{"b": true}}}, conflict(p("x"))},
		{"unchanged branch", al.Inputs{"max": i(9223372036854775807)}, al.Inputs{"max": i(9223372036854775807)},
			al.Inputs{"max": i(-9223372036854775808)}, merged(al.Inputs{"max": i(-9223372036854775808)})},
		{"all empty", al.Inputs{}, al.Inputs{}, al.Inputs{}, merged(al.Inputs{})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, s := range [][2]al.Inputs{{tc.l, tc.r}, {tc.r, tc.l}} {
				got, err := call(tc.b, s[0], s[1])
				if err != nil || !reflect.DeepEqual(got, tc.w) {
					t.Fatalf("wanted %v; got %v (%v)", tc.w, got, err)
				}
			}
		})
	}
	l, right := al.Inputs{}, al.Inputs{}
	for n := 0; n < jsonLeafMaxEdits/2+1; n++ {
		l["left"+strconv.Itoa(n)] = true
		right["right"+strconv.Itoa(n)] = true
	}
	if got, err := call(al.Inputs{}, l, right); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("wanted merged edit limit; got %T (%v)", got, err)
	}
}
