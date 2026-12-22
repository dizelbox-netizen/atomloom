package jobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func setup(t *testing.T, db al.Store, fn func(context.Context, al.Inputs) (any, error)) (*Runner, al.Compiler, al.Formula, Spec) {
	t.Helper()
	reg := new(al.Registry)
	ports := al.Ports{"state": al.Object, "config": al.Object, "tick": al.Int, "scheduled_at": al.Int}
	a := al.Func{Descriptor: al.Spec{Name: "counter.step", Version: "1.0.0", Inputs: ports, Output: al.Object, Effect: al.Pure}, Apply: fn}
	if err := reg.Register(a); err != nil {
		t.Fatal(err)
	}
	f := al.New("counter", ports)
	args := al.Args{}
	for k := range ports {
		args[k] = al.Ref("inputs." + k)
	}
	f.Outputs["state"] = f.Add("update", a.Spec().Key(), args)
	f.Outputs["result"] = al.Ref("steps.update")
	c := al.Compiler{Atoms: reg.Snapshot()}
	spec := Spec{ID: "counter", Every: time.Second, Initial: al.Inputs{"count": int64(0)}}
	r, err := New(db, c, f, spec)
	if err != nil {
		t.Fatal(err)
	}
	return r, c, f, spec
}

func increment(_ context.Context, in al.Inputs) (any, error) {
	return al.Inputs{"count": in["state"].(al.Inputs)["count"].(int64) + 1, "slot": in["scheduled_at"]}, nil
}

func TestRestartCoalescesMissedSlots(t *testing.T) {
	db := new(al.Memory)
	a, c, f, spec := setup(t, db, increment)
	ctx := context.Background()
	if _, exists, err := a.Snapshot(); exists || err != nil {
		t.Fatal(exists, err)
	}
	first, ran, err := a.Tick(ctx, time.Unix(100, 0))
	if err != nil || !ran || first.Ticks != 1 || first.State["count"] != int64(1) || first.NextDue != 101 {
		t.Fatal(first, ran, err)
	}
	a, err = New(db, c, f, spec)
	if err != nil {
		t.Fatal(err)
	}
	again, ran, err := a.Tick(ctx, time.Unix(100, 900000000))
	if err != nil || ran || again.Ticks != 1 {
		t.Fatal(again, ran, err)
	}
	later, ran, err := a.Tick(ctx, time.Unix(220, 0))
	if err != nil || !ran || later.Ticks != 2 || later.LastSlot != 220 || later.NextDue != 221 || later.State["count"] != int64(2) {
		t.Fatal(later, ran, err)
	}
	spec.Every *= 2
	b, err := New(db, c, f, spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = b.Tick(ctx, time.Unix(240, 0)); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
}

func TestFailureKeepsLastGoodResult(t *testing.T) {
	a, _, _, _ := setup(t, new(al.Memory), func(ctx context.Context, in al.Inputs) (any, error) {
		if in["tick"] == int64(2) {
			return nil, al.Reject(al.Temporary)
		}
		return increment(ctx, in)
	})
	ctx := context.Background()
	for i := range 3 {
		out, ran, err := a.Tick(ctx, time.Unix(int64(20+i), 0))
		if err != nil || !ran {
			t.Fatal(out, ran, err)
		}
		if i == 1 && (out.Error != al.Temporary || out.State["count"] != int64(1) || out.LastResult.(al.Inputs)["slot"] != int64(20) || out.Failed != 1) {
			t.Fatal(out)
		}
		if i == 2 && (out.Error != "" || out.State["count"] != int64(2) || out.Ticks != 3 || out.Succeeded != 2 || out.Failed != 1) {
			t.Fatal(out)
		}
	}
}

func TestCompetingRunnerCASAndCancellation(t *testing.T) {
	db := new(al.Memory)
	var entered sync.WaitGroup
	entered.Add(2)
	release := make(chan struct{})
	a, c, f, spec := setup(t, db, func(ctx context.Context, in al.Inputs) (any, error) {
		entered.Done()
		<-release
		return increment(ctx, in)
	})
	b, err := New(db, c, f, spec)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	out := make(chan error, 2)
	for _, job := range []*Runner{a, b} {
		go func(r *Runner) { _, _, err := r.Tick(ctx, time.Unix(20, 0)); out <- err }(job)
	}
	barrier := make(chan struct{})
	go func() { entered.Wait(); close(barrier) }()
	select {
	case <-barrier:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("runners did not enter")
	}
	close(release)
	x, y := <-out, <-out
	if (x == nil) == (y == nil) || !(al.Is(x, al.Conflict) || al.Is(y, al.Conflict)) {
		t.Fatal(x, y)
	}
	s, ok, e := a.Snapshot()
	if e != nil || !ok || s.Ticks != 1 {
		t.Fatal(s, ok, e)
	}

	cancelCtx, cancel := context.WithCancel(ctx)
	k, _, _, _ := setup(t, new(al.Memory), func(ctx context.Context, _ al.Inputs) (any, error) {
		cancel()
		return nil, ctx.Err()
	})
	if _, _, e = k.Tick(cancelCtx, time.Unix(20, 0)); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, ok, e = k.Snapshot(); e != nil || ok {
		t.Fatal(ok, e)
	}
}

func TestScheduledEffectsRejectedEvenWhenAllowed(t *testing.T) {
	r := new(al.Registry)
	a := al.Func{Descriptor: al.Spec{Name: "test.effect", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Object,
		Effect: al.Read, Capabilities: []string{"https.read"}}, Apply: func(_ context.Context, _ al.Inputs) (any, error) {
		t.Fatal("unexpected I/O")
		return nil, nil
	}}
	if err := r.Register(a); err != nil {
		t.Fatal(err)
	}
	f := al.New("test", al.Ports{"state": al.Object, "config": al.Object, "tick": al.Int, "scheduled_at": al.Int})
	f.Outputs["state"] = f.Add("read", a.Spec().Key(), al.Args{})
	_, err := New(new(al.Memory), al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}, f, Spec{ID: "test", Every: time.Second})
	if !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	sub := al.New("nested", al.Ports{})
	sub.Outputs["value"] = sub.Add("read", a.Spec().Key(), al.Args{})
	nested := al.New("outer", f.Inputs)
	nested.Outputs["state"] = nested.Add("sub", "test.nested@1.0.0", al.Args{})
	c := al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}, Formulas: map[string]al.Formula{"test.nested@1.0.0": sub}}
	plan, err := c.Compile(nested)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = NewCompiled(new(al.Memory), plan, Spec{ID: "outer", Every: time.Second}); !al.Is(err, al.Denied) {
		t.Fatalf("precompiled nested effect was not denied: %v", err)
	}

}
