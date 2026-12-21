package atomloom_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

type provider struct {
	calls atomic.Int32
	lost  bool
	done  sync.Map
}

func (p *provider) Apply(_ context.Context, k string, _ al.Inputs) (al.Receipt, error) {
	p.calls.Add(1)
	p.done.Store(k, true)
	if p.lost {
		return al.Receipt{}, errors.New("private")
	}
	return al.Receipt{Value: true, Confirmed: true}, nil
}

func (p *provider) Lookup(_ context.Context, k string) (al.Receipt, error) {
	_, ok := p.done.Load(k)
	return al.Receipt{Value: true, Confirmed: ok}, nil
}

func payment(t *testing.T, db al.Store) (*al.Plan, *al.Guard, *provider, al.Inputs) {
	var reg al.Registry
	key := "demo.pay@1.0.0"
	ports := al.Ports{"minor": al.Int, "who": al.String}
	a := al.Func{Descriptor: al.Spec{Name: "demo.pay", Version: "1.0.0", Inputs: ports, Output: al.Bool, Effect: al.External, Capabilities: []string{"payment"}}, Apply: func(context.Context, al.Inputs) (any, error) { panic("unmediated") }}
	if e := reg.Register(a); e != nil {
		t.Fatal(e)
	}
	f := al.New("charge", ports)
	f.Outputs["paid"] = f.Add("pay", key, al.Args{"minor": al.Ref("inputs.minor"), "who": al.Ref("inputs.who")})
	if _, e := al.Compile(reg.Snapshot(), f); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	p, e := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.External: true}}).Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	stub := &provider{}
	g := &al.Guard{Identity: al.Identity{Host: "test", Subject: "owner", Run: "once", Operation: "order"}, Store: db, Providers: map[string]al.Provider{key: stub}, Budget: map[string]int64{"USD": 100}, Describe: func(s al.Spec, i al.Inputs) (al.Terms, error) {
		return al.Terms{Resource: "book", Recipient: i["who"].(string), Minor: i["minor"].(int64), Currency: "USD", Org: "demo"}, nil
	}, Policy: func(_ context.Context, q al.Request) al.Decision {
		if q.Subject != "owner" {
			return al.Deny
		}
		return al.Ask
	}}
	return p, g, stub, al.Inputs{"minor": 90, "who": "sample"}
}

func TestApproval(t *testing.T) {
	p, g, stub, i := payment(t, &al.Memory{})
	ctx := context.Background()
	clk := &clock{now: time.Unix(100, 0)}
	var id string
	g.Notify = func(e al.Event) {
		if e.State == "waiting" {
			id = e.RequestID
		}
	}
	run := func() error { _, e := p.Execute(ctx, i, al.Limits{Guard: g, Clock: clk}); return e }
	g.Identity.Subject = "forged"
	if !al.Is(run(), al.Denied) {
		t.Fatal("actor")
	}
	g.Identity.Subject = "owner"
	if !al.Is(run(), al.Pending) {
		t.Fatal("ask")
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if al.Approve(g.Store, id, clk.now.Add(time.Minute)) == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal("approval race")
	}
	i["who"] = "changed"
	if !al.Is(run(), al.Pending) {
		t.Fatal("changed parameters")
	}
	i["who"] = "sample"
	stub.lost = true
	if e := run(); !al.Is(e, al.Unknown) || strings.Contains(e.Error(), "private") {
		t.Fatal(e)
	}
	if e := run(); e != nil {
		t.Fatal(e)
	}
	if e := run(); e != nil || stub.calls.Load() != 1 {
		t.Fatal(e, stub.calls.Load())
	}
	g.Identity.Operation = "second"
	if !al.Is(run(), al.Pending) {
		t.Fatal()
	}
	al.Approve(g.Store, id, clk.now)
	if !al.Is(run(), al.Denied) {
		t.Fatal("expired")
	}
	g.Policy = func(context.Context, al.Request) al.Decision { return al.Allow }
	if !al.Is(run(), al.Denied) {
		t.Fatal("budget")
	}
	g.Identity.Operation = "third"
	g.Budget["USD"] = 1000
	var calls int
	g.Policy = func(context.Context, al.Request) al.Decision {
		calls++
		if calls == 1 {
			return al.Allow
		}
		return al.Deny
	}
	if !al.Is(run(), al.Denied) || stub.calls.Load() != 1 {
		t.Fatal("revoked")
	}
}

