package studio

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioVisualCompiledCallDAG(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const secret = "SYNTHETIC_LITERAL_NOT_IN_GRAPH"
	const leaf = "local.leaf@1.0.0"
	const middle = "local.middle@1.0.0"
	const raw = `loom bundle 1;
def local.leaf@1.0.0 { loom 1; formula leaf; input x:string; let trim=text.trim@1.0.0(text=$inputs.x); output result=$steps.trim; }
def local.middle@1.0.0 { loom 1; formula middle; input x:string; let item=local.leaf@1.0.0(x=$inputs.x); output result=$steps.item; }
def local.dormant@1.0.0 { loom 1; formula dormant; output word="SYNTHETIC_LITERAL_NOT_IN_GRAPH"; }
entry { loom 1; formula root; input x:string; parallel both workers 2 first local.middle@1.0.0 case alternate=local.middle@1.0.0(x=$inputs.x);
let direct=local.leaf@1.0.0(x="SYNTHETIC_LITERAL_NOT_IN_GRAPH") after both; output result=$steps.direct; }`
	var r al.Registry
	if err := std.Register(&r); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	read := func(source, section string, status int) al.Inputs {
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{"action": "visual_describe", "formula": source, "section": section}, status)
	}
	check := func(section string) visualCallDAG {
		reply := read(raw, section, 200)
		wire, err := json.Marshal(reply["call_dag"])
		if err != nil || strings.Contains(string(wire), secret) || strings.Contains(string(wire), "local.dormant") {
			t.Fatal("call DAG not closed over relevant metadata")
		}
		var dag visualCallDAG
		if err := json.Unmarshal(wire, &dag); err != nil || dag.Schema != 1 || dag.Root != section ||
			dag.Source != visualBundleIdentity(raw) || dag.Plans[0].Hash != reply["hash"] {
			t.Fatal("missing exact compiled root evidence")
		}
		return dag
	}
	root, named := check(""), check(middle)
	if len(root.Plans) != 3 || len(named.Plans) != 2 || root.Plans[0].Steps[0].Control != "parallel" ||
		root.Plans[0].Steps[1].Dependencies[0] != "both" || named.Plans[1].Key != leaf {
		t.Fatal("wrong compiled roles or closure")
	}
	m := root.Plans[1]
	l := root.Plans[2]
	targets := root.Plans[0].Steps[0].Targets
	if m.Key != middle || l.Key != leaf || len(targets) != 2 || targets[0].Role != "main" || targets[1].Role != "alternate" ||
		targets[0].Plan != m.Hash || targets[1].Plan != m.Hash || root.Plans[0].Steps[1].Targets[0].Plan != l.Hash ||
		l.Inputs["x"] != al.String || l.Outputs["result"] != al.String ||
		l.Steps[0].Targets[0].Operation != "text.trim@1.0.0" || l.Steps[0].Targets[0].Plan != "" {
		t.Fatal("local identity must follow each compiled call site; native stays a leaf")
	}

	b, err := textdsl.ParseBundle([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	base := al.Compiler{Atoms: r.Snapshot()}
	compiled, err := b.Compile(base)
	if err != nil {
		t.Fatal(err)
	}
	plans, err := visualLocalCallPlans(b, base)
	if err != nil {
		t.Fatal(err)
	}
	plans[leaf] = plans[middle]
	if _, ok := buildVisualCallDAG(raw, "", compiled.Hash(), compiled, plans); ok {
		t.Fatal("mismatched child plan must omit all evidence")
	}
	cyclic := strings.Replace(raw, "text.trim@1.0.0(text=$inputs.x)", "local.middle@1.0.0(x=$inputs.x)", 1)
	read(cyclic, "", 422)

	var many strings.Builder
	many.WriteString("loom bundle 1; def local.big@1.0.0 { loom 1; formula big; ")
	for i := 0; i < visualCallDAGNodes; i++ {
		fmt.Fprintf(&many, "let s%d=text.trim@1.0.0(text=\"x\");", i)
	}
	many.WriteString("output result=$steps.s0; } entry { loom 1; formula root; let call=local.big@1.0.0(); output result=$steps.call; }")
	if reply := read(many.String(), "", 200); reply["call_dag"] != nil {
		t.Fatal("over-cap closure should omit only the optional evidence")
	}
}
