package textdsl_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestTransformPortable(t *testing.T) {
	read := func(path string) []byte {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	f := "../examples/pure-transform/"
	b, e := textdsl.ParseBundle(read(f + "flow.loom"))
	if e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	p, e := b.Compile(c)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(b.JSONDocument(p))
	if e != nil {
		t.Fatal(e)
	}
	rendered, e := textdsl.RenderDocumentJSON(raw)
	if e != nil || !strings.Contains(string(rendered), "transform ready then local.normalize_row@1.0.0") {
		t.Fatal(string(rendered), e)
	}
	input, e := al.Decode(read(f + "input.json"))
	if e != nil {
		t.Fatal(e)
	}
	want, e := al.Decode(read(f + "expected.json"))
	if e != nil {
		t.Fatal(e)
	}
	for _, src := range [][]byte{raw, rendered} {
		q, e := textdsl.CompileWorkflowDocument(src, c)
		if e != nil || q.Hash() != p.Hash() {
			t.Fatal(e)
		}
		got, e := q.Execute(t.Context(), input.(al.Inputs), al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, e, want)
		}
	}
	// The published branch is distinct and closed; exactly one branch admits this op.
	schema := read("../loom.schema.json")
	var matches int
	var walk func(any)
	walk = func(v any) {
		switch n := v.(type) {
		case map[string]any:
			if prop, ok := n["properties"].(map[string]any); ok {
				if op, ok := prop["op"].(map[string]any); ok {
					if enums, ok := op["enum"].([]any); ok {
						for _, k := range enums {
							if k == "transform" {
								matches++
								if len(prop) != 1 || n["additionalProperties"] != false || !reflect.DeepEqual(n["required"], []any{"op"}) {
									t.Fatal(n)
								}
							}
						}
					}
				}
			}
			for _, val := range n {
				walk(val)
			}
		case []any:
			for _, val := range n {
				walk(val)
			}
		}
	}
	var doc any
	if e := json.Unmarshal(schema, &doc); e != nil {
		t.Fatal(e)
	}
	walk(doc)
	if matches != 1 {
		t.Fatal(matches)
	}
}

