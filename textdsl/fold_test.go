package textdsl_test

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestFoldPureBundle(t *testing.T) {
	raw, e := os.ReadFile("../examples/pure-fold/stocktake.loom")
	if e != nil {
		t.Fatal(e)
	}
	b, e := textdsl.ParseBundle(raw)
	if e != nil {
		t.Fatal(e)
	}
	compiler := al.Compiler{Atoms: std.Registry().Snapshot()}
	p, e := b.Compile(compiler)
	if e != nil {
		t.Fatal(e)
	}
	portable, e := json.Marshal(b.JSONDocument(p))
	if e != nil {
		t.Fatal(e)
	}
	rendered, e := textdsl.RenderDocumentJSON(portable)
	if e != nil {
		t.Fatal(e)
	}
	q, e := textdsl.CompileWorkflowDocument(rendered, compiler)
	if e != nil || q.Hash() != p.Hash() {
		t.Fatal(e)
	}
	good := []any{al.Inputs{"amount": int64(2)}, al.Inputs{"amount": int64(2)}, al.Inputs{"amount": int64(-1)}}
	for _, tc := range []struct {
		rows   []any
		limits al.Limits
		want   int64
		code   al.Code
	}{
		{good, al.Limits{}, math.MaxInt64 - 1, ""},
		{[]any{}, al.Limits{}, math.MaxInt64 - 4, ""},
		{[]any{good[0], al.Inputs{}}, al.Limits{}, 0, al.Invalid},
		{good, al.Limits{Steps: 1}, 0, al.Limit},
	} {
		val, e := p.Execute(context.Background(), al.Inputs{"rows": tc.rows, "initial": int64(math.MaxInt64 - 4)}, tc.limits)
		if tc.code != "" {
			if val != nil || !al.Is(e, tc.code) {
				t.Fatal(val, e)
			}
		} else if e != nil || val["balance"] != tc.want {
			t.Fatal(val, e)
		}
	}
}

func TestFoldOrderPreflightAndCancel(t *testing.T) {
	var r al.Registry
	var calls []string
	var cancel context.CancelFunc
	desc := al.Spec{Name: "fixture.combine", Version: "1.0.0", Inputs: al.Ports{"item": al.Object, "state": al.String}, Output: al.String, Effect: al.Pure}
	handler := func(_ context.Context, in al.Inputs) (any, error) {
		v := in["item"].(al.Inputs)["v"].(string)
		calls = append(calls, v)
		if v == "stop" {
			cancel()
		}
		return in["state"].(string) + v, nil
	}
	if e := r.Register(al.Func{Descriptor: desc, Apply: handler}); e != nil {
		t.Fatal(e)
	}
	desc.Name, desc.Effect, desc.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if e := r.Register(al.Func{Descriptor: desc, Apply: handler}); e != nil {
		t.Fatal(e)
	}
	desc.Name, desc.Effect, desc.Capabilities, desc.Output = "fixture.mismatch", al.Pure, nil, al.Int
	if e := r.Register(al.Func{Descriptor: desc, Apply: handler}); e != nil {
		t.Fatal(e)
	}
	compile := func(op string) (*al.Plan, error) {
		f, e := textdsl.Parse([]byte("loom 1; formula native; input rows: records; fold combined then " + op + "@1.0.0(items = $inputs.rows, state = \"prefix:\"); output result = $steps.combined;"))
		if e != nil {
			return nil, e
		}
		return al.Compile(r.Snapshot(), f)
	}
	for op, code := range map[string]al.Code{"fixture.read": al.Denied, "fixture.mismatch": al.Invalid} {
		if _, e := compile(op); !al.Is(e, code) || len(calls) != 0 {
			t.Fatal(e, calls)
		}
	}
	p, e := compile("fixture.combine")
	if e != nil {
		t.Fatal(e)
	}
	rows := func(v ...string) []any {
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = al.Inputs{"v": x}
		}
		return out
	}
	large := make([]any, al.MaxFoldItems+1)
	for i := range large {
		large[i] = al.Inputs{"v": "z"}
	}
	if out, e := p.Execute(context.Background(), al.Inputs{"rows": large}, al.Limits{}); out != nil || !al.Is(e, al.Limit) || len(calls) != 0 {
		t.Fatal(out, e, calls)
	}
	out, e := p.Execute(context.Background(), al.Inputs{"rows": rows("A", "b", "A")}, al.Limits{})
	if e != nil || out["result"] != "prefix:AbA" || !reflect.DeepEqual(calls, []string{"A", "b", "A"}) {
		t.Fatal(out, e, calls)
	}
	ctx, stop := context.WithCancel(context.Background())
	cancel = stop
	defer cancel()
	calls = nil
	if out, e := p.Execute(ctx, al.Inputs{"rows": rows("A", "stop", "C")}, al.Limits{}); out != nil || !al.Is(e, al.Canceled) || strings.Join(calls, ",") != "A,stop" {
		t.Fatal(out, e, calls)
	}
}
