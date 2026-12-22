package studio

import (
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVisualLocalControlPortContracts(t *testing.T) {
	const src = `loom bundle 1;
def local.first@1.0.0 { loom 1; formula first; input n:int64; output count=$inputs.n; }
def local.second@1.0.0 { loom 1; formula second; input n:int64; output note="private-literal-never-in-ports"; }
def local.caller@1.0.0 {
  loom 1; formula caller; input n:int64; input selected:bool;
  if choose when $inputs.selected then local.first@1.0.0 else local.second@1.0.0(n=$inputs.n);
  parallel pair workers 2 first local.first@1.0.0 case other = local.second@1.0.0(n=$inputs.n);
  output choice=$steps.choose; output both=$steps.pair;
}
entry { loom 1; formula root; input n:int64; input selected:bool;
  let call=local.caller@1.0.0(n=$inputs.n,selected=$inputs.selected); output result=$steps.call;
}
`
	var registry al.Registry
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	describe := func(section string) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", "http://127.0.0.1:7071",
			al.Inputs{"action": "visual_describe", "formula": src, "section": section}, 200)
	}
	if describe("")["control_port_contracts"] != nil {
		t.Fatal("named controls leaked into the entry section")
	}
	got := describe("local.caller@1.0.0")
	branchPlans := map[string]any{
		"local.first@1.0.0": describe("local.first@1.0.0")["hash"],
		"local.second@1.0.0": describe("local.second@1.0.0")["hash"],
	}
	row := func(role, operation, name, kind string) al.Inputs {
		return al.Inputs{"role": role, "operation": operation, "plan_sha256": branchPlans[operation],
			"inputs": al.Inputs{"n": "int64"}, "outputs": al.Inputs{name: kind}}
	}
	want := al.Inputs{
		"choose": []any{row("main", "local.first@1.0.0", "count", "int64"), row("else", "local.second@1.0.0", "note", "string")},
		"pair":   []any{row("main", "local.first@1.0.0", "count", "int64"), row("other", "local.second@1.0.0", "note", "string")},
	}
	if !reflect.DeepEqual(got["control_port_contracts"], want) {
		t.Fatalf("wrong exact local control contracts: %#v", got["control_port_contracts"])
	}
	if describe("local.first@1.0.0")["control_port_contracts"] != nil {
		t.Fatal("unrelated definition advertised caller contracts")
	}
}
