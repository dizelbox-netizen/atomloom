package process

import (
	"bytes"
	"context"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

// Both branches must enter before either can return. A silent fallback to
// serial execution would hit the deadline without committing the step.
func TestPrefixCheckpointWorkersSurviveResume(t *testing.T) {
	var registry al.Registry
	var calls atomic.Int32
	ready := make(chan struct{})
	key := al.Spec{Name: "fixture.branch", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{}, Output: al.Int}
	if err := registry.Register(al.Func{Descriptor: key, Apply: func(ctx context.Context, _ al.Inputs) (any, error) {
		if calls.Add(1) == 2 {
			close(ready)
		}
		select {
		case <-ready:
			return int64(42), nil
		case <-ctx.Done():
			return nil, al.Reject(al.Canceled)
		}
	}}); err != nil {
		t.Fatal(err)
	}
	f := al.New("quote", al.Ports{})
	f.Outputs["both"] = f.Block("join", key.Key(), al.Args{}, al.Control{
		Op: "parallel", Workers: 2, Cases: map[string]string{"other": key.Key()},
	})
	plan, err := al.Compile(registry.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	db := new(al.Memory)
	h := PrefixHost{DB: db}
	ctx := t.Context()
	for n, want := range map[int]al.Code{-1: al.Invalid, 0: al.Invalid, 129: al.Limit} {
		if _, err := h.StartWithWorkers(ctx, "quote", plan, nil, prefixTestLimits(), n); !al.Is(err, want) {
			t.Fatalf("workers=%d: %v", n, err)
		}
	}
	s, err := h.StartWithWorkers(ctx, "quote", plan, nil, prefixTestLimits(), 2)
	if err != nil || calls.Load() != 0 {
		t.Fatal(s, err, calls.Load())
	}
	resumed := PrefixHost{DB: db}
	done, err := resumed.Advance(ctx, "quote", s.Revision, plan)
	if err != nil || !done.Done || done.Completed != 1 || calls.Load() != 2 {
		t.Fatal(done, err, calls.Load())
	}
	out, err := resumed.Result("quote")
	if err != nil || out["both"].(al.Inputs)["main"] != int64(42) || out["both"].(al.Inputs)["other"] != int64(42) {
		t.Fatal(out, err)
	}
	if _, err := h.Advance(ctx, "quote", s.Revision, plan); !al.Is(err, al.Conflict) || calls.Load() != 2 {
		t.Fatal("replayed a committed branch", err)
	}
}

func TestPrefixCheckpointWorkerBudgetEncoding(t *testing.T) {
	h := PrefixHost{DB: new(al.Memory)}
	p := prefixTestPlan(t, "serial", nil)
	in := al.Inputs{"n": int64(1)}
	if _, err := h.Start(t.Context(), "default", p, in, prefixTestLimits()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartWithWorkers(t.Context(), "max", p, in, prefixTestLimits(), 128); err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Update(func(s *al.State) error {
		if bytes.Contains(s.Data[prefixKey("default")], []byte("workers")) {
			t.Fatal("legacy records changed")
		}
		key := prefixKey("max")
		s.Data[key] = bytes.Replace(s.Data[key], []byte(`"workers":128`), []byte(`"workers":129`), 1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Advance(t.Context(), "max", 1, p); !al.Is(err, al.Conflict) {
		t.Fatalf("accepted invalid worker ceiling: %v", err)
	}
}
