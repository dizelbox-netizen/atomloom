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

func TestScanPortable(t *testing.T) {
	get := func(name string) []byte {
		t.Helper()
		b, e := os.ReadFile("../examples/pure-scan/" + name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	b, e := textdsl.ParseBundle(get("stocktake.loom"))
	if e != nil {
		t.Fatal(e)
	}
	comp := al.Compiler{Atoms: std.Registry().Snapshot()}
	p, e := b.Compile(comp)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(b.JSONDocument(p))
	if e != nil {
		t.Fatal(e)
	}
	text, e := textdsl.RenderDocumentJSON(raw)
	if e != nil {
		t.Fatal(e)
	}
	for _, wire := range [][]byte{raw, text} {
		q, e := textdsl.CompileWorkflowDocument(wire, comp)
		if e != nil || q.Hash() != p.Hash() {
			t.Fatal(e)
		}
		in, e := al.Decode(get("input.json"))
		if e != nil {
			t.Fatal(e)
		}
		want, e := al.Decode(get("expected.json"))
		if e != nil {
			t.Fatal(e)
		}
		got, e := q.Execute(context.Background(), in.(al.Inputs), al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, e)
		}
	}
}

func TestScanSnapshotsLimitCancel(t *testing.T) {
	var registry al.Registry
	var seen []string
	var stop context.CancelFunc
	desc := al.Spec{Name: "fixture.reduce", Version: "1.0.0", Inputs: al.Ports{"state": al.Object, "item": al.Object}, Output: al.Object, Effect: al.Pure}
	h := func(_ context.Context, in al.Inputs) (any, error) {
		label := in["item"].(al.Inputs)["label"].(string)
		seen = append(seen, label)
		if label == "stop" {
			stop()
		}
		st := in["state"].(al.Inputs)
		st["label"] = label
		return st, nil
	}
	if e := registry.Register(al.Func{Descriptor: desc, Apply: h}); e != nil {
		t.Fatal(e)
	}
	compile := func(op string) (*al.Plan, error) {
		f, e := textdsl.Parse([]byte("loom 1; formula prefix; input rows: records; input initial: object; scan snapshots then " + op + "@1.0.0(items = $inputs.rows, state = $inputs.initial); output snapshots = $steps.snapshots;"))
		if e != nil {
			return nil, e
		}
		return al.Compile(registry.Snapshot(), f)
	}
	desc.Name, desc.Effect, desc.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if e := registry.Register(al.Func{Descriptor: desc, Apply: h}); e != nil {
		t.Fatal(e)
	}
	if _, e := compile("fixture.read"); !al.Is(e, al.Denied) || len(seen) != 0 {
		t.Fatal(e, seen)
	}
	p, e := compile("fixture.reduce")
	if e != nil {
		t.Fatal(e)
	}
	run := func(ctx context.Context, items []any, initial al.Inputs, bytes int) (al.Inputs, error) {
		return p.Execute(ctx, al.Inputs{"rows": items, "initial": initial}, al.Limits{Bytes: bytes})
	}
	row := func(s string) al.Inputs { return al.Inputs{"label": s} }
	start := row("start")
	out, e := run(context.Background(), []any{row("A"), row("B"), row("A")}, start, 4<<20)
	if e != nil || !reflect.DeepEqual(out["snapshots"], []any{row("A"), row("B"), row("A")}) || start["label"] != "start" {
		t.Fatal(out, e, start)
	}
	rows := out["snapshots"].([]any)
	rows[2].(al.Inputs)["label"] = "unrelated"
	if rows[0].(al.Inputs)["label"] != "A" {
		t.Fatal("aliased snapshots")
	}
	out, e = run(context.Background(), []any{}, start, 4<<20)
	if e != nil || !reflect.DeepEqual(out["snapshots"], []any{}) {
		t.Fatal(out, e)
	}
	large := make([]any, al.MaxFoldItems+1)
	for i := range large {
		large[i] = row("A")
	}
	seen = nil
	if out, e := run(context.Background(), large, start, 4<<20); out != nil || !al.Is(e, al.Limit) || len(seen) != 0 {
		t.Fatal(out, e, len(seen))
	}
	ctx, cancel := context.WithCancel(context.Background())
	stop = cancel
	defer cancel()
	if out, e := run(ctx, []any{row("A"), row("stop"), row("C")}, start, 4<<20); out != nil || !al.Is(e, al.Canceled) || strings.Join(seen, ",") != "A,stop" {
		t.Fatal(out, e, seen)
	}
	seen = nil
	wide := al.Inputs{"memo": strings.Repeat("q", 163000)}
	if out, e := run(context.Background(), []any{row("1"), row("2"), row("3"), row("4"), row("5")}, wide, 4<<20); out != nil || !al.Is(e, al.Limit) || len(seen) != 4 {
		t.Fatal(out, e, len(seen))
	}
}
