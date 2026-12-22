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

func TestFindPortable(t *testing.T) {
	get := func(name string) []byte {
		t.Helper()
		b, e := os.ReadFile("../examples/pure-find/" + name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	b, e := textdsl.ParseBundle(get("first-high.loom"))
	if e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	p, e := b.Compile(c)
	if e != nil {
		t.Fatal(e)
	}
	portable, e := json.Marshal(b.JSONDocument(p))
	if e != nil {
		t.Fatal(e)
	}
	text, e := textdsl.RenderDocumentJSON(portable)
	if e != nil {
		t.Fatal(e)
	}
	input, e := al.Decode(get("input.json"))
	if e != nil {
		t.Fatal(e)
	}
	want, e := al.Decode(get("expected.json"))
	if e != nil {
		t.Fatal(e)
	}
	for _, source := range [][]byte{portable, text} {
		plan, e := textdsl.CompileWorkflowDocument(source, c)
		if e != nil || plan.Hash() != p.Hash() {
			t.Fatal(e)
		}
		got, e := plan.Execute(context.Background(), input.(al.Inputs), al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, e)
		}
	}
}

func TestFindShortCircuitNoMatchPreflightAndCancel(t *testing.T) {
	var registry al.Registry
	var seen []string
	var cancel context.CancelFunc
	desc := al.Spec{Name: "fixture.match", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.Bool, Effect: al.Pure}
	handler := func(_ context.Context, in al.Inputs) (any, error) {
		row := in["item"].(al.Inputs)
		value := row["v"].(string)
		seen = append(seen, value)
		if value == "sentinel" || value == "error" {
			return nil, al.Reject(al.Invalid)
		}
		if value == "cancel" {
			cancel()
			return true, nil
		}
		row["v"] = "mutated"
		return value == "match", nil
	}
	if e := registry.Register(al.Func{Descriptor: desc, Apply: handler}); e != nil {
		t.Fatal(e)
	}
	desc.Name, desc.Effect, desc.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if e := registry.Register(al.Func{Descriptor: desc, Apply: handler}); e != nil {
		t.Fatal(e)
	}
	compile := func(op string) (*al.Plan, error) {
		f, e := textdsl.Parse([]byte("loom 1; formula first; input rows: records; find selected then " + op + "@1.0.0(items = $inputs.rows); output result = $steps.selected;"))
		if e != nil {
			return nil, e
		}
		return al.Compile(registry.Snapshot(), f)
	}
	if _, e := compile("fixture.read"); !al.Is(e, al.Denied) || len(seen) != 0 {
		t.Fatal(e, seen)
	}
	p, e := compile("fixture.match")
	if e != nil {
		t.Fatal(e)
	}
	row := func(v string) al.Inputs { return al.Inputs{"v": v} }
	run := func(ctx context.Context, rows []any) (al.Inputs, error) {
		return p.Execute(ctx, al.Inputs{"rows": rows}, al.Limits{})
	}
	ctx := context.Background()
	source := row("match")
	got, e := run(ctx, []any{row("no"), row("no"), source, row("sentinel")})
	if e != nil || !reflect.DeepEqual(got["result"], al.Inputs{"found": true, "index": int64(2), "item": source}) ||
		source["v"] != "match" || strings.Join(seen, ",") != "no,no,match" {
		t.Fatal(got, e, seen, source)
	}
	for _, items := range [][]any{{}, {row("no"), row("no")}} {
		seen = nil
		got, e := run(ctx, items)
		if e != nil || len(seen) != len(items) || !reflect.DeepEqual(got["result"], al.Inputs{"found": false, "index": nil, "item": nil}) {
			t.Fatal(got, e, seen)
		}
	}
	seen = nil
	large := make([]any, al.MaxFilterItems+1)
	for i := range large {
		large[i] = source
	}
	if got, e := run(ctx, large); got != nil || !al.Is(e, al.Limit) || len(seen) != 0 {
		t.Fatal(got, e, seen)
	}
	if got, e := run(ctx, []any{row("error"), source}); got != nil || !al.Is(e, al.Invalid) || strings.Join(seen, ",") != "error" {
		t.Fatal(got, e, seen)
	}
	stop, stopNow := context.WithCancel(ctx)
	cancel = stopNow
	defer cancel()
	seen = nil
	if got, e := run(stop, []any{row("cancel"), source}); got != nil || !al.Is(e, al.Canceled) || strings.Join(seen, ",") != "cancel" {
		t.Fatal(got, e, seen)
	}
}
