package atomloom_test

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func batch(t testing.TB, n int) (*al.Plan, al.Inputs) {
	var r al.Registry
	a := al.Func{Descriptor: al.Spec{Name: "test.item", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.String, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) {
		id := i["item"].(al.Inputs)["id"]
		if id == "11" {
			return nil, al.Reject(al.Temporary)
		}
		if id == "507" {
			return nil, al.Reject(al.Invalid)
		}
		return id, nil
	}}
	r.Register(a)
	f := al.New("batch", al.Ports{"items": al.Records})
	f.Outputs["out"] = f.Block("map", a.Spec().Key(), al.Args{"items": al.Ref("inputs.items")}, al.Control{Op: "map", Workers: 8, Batch: 500, Collect: true})
	p, e := al.Compile(r.Snapshot(), f)
	if e != nil {
		t.Fatal(e)
	}
	xs := make([]any, n)
	for j := range xs {
		xs[j] = al.Inputs{"id": strconv.Itoa(j)}
	}
	return p, al.Inputs{"items": xs}
}

func TestMap10000(t *testing.T) {
	p, in := batch(t, 10000)
	ctx := context.Background()
	v, e := p.Execute(ctx, in, al.Limits{Workers: 8})
	if e != nil {
		t.Fatal(e)
	}
	out := v["out"].([]any)
	if len(out) != 10000 {
		t.Fatal(len(out))
	}
	for j, row := range out {
		o := row.(al.Inputs)
		if o["id"] != strconv.Itoa(j) || j != 11 && j != 507 && o["value"] != o["id"] || j == 11 && o["error"] != "temporary" || j == 507 && o["error"] != "invalid_input" {
			t.Fatal(j)
		}
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = p.Run(c, in); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	if _, e = p.Execute(ctx, in, al.Limits{Timeout: time.Nanosecond}); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	in["items"].([]any)[1] = in["items"].([]any)[0]
	if _, e = p.Run(ctx, in); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
}

func BenchmarkBatch(b *testing.B) {
	p, in := batch(b, 10000)
	b.ResetTimer()
	for range b.N {
		if _, e := p.Execute(context.Background(), in, al.Limits{Workers: 8}); e != nil {
			b.Fatal(e)
		}
	}
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }
func (c *clock) Sleep(ctx context.Context, d time.Duration) error {
	c.now = c.now.Add(d)
	return ctx.Err()
}

func TestControl(t *testing.T) {
	var r al.Registry
	r.Register(echo())
	a := echo()
	a.Descriptor.Name = "test.flaky"
	var tries atomic.Int32
	a.Apply = func(_ context.Context, i al.Inputs) (any, error) {
		if tries.Add(1) == 1 {
			return nil, al.Reject(al.Temporary)
		}
		return i["n"], nil
	}
	r.Register(a)
	key := echo().Spec().Key()
	alt := map[string]string{"else": key}
	for _, ctrl := range []al.Control{{Op: "if", Cases: alt}, {Op: "assert"}, {Op: "switch", Cases: alt}, {Op: "retry", Attempts: 2, DelayMS: 5}, {Op: "fallback", Cases: alt}, {Op: "parallel", Cases: alt, Workers: 8}} {
		f := al.New("control", al.Ports{})
		args := al.Args{"n": al.Value(9)}
		k := key
		switch ctrl.Op {
		case "if", "assert":
			args["when"] = al.Value(ctrl.Op == "assert")
		case "switch":
			args["when"] = al.Value("else")
		case "fallback", "retry":
			tries.Store(0)
			k = a.Spec().Key()
		}
		f.Outputs["out"] = f.Block("one", k, args, ctrl)
		outer := al.New("outer", al.Ports{})
		outer.Outputs["v"] = outer.Block("nested", "child@1.0.0", al.Args{}, al.Control{Op: "parallel", Workers: 3, Cases: map[string]string{"other": "child@1.0.0"}})
		compiler := al.Compiler{Atoms: r.Snapshot(), Formulas: map[string]al.Formula{"child@1.0.0": f}}
		p, e := compiler.Compile(outer)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = p.Execute(context.Background(), nil, al.Limits{Workers: 1, Clock: &clock{}}); e != nil {
			t.Fatal(e)
		}
		if _, e = p.Execute(context.Background(), nil, al.Limits{Workers: 2, Steps: 1}); !al.Is(e, al.Limit) {
			t.Fatal(e)
		}
		compiler.Formulas["child@1.0.0"] = outer
		if _, e = compiler.Compile(outer); e == nil {
			t.Fatal("recursion")
		}
	}
}

func TestNestedMutationCannotBeRetried(t *testing.T) {
	var r al.Registry
	child := al.New("child", al.Ports{})
	for _, effect := range []al.Effect{al.Write, al.Read} {
		a := echo()
		a.Descriptor.Name = "test." + string(effect)
		a.Descriptor.Effect = effect
		a.Descriptor.Capabilities = []string{"test." + string(effect)}
		if err := r.Register(a); err != nil {
			t.Fatal(err)
		}
		child.Outputs[string(effect)] = child.Add("step"+string(effect), a.Spec().Key(), al.Args{"n": al.Value(1)})
	}
	// Explicitly place the read after the write, regardless of lexical order.
	child.Steps[1].Depends = []string{"stepwrite"}
	parent := al.New("parent", al.Ports{})
	parent.Outputs["result"] = parent.Block("outer", "child@1.0.0", al.Args{}, al.Control{Op: "retry", Attempts: 2})
	c := al.Compiler{Atoms: r.Snapshot(), Formulas: map[string]al.Formula{"child@1.0.0": child}, Allow: map[al.Effect]bool{al.Write: true, al.Read: true}}
	if _, err := c.Compile(parent); !al.Is(err, al.Denied) {
		t.Fatalf("retry over a nested write: %v", err)
	}
}
