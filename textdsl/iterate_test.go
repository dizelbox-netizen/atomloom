package textdsl_test

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"testing"
)

func TestIterateCarriesStateAndDistinguishesLimit(t *testing.T) {
	body := `loom bundle 1;
def local.next@1.0.0 {
 loom 1;
 formula next;
 input state: object;
 let n = object.get_int64@1.0.0(object = $inputs.state, field = "n");
 let inc = integer.add@1.0.0(left = $steps.n, right = 1);
 let changed = object.set_int64@1.0.0(object = $inputs.state, field = "n", value = $steps.inc);
 let done = logic.greater@1.0.0(a = $steps.inc, b = 2);
 output state = $steps.changed;
 output done = $steps.done;
}
entry {
 loom 1;
 formula loop;
 input state: object;
 iterate loop limit 3 then local.next@1.0.0(state = $inputs.state);
 output result = $steps.loop;
}
`
	b, e := textdsl.ParseBundle([]byte(body))
	if e != nil {
		t.Fatal(e)
	}
	p, e := b.Compile(al.Compiler{Atoms: std.Registry().Snapshot()})
	if e != nil {
		t.Fatal(e)
	}
	for _, test := range []struct {
		start, n, count int64
		done            bool
	}{
		{0, 3, 3, true}, {2, 3, 1, true}, {-9, -6, 3, false},
	} {
		result, e := p.Run(context.Background(), al.Inputs{"state": al.Inputs{"n": test.start}})
		if e != nil {
			t.Fatal(e)
		}
		r := result["result"].(al.Inputs)
		if r["done"] != test.done || r["iterations"] != test.count || r["state"].(al.Inputs)["n"] != test.n {
			t.Fatal(r, test)
		}
	}
	if _, e = p.Execute(context.Background(), al.Inputs{"state": al.Inputs{"n": int64(0)}}, al.Limits{Steps: 2}); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}

func TestIterateCannotWrapWrites(t *testing.T) {
	r := std.Registry()
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "test.write", Version: "1.0.0", Inputs: al.Ports{"state": al.Object}, Output: al.Object, Effect: al.Write, Capabilities: []string{"local.write"}}, Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("compile invoked write"); return nil, nil }}); e != nil {
		t.Fatal(e)
	}
	f, e := textdsl.Parse([]byte(`loom 1; formula edit; iterate loop limit 3 then test.write@1.0.0(state = {}); output result = $steps.loop;`))
	if e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Write: true}}
	if _, e = c.Compile(f); !al.Is(e, al.Denied) {
		t.Fatalf("expected denial even with host write permission: %v", e)
	}
}
