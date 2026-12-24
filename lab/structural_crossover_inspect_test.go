package lab

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStructuralCrossoverInspectionPureNoDispatch(t *testing.T) {
	r := new(al.Registry)
	var calls atomic.Int64
	for _, spec := range []al.Spec{{Name: "fixture.copy", Version: "1.0.0", Inputs: al.Ports{"value": al.Object}, Output: al.Object, Effect: al.Pure}, {Name: "fixture.effect", Version: "1.0.0", Inputs: al.Ports{"value": al.Object}, Output: al.Object, Effect: al.Read, Capabilities: []string{"fixture.read"}}} {
		if e := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls.Add(1); return in["value"], nil }}); e != nil {
			t.Fatal(e)
		}
	}
	s := r.Snapshot()
	f := al.New("receiver", al.Ports{})
	f.Outputs["result"] = f.Add("target", "fixture.copy@1.0.0", al.Args{"value": al.Value(al.Inputs{"secret_literal": "not disclosed"})})
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	raw := p.Canonical()
	pin := chainDigest(raw)
	ins, e := InspectStructuralCrossover(t.Context(), s, raw, pin, p.Hash(), raw, pin, p.Hash())
	wire, _ := json.Marshal(ins)
	if e != nil || calls.Load() != 0 || strings.Contains(string(wire), "secret_literal") || strings.Contains(string(wire), "not disclosed") || len(ins.Donor.Outputs) != 1 || len(ins.Donor.Outputs[0].Required) != 0 {
		t.Fatal(e, string(wire), calls.Load())
	}
	f = al.New("effect", al.Ports{"x": al.Object})
	f.Outputs["result"] = f.Add("target", "fixture.effect@1.0.0", al.Args{"value": al.Ref("inputs.x")})
	bad, e := (al.Compiler{Atoms: s, Allow: map[al.Effect]bool{al.Read: true}}).Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = InspectStructuralCrossover(t.Context(), s, bad.Canonical(), chainDigest(bad.Canonical()), bad.Hash(), raw, pin, p.Hash()); !al.Is(e, al.Denied) || calls.Load() != 0 {
		t.Fatal(e, calls.Load())
	}
	f = al.New("dead", al.Ports{})
	f.Outputs["result"] = f.Add("target", "fixture.copy@1.0.0", al.Args{"value": al.Value(al.Inputs{})})
	f.Add("dead", "fixture.copy@1.0.0", al.Args{"value": al.Value(al.Inputs{})})
	bad, e = al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = InspectStructuralCrossover(t.Context(), s, bad.Canonical(), chainDigest(bad.Canonical()), bad.Hash(), raw, pin, p.Hash()); !al.Is(e, al.Invalid) || calls.Load() != 0 {
		t.Fatal(e, calls.Load())
	}
}
