package std

import (
	"context"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONLeafPathsConcretePointers(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	const atom = "json.leaf_paths@1.0.0"
	doc := al.Inputs{
		"":             nil,
		"0":            "numeric object key",
		"a.b":          "dot key",
		"a":            al.Inputs{"b": false},
		"slash/tilde~": []any{al.Inputs{"0": int64(math.MinInt64)}, []any{}, al.Inputs{}, int64(math.MaxInt64)},
		"~1":           "escape literal",
		"я":            true,
	}
	row := func(pointer, kind string, value any) al.Inputs {
		return al.Inputs{"pointer": pointer, "kind": kind, "value": value}
	}
	want := []any{
		row("/", "null", nil), row("/0", "string", "numeric object key"), row("/a/b", "bool", false),
		row("/a.b", "string", "dot key"), row("/slash~1tilde~0/0/0", "int64", int64(math.MinInt64)),
		row("/slash~1tilde~0/1", "array", []any{}), row("/slash~1tilde~0/2", "object", al.Inputs{}),
		row("/slash~1tilde~0/3", "int64", int64(math.MaxInt64)),
		row("/~01", "string", "escape literal"), row("/я", "bool", true),
	}
	got, err := c.Invoke(t.Context(), atom, al.Inputs{"document": doc}, al.Limits{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v err %v want %v", got, err, want)
	}
	// Each returned pointer resolves in the original document with exact kind
	// and value, including null and empty containers. No path aliases allowed.
	seen := map[string]bool{}
	for _, raw := range got.([]any) {
		r := raw.(al.Inputs)
		p := r["pointer"].(string)
		if seen[p] {
			t.Fatalf("duplicate pointer: %q", p)
		}
		seen[p] = true
		v, err := c.Invoke(t.Context(), "json.pointer_get@1.0.0", al.Inputs{"document": doc, "pointer": p}, al.Limits{})
		if err != nil || !reflect.DeepEqual(v, al.Inputs{"found": true, "kind": r["kind"], "value": r["value"]}) {
			t.Fatalf("pointer %q: got %v err %v", p, v, err)
		}
	}
	for i := 0; i < 3; i++ {
		again, err := c.Invoke(t.Context(), atom, al.Inputs{"document": doc}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, again) {
			t.Fatal("map iteration changed output", err)
		}
	}
	empty, err := c.Invoke(t.Context(), atom, al.Inputs{"document": al.Inputs{}}, al.Limits{})
	if err != nil || !reflect.DeepEqual(empty, []any{row("", "object", al.Inputs{})}) {
		t.Fatal("empty root lost", empty, err)
	}
	a := make([]any, 12)
	for i := range a {
		a[i] = int64(i)
	}
	exact, err := c.Invoke(t.Context(), atom, al.Inputs{"document": al.Inputs{"a": a}}, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for i, raw := range exact.([]any) {
		if !reflect.DeepEqual(raw, row("/a/"+strconv.Itoa(i), "int64", int64(i))) {
			t.Fatal("array order is not numeric", raw)
		}
	}
}

func TestJSONLeafPathsLimitsAndCancellation(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	const atom = "json.leaf_paths@1.0.0"
	invoke := func(doc al.Inputs) (any, error) {
		t.Helper()
		return c.Invoke(t.Context(), atom, al.Inputs{"document": doc}, al.Limits{})
	}
	// Terminal count cap, with all payload values explicitly null.
	for _, n := range []int{leafPathMaxRows, leafPathMaxRows + 1} {
		got, err := invoke(al.Inputs{"a": make([]any, n)})
		if n == leafPathMaxRows {
			if err != nil || len(got.([]any)) != n {
				t.Fatal("limit boundary", err)
			}
		} else if got != nil || !al.Is(err, al.Limit) {
			t.Fatal("count cap did not fail closed", err)
		}
	}
	chain := func(n int) any {
		var child any = false
		for i := 0; i < n; i++ {
			child = al.Inputs{"x": child}
		}
		return child
	}
	deep := chain(leafPathMaxDepth).(al.Inputs)
	if _, err := invoke(deep); err != nil {
		t.Fatal("depth boundary", err)
	}
	if got, err := invoke(chain(leafPathMaxDepth + 1).(al.Inputs)); got != nil || !al.Is(err, al.Limit) {
		t.Fatal("depth cap did not fail closed", err)
	}
	pointerKey := strings.Repeat("~", 1023) + "x" // slash + escaped tilde + x = 2048
	if got, err := invoke(al.Inputs{pointerKey: int64(7)}); err != nil ||
		len(got.([]any)[0].(al.Inputs)["pointer"].(string)) != leafPathMaxLength {
		t.Fatal("escaped pointer boundary", err)
	}
	tooManyNodes := make([]any, 600)
	for i := range tooManyNodes {
		tooManyNodes[i] = chain(30)
	}
	oversizedOutput := al.Inputs{strings.Repeat("x", 2000): make([]any, 600)}
	for _, test := range []struct {
		name string
		doc  al.Inputs
	}{
		{"escaped pointer", al.Inputs{pointerKey + "x": int64(7)}},
		{"total nodes", al.Inputs{"a": tooManyNodes}},
		{"output bytes", oversizedOutput},
		{"input bytes", al.Inputs{"a": strings.Repeat("a", jsonPointerDataBytes)}},
		{"lookup envelope", al.Inputs{"a": strings.Repeat("a", jsonPointerDataBytes-8)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := invoke(test.doc)
			if got != nil || !al.Is(err, al.Limit) {
				t.Fatal("expected no partial result and limit", err)
			}
		})
	}
	// Malformed nested typed values cannot reach a successful terminal.
	for _, doc := range []al.Inputs{
		{"a": []any{int64(1), float64(1.5)}},
		{"a": al.Inputs{"b": float32(1.5)}},
		{"a": []any{false, string([]byte{0xff})}},
		{string([]byte{0xff}): "bad key"},
	} {
		if got, err := jsonLeafPaths(t.Context(), al.Inputs{"document": doc}); got != nil || !al.Is(err, al.Invalid) {
			t.Fatal("invalid nested value accepted", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := jsonLeafPaths(ctx, nil); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("canceled entry must not inspect or run", err)
	}
}
