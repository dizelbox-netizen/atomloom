package atomloom_test

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func traceFixture(t *testing.T, fail bool, wait chan<- struct{}) (*al.Plan, *atomic.Int64) {
	t.Helper()
	r := new(al.Registry)
	calls := new(atomic.Int64)
	for _, name := range []string{"first", "second"} {
		err := r.Register(al.Func{Descriptor: al.Spec{Name: "trace." + name, Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Pure},
			Apply: func(ctx context.Context, _ al.Inputs) (any, error) {
				calls.Add(1)
				if wait != nil {
					wait <- struct{}{}
					<-ctx.Done()
					return nil, al.Reject(al.Canceled)
				}
				if fail && name == "second" {
					return nil, al.Reject(al.Failed)
				}
				return int64(42), nil
			}})
		if err != nil {
			t.Fatal(err)
		}
	}
	f := al.New("trace_parallel", al.Ports{})
	f.Outputs["joined"] = f.Block("both", "trace.first@1.0.0", al.Args{}, al.Control{Op: "parallel", Workers: 1, Cases: map[string]string{"alt": "trace.second@1.0.0"}})
	p, err := al.Compile(r.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	return p, calls
}

func TestExecutePreviewParallelFailureAndCancellationUnknown(t *testing.T) {
	p, calls := traceFixture(t, true, nil)
	events := make(chan al.PreviewParallelTraceEvent, al.PreviewParallelTraceMaxEvents)
	out, summary, err := p.ExecutePreviewParallel(t.Context(), al.Inputs{}, al.Limits{Workers: 1}, events)
	if out != nil || err == nil || summary.Complete || summary.Truncated || summary.Events != 3 || calls.Load() != 1 {
		t.Fatal(out, summary, err, calls.Load())
	}
	if e := <-events; e.Type != "parallel_group" {
		t.Fatal(e)
	}
	if e := <-events; e.Type != "parallel_start" {
		t.Fatal(e)
	}
	if e := <-events; e.Type != "parallel_end" || e.OK == nil || *e.OK {
		t.Fatal(e)
	}
	wait := make(chan struct{}, 1)
	p, calls = traceFixture(t, false, wait)
	events = make(chan al.PreviewParallelTraceEvent, al.PreviewParallelTraceMaxEvents)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type result struct {
		out     al.Inputs
		receipt al.PreviewParallelTraceSummary
		err     error
	}
	done := make(chan result, 1)
	go func() {
		o, s, e := p.ExecutePreviewParallel(ctx, al.Inputs{}, al.Limits{Workers: 1}, events)
		done <- result{o, s, e}
	}()
	select {
	case <-wait:
	case <-time.After(time.Second):
		t.Fatal("branch never entered")
	}
	cancel()
	select {
	case got := <-done:
		if got.out != nil || got.err == nil || got.receipt.Complete || got.receipt.Truncated || calls.Load() != 1 {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled actual branch did not return")
	}
}

func TestExecutePreviewParallelBackpressureDoesNotChangeOutput(t *testing.T) {
	p, calls := traceFixture(t, false, nil)
	want := al.Inputs{"joined": al.Inputs{"alt": int64(42), "main": int64(42)}}
	var top atomic.Int64
	// An unbuffered channel with no consumer must never stall execution.
	events := make(chan al.PreviewParallelTraceEvent)
	out, summary, err := p.ExecutePreviewParallel(t.Context(), al.Inputs{}, al.Limits{Workers: 1, OnStep: func(string, int, int) { top.Add(1) }}, events)
	if err != nil || !reflect.DeepEqual(out, want) || !summary.Truncated || summary.Complete || summary.Events != 0 || calls.Load() != 2 || top.Load() != 1 {
		t.Fatal(out, summary, err)
	}
	// Bounds prevent the observer from using privileged execution modes.
	for _, l := range []al.Limits{{Checkpoint: &al.Checkpoint{}}, {Guard: &al.Guard{}}, {Simulate: map[string]func(context.Context, al.Inputs) (any, error){}}, {Clock: al.RealClock{}}} {
		out, summary, err = p.ExecutePreviewParallel(t.Context(), al.Inputs{}, l, events)
		if out != nil || !al.Is(err, al.Denied) || summary.Complete || calls.Load() != 2 {
			t.Fatal(out, summary, err)
		}
	}
}