func TestSimulationAndRule(t *testing.T) {
	p, g, stub, i := payment(t, &al.Memory{})
	ctx := context.Background()
	rule := al.Rule{ID: "small", Version: "1.0.0", Subject: "owner", Host: "test", Atom: "demo.pay@1.0.0", Resource: "book", Org: "demo", Recipient: "sample", Currency: "USD", Until: time.Unix(10, 0), Maximum: 90}
	g.Policy = func(_ context.Context, q al.Request) al.Decision {
		if rule.Match(q, time.Unix(1, 0)) {
			return al.Allow
		}
		return al.Ask
	}
	i["minor"] = 91
	if _, e := p.Execute(ctx, i, al.Limits{Guard: g}); !al.Is(e, al.Pending) {
		t.Fatal(e)
	}
	i["minor"] = 90
	l := al.Limits{Guard: g, Simulate: map[string]func(context.Context, al.Inputs) (any, error){}, OnSimulation: func(al.Event) {}}
	if _, e := p.Execute(ctx, i, l); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	l.Simulate[rule.Atom] = func(context.Context, al.Inputs) (any, error) { return true, nil }
	if _, e := p.Execute(ctx, i, l); e != nil || stub.calls.Load() != 0 {
		t.Fatal(e)
	}
	if _, e := p.Execute(ctx, i, al.Limits{Guard: g}); e != nil || stub.calls.Load() != 1 {
		t.Fatal(e)
	}
}

func TestCheckpointCannotCrossTrustBoundaries(t *testing.T) {
	p, g, provider, in := payment(t, &al.Memory{})
	cp := new(al.Checkpoint)
	l := al.Limits{Guard: g, Checkpoint: cp}
	g.Policy = func(context.Context, al.Request) al.Decision { return al.Allow }
	if _, err := p.Execute(context.Background(), in, l); err != nil {
		t.Fatal(err)
	}
	owner := g.Identity.Subject
	g.Identity.Subject = "another"
	if _, err := p.Execute(context.Background(), in, l); !al.Is(err, al.Conflict) {
		t.Fatalf("checkpoint moved to another owner: %v", err)
	}
	g.Identity.Subject = owner
	l.Simulate = map[string]func(context.Context, al.Inputs) (any, error){}
	if _, err := p.Execute(context.Background(), in, l); !al.Is(err, al.Conflict) {
		t.Fatalf("cross-mode replay: %v", err)
	}
	if provider.calls.Load() != 1 {
		t.Fatal("unexpected second action")
	}
}

func TestConcurrentReservation(t *testing.T) {
	p, guard, stub, inputs := payment(t, &al.Memory{})
	guard.Policy = func(context.Context, al.Request) al.Decision { return al.Allow }
	var done, denied atomic.Int32
	var wg sync.WaitGroup
	for _, op := range []string{"first", "second"} {
		g := *guard
		g.Identity.Operation = op
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Execute(context.Background(), inputs, al.Limits{Guard: &g})
			if err == nil {
				done.Add(1)
			} else if al.Is(err, al.Denied) {
				denied.Add(1)
			} else {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if done.Load() != 1 || denied.Load() != 1 || stub.calls.Load() != 1 {
		t.Fatal("budget reservation was not atomic")
	}
}

func TestMappingUsesStableBusinessID(t *testing.T) {
	var r al.Registry
	a := al.Func{Descriptor: al.Spec{Name: "sample.save", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.Bool, Effect: al.Write, Capabilities: []string{"sample.save"}}, Apply: func(context.Context, al.Inputs) (any, error) { panic("direct write") }}
	if e := r.Register(a); e != nil {
		t.Fatal(e)
	}
	f := al.New("map", al.Ports{"rows": al.Records})
	f.Outputs["done"] = f.Block("save", a.Spec().Key(), al.Args{"items": al.Ref("inputs.rows")}, al.Control{Op: "map", Batch: 1, Workers: 1})
	p, e := (al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Write: true}}).Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	stub := &provider{}
	g := &al.Guard{Identity: al.Identity{Host: "host", Subject: "user", Operation: "once", Run: "run"}, Store: &al.Memory{}, Providers: map[string]al.Provider{a.Spec().Key(): stub},
		Describe: func(_ al.Spec, in al.Inputs) (al.Terms, error) {
			return al.Terms{Resource: in["item"].(al.Inputs)["id"].(string)}, nil
		},
		Policy: func(context.Context, al.Request) al.Decision { return al.Allow }}
	for _, ids := range [][]string{{"a", "b"}, {"b", "a"}} {
		in := al.Inputs{"rows": []any{al.Inputs{"id": ids[0]}, al.Inputs{"id": ids[1]}}}
		if _, e = p.Execute(context.Background(), in, al.Limits{Guard: g}); e != nil {
			t.Fatal(e)
		}
	}
	if stub.calls.Load() != 2 {
		t.Fatal(stub.calls.Load())
	}
}