func TestTransformDispatchAndLimits(t *testing.T) {
	var registry al.Registry
	var calls int
	var cancel context.CancelFunc
	var fill []string
	spec := al.Spec{Name: "fixture.row", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.Object, Effect: al.Pure}
	handle := func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		row := in["item"].(al.Inputs)
		if row["stop"] == "failure" {
			return nil, al.Reject(al.Failed)
		}
		if row["stop"] == "cancel" {
			cancel()
		}
		if fill != nil {
			return al.Inputs{"x": fill[calls-1]}, nil
		}
		return row, nil
	}
	if e := registry.Register(al.Func{Descriptor: spec, Apply: handle}); e != nil {
		t.Fatal(e)
	}
	spec.Name, spec.Output = "fixture.bad", al.Bool
	if e := registry.Register(al.Func{Descriptor: spec, Apply: handle}); e != nil {
		t.Fatal(e)
	}
	spec.Name, spec.Output, spec.Effect, spec.Capabilities = "fixture.read", al.Object, al.Read, []string{"fixture.read"}
	if e := registry.Register(al.Func{Descriptor: spec, Apply: handle}); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: registry.Snapshot()}
	source := func(op string) string {
		return "loom 1; formula rows; input rows:records; transform result then " + op + "@1.0.0(items=$inputs.rows); output result=$steps.result;"
	}
	for op, code := range map[string]al.Code{"fixture.bad": al.Invalid, "fixture.read": al.Denied} {
		if _, e := textdsl.CompileWorkflowDocument([]byte(source(op)), c); !al.Is(e, code) || calls != 0 {
			t.Fatal(e, calls)
		}
	}
	bundle := func(body string) string {
		return "loom bundle 1; def local.target@1.0.0 { loom 1; formula child; input item:object; " + body + " } entry { " + source("local.target") + " }"
	}
	for body, code := range map[string]al.Code{
		"output a=$inputs.item; output b=$inputs.item;": al.Invalid,
		"output a=true;": al.Invalid,
		"let read=fixture.read@1.0.0(item=$inputs.item); output a=$steps.read;": al.Denied,
	} {
		if _, e := textdsl.CompileWorkflowDocument([]byte(bundle(body)), c); !al.Is(e, code) || calls != 0 {
			t.Fatal(e, calls)
		}
	}
	p, e := textdsl.CompileWorkflowDocument([]byte(source("fixture.row")), c)
	if e != nil {
		t.Fatal(e)
	}
	exec := func(ctx context.Context, rows []any) (al.Inputs, error) {
		return p.Execute(ctx, al.Inputs{"rows": rows}, al.Limits{})
	}
	if got, e := exec(t.Context(), []any{}); e != nil || calls != 0 || !reflect.DeepEqual(got, al.Inputs{"result": []any{}}) {
		t.Fatal(got, e, calls)
	}
	if got, e := exec(t.Context(), []any{al.Inputs{}, int64(1)}); !al.Is(e, al.Invalid) || got != nil || calls != 0 {
		t.Fatal(got, e, calls)
	}
	large := make([]any, al.MaxTransformItems+1)
	for i := range large {
		large[i] = al.Inputs{}
	}
	if got, e := exec(t.Context(), large); !al.Is(e, al.Limit) || got != nil || calls != 0 {
		t.Fatal(got, e, calls)
	}
	if got, e := exec(t.Context(), large[:al.MaxTransformItems]); e != nil || len(got["result"].([]any)) != al.MaxTransformItems || calls != al.MaxTransformItems {
		t.Fatal(e, calls)
	}
	rows := []any{al.Inputs{"id": int64(7)}, al.Inputs{"id": ""}, al.Inputs{"id": int64(7)}, al.Inputs{}}
	calls = 0
	if got, e := exec(t.Context(), rows); e != nil || calls != len(rows) || !reflect.DeepEqual(got["result"], rows) {
		t.Fatal(got, e, calls)
	}
	for _, tc := range []struct {
		stop string
		code al.Code
	}{{"cancel", al.Canceled}, {"failure", al.Failed}} {
		ctx, stop := context.WithCancel(t.Context())
		calls, cancel = 0, stop
		got, e := exec(ctx, []any{al.Inputs{}, al.Inputs{"stop": tc.stop}, al.Inputs{}})
		stop()
		if got != nil || !al.Is(e, tc.code) || calls != 2 {
			t.Fatal(got, e, calls)
		}
	}
	// The exact JSON sum includes two 8-byte {"x":""} wrappers, a comma, and two brackets.
	half := al.MaxTransformOutputBytes / 2
	fill = []string{strings.Repeat("a", half-9), strings.Repeat("b", half-10)}
	calls = 0
	if got, e := exec(t.Context(), rows[:2]); e != nil || len(got["result"].([]any)) != 2 || calls != 2 {
		t.Fatal(e, calls)
	}
	fill[1] += "b"
	calls = 0
	if got, e := exec(t.Context(), rows); got != nil || !al.Is(e, al.Limit) || calls != 2 {
		t.Fatal(e, calls)
	}
	// Closed portable control, including a duplicate op and unsupported cases/items.
	for _, control := range []string{`{"op":"transform","op":"transform"}`, `{"op":"transform","cases":{"else":"fixture.row@1.0.0"}}`, `{"op":"transform","workers":1}`, `{"op":"transform","items":[]}`} {
		raw := strings.Replace(string(p.Canonical()), `{"op":"transform"}`, control, 1)
		if raw == string(p.Canonical()) {
			t.Fatal(raw)
		}
		if _, e := c.CompileJSON([]byte(raw)); !al.Is(e, al.Invalid) {
			t.Fatal(e)
		}
	}
}
