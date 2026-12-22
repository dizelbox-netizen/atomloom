package studio

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestCompiledPortBindings(t *testing.T) {
	r := std.Registry()
	f, err := al.Parse([]byte(`{"schema":1,"name":"delta","inputs":{"base":"money","fee":"money"},"steps":[{"id":"diff","use":"money.subtract@1.0.0","with":{"right":{"ref":"inputs.fee"},"left":{"ref":"inputs.base"}}},{"id":"scale","use":"money.multiply@1.0.0","with":{"factor":{"value":912345678},"amount":{"ref":"steps.diff"}}}],"outputs":{"result":{"ref":"steps.scale"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := al.Compile(r.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := compiledGraph(p, p.Canonical())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]compiledPortBinding{
		"diff":  {{Port: "left", Kind: al.Money, Ref: "inputs.base"}, {Port: "right", Kind: al.Money, Ref: "inputs.fee"}},
		"scale": {{Port: "amount", Kind: al.Money, Ref: "steps.diff"}, {Port: "factor", Kind: al.Int}},
	}
	if !reflect.DeepEqual(graph.PortBindings, want) {
		t.Fatalf("got %#v", graph.PortBindings)
	}
	raw, err := json.Marshal(graph)
	if err != nil || strings.Contains(string(raw), "912345678") {
		t.Fatal("graph included literal or failed encoding", err)
	}
}

func TestPortBindingsNeverDisplaceRawPreview(t *testing.T) {
	targets := map[string][]compiledTarget{"x": {{Role: "main", Operation: "demo.atom@1.0.0"}}}
	graph := graphView{ControlTargets: targets}
	bindings := map[string][]compiledPortBinding{"x": {{Port: "input", Kind: al.String, Ref: "inputs.readable"}}}
	base, err := json.Marshal(al.Inputs{"graph": graph, "outputs": ""})
	if err != nil {
		t.Fatal(err)
	}
	reply := al.Inputs{"graph": graph, "outputs": strings.Repeat("x", maxResponse-len(base))}
	attachGraphPortBindings(reply, bindings)
	if !reflect.DeepEqual(reply["graph"], graph) {
		t.Fatal("optional data displaced an existing response field")
	}
}
