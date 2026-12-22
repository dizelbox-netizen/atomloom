package atomloom

import (
	"context"
	"reflect"
	"testing"
)

func TestExecutePreviewIFSameOutputDifferentActualArms(t *testing.T) {
	r := new(Registry)
	var calls []string
	for _, entry := range []struct {
		name   string
		effect Effect
		fail   bool
	}{
		{"fixture.yes", Pure, false}, {"fixture.no", Pure, false}, {"fixture.fail", Pure, true}, {"fixture.effect", Write, false},
	} {
		var caps []string
		if entry.effect != Pure {
			caps = []string{"fixture.write"}
		}
		if e := r.Register(Func{Descriptor: Spec{Name: entry.name, Version: "1.0.0", Inputs: Ports{}, Output: Int, Effect: entry.effect, Capabilities: caps},
			Apply: func(context.Context, Inputs) (any, error) {
				calls = append(calls, entry.name)
				if entry.fail {
					return nil, Reject(Failed)
				}
				return int64(4), nil
			}}); e != nil {
			t.Fatal(e)
		}
	}
	create := func(alt string, later bool) Formula {
		f := New("if-preview", Ports{"allowed": Bool})
		f.Outputs["value"] = f.Block("chosen", "fixture.yes@1.0.0", Args{"when": Ref("inputs.allowed")}, Control{Op: "if", Cases: map[string]string{"else": "fixture." + alt + "@1.0.0"}})
		if later {
			f.Add("failure", "fixture.fail@1.0.0", Args{}, "chosen")
		}
		return f
	}
	c := Compiler{Atoms: r.Snapshot(), Allow: map[Effect]bool{Write: true}}
	p, e := c.Compile(create("no", false))
	if e != nil {
		t.Fatal(e)
	}
	for _, trial := range []struct {
		condition bool
		arm, op   string
	}{{true, "then", "fixture.yes"}, {false, "else", "fixture.no"}} {
		calls = nil
		out, receipts, err := p.ExecutePreviewIF(context.Background(), Inputs{"allowed": trial.condition}, Limits{})
		if err != nil || out["value"] != int64(4) || !reflect.DeepEqual(calls, []string{trial.op}) ||
			!reflect.DeepEqual(receipts, []PreviewIFBranch{{"chosen", trial.arm, trial.op + "@1.0.0"}}) {
			t.Fatal(calls, out, receipts, err)
		}
	}
	p, e = c.Compile(create("effect", false))
	if e != nil {
		t.Fatal(e)
	}
	calls = nil
	out, receipt, e := p.ExecutePreviewIF(context.Background(), Inputs{"allowed": true}, Limits{})
	if CodeOf(e) != Denied || out != nil || receipt != nil || len(calls) != 0 {
		t.Fatal(out, receipt, calls, e)
	}
	p, e = c.Compile(create("no", true))
	if e != nil {
		t.Fatal(e)
	}
	out, receipt, e = p.ExecutePreviewIF(context.Background(), Inputs{"allowed": false}, Limits{})
	if CodeOf(e) != Failed || out != nil || receipt != nil || !reflect.DeepEqual(calls, []string{"fixture.no", "fixture.fail"}) {
		t.Fatal(out, receipt, calls, e)
	}
}
