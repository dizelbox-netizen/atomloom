package atomloom_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerTimeoutAtom(t *testing.T, r *al.Registry, name string, effect al.Effect, apply func(context.Context, al.Inputs) (any, error)) {
	t.Helper()
	spec := al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: effect}
	if effect != al.Pure {
		spec.Capabilities = []string{"fixture.read"}
	}
	if err := r.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
}

func boundedFormula(key string, ms int) al.Formula {
	f := al.New("bounded", al.Ports{"n": al.Int})
	f.Outputs["value"] = f.Block("limited", key, al.Args{"n": al.Ref("inputs.n")}, al.Control{Op: "timeout", TimeoutMS: ms})
	return f
}

func expectTimeoutError(t *testing.T, err error, code al.Code, stage, node string) {
	t.Helper()
	var detail *al.Error
	if !errors.As(err, &detail) || detail == nil || detail.Code != code || detail.Stage != stage || detail.Node != node {
		t.Fatalf("expected %s at %s/%s, got %v", code, stage, node, err)
	}
}

func TestStepTimeoutExpiresOnceAndStopsDependents(t *testing.T) {
	var r al.Registry
	calls, after := 0, 0
	var observed time.Time
	registerTimeoutAtom(t, &r, "fixture.cooperative", al.Pure, func(ctx context.Context, in al.Inputs) (any, error) {
		calls++
		observed, _ = ctx.Deadline()
		<-ctx.Done()
		// Even an ordinary handler error returned after expiry is reported as
		// cancellation, not a retry or output from the expired step.
		return in["n"], al.Reject(al.Invalid)
	})
	registerTimeoutAtom(t, &r, "fixture.after", al.Pure, func(_ context.Context, in al.Inputs) (any, error) {
		after++
		return in["n"], nil
	})
	f := boundedFormula("fixture.cooperative@1.0.0", 100)
	f.Outputs["after"] = f.Add("after", "fixture.after@1.0.0", al.Args{"n": al.Ref("steps.limited")})
	p, err := al.Compile(r.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	parent, stop := context.WithTimeout(context.Background(), 4*time.Second)
	defer stop()
	parentDeadline, _ := parent.Deadline()
	out, err := p.Run(parent, al.Inputs{"n": int64(math.MaxInt64)})
	expectTimeoutError(t, err, al.Canceled, "run", "limited")
	if out != nil || calls != 1 || after != 0 || !observed.Before(parentDeadline) || observed.IsZero() || parent.Err() != nil {
		t.Fatalf("timeout did not preserve step-local scope: outputs=%+v calls=%d later=%d observed=%v parent=%v", out, calls, after, observed, parent.Err())
	}
}

func TestStepTimeoutHonorsParentDeadlineAndCancellation(t *testing.T) {
	var r al.Registry
	parent, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	parentDeadline, _ := parent.Deadline()
	calls := 0
	registerTimeoutAtom(t, &r, "fixture.parent", al.Pure, func(ctx context.Context, in al.Inputs) (any, error) {
		calls++
		if got, ok := ctx.Deadline(); !ok || !got.Equal(parentDeadline) {
			t.Errorf("step extended parent deadline: %v instead of %v", got, parentDeadline)
		}
		cancel()
		<-ctx.Done()
		return in["n"], nil // Late successful output may not escape.
	})
	f := boundedFormula("fixture.parent@1.0.0", al.MaxStepTimeoutMS)
	p, err := al.Compile(r.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Run(parent, al.Inputs{"n": int64(1)})
	expectTimeoutError(t, err, al.Canceled, "run", "limited")
	if out != nil || calls != 1 {
		t.Fatalf("parent cancellation leaked a result or retried: %+v calls=%d", out, calls)
	}
	out, err = p.Run(parent, al.Inputs{"n": int64(1)})
	expectTimeoutError(t, err, al.Canceled, "run", "limited")
	if out != nil || calls != 1 {
		t.Fatal("already-canceled parent dispatched timeout target")
	}
}

func TestStepTimeoutTypedSuccessNoRetryAndNestedPolicy(t *testing.T) {
	var r al.Registry
	calls, temporary, read := 0, 0, 0
	registerTimeoutAtom(t, &r, "fixture.echo", al.Pure, func(ctx context.Context, in al.Inputs) (any, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Error("timeout child has no deadline")
		}
		return in["n"], nil
	})
	registerTimeoutAtom(t, &r, "fixture.temporary", al.Pure, func(context.Context, al.Inputs) (any, error) {
		temporary++
		return nil, al.Reject(al.Temporary)
	})
	registerTimeoutAtom(t, &r, "fixture.read", al.Read, func(context.Context, al.Inputs) (any, error) {
		read++
		return nil, al.Reject(al.Failed)
	})
	inner := al.New("inner", al.Ports{"n": al.Int})
	inner.Outputs["value"] = inner.Add("echo", "fixture.echo@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	// The inactive branch would still give this nested target read authority.
	effectful := al.New("effectful", al.Ports{"n": al.Int})
	effectful.Outputs["value"] = effectful.Block("choose", "fixture.echo@1.0.0", al.Args{
		"n": al.Ref("inputs.n"), "when": al.Value(true),
	}, al.Control{Op: "if", Cases: map[string]string{"else": "fixture.read@1.0.0"}})
	compiler := al.Compiler{
		Atoms:    r.Snapshot(),
		Formulas: map[string]al.Formula{"fixture.inner@1.0.0": inner, "fixture.effectful@1.0.0": effectful},
		Allow:    map[al.Effect]bool{al.Read: true},
	}
	p, err := compiler.Compile(boundedFormula("fixture.inner@1.0.0", al.MaxStepTimeoutMS))
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Run(context.Background(), al.Inputs{"n": int64(math.MaxInt64)})
	if err != nil || out["value"].(al.Inputs)["value"] != int64(math.MaxInt64) || calls != 1 {
		t.Fatalf("bounded nested program lost exact result: %+v %v calls=%d", out, err, calls)
	}
	p, err = compiler.Compile(boundedFormula("fixture.temporary@1.0.0", al.MaxStepTimeoutMS))
	if err != nil {
		t.Fatal(err)
	}
	out, err = p.Run(context.Background(), al.Inputs{"n": int64(1)})
	expectTimeoutError(t, err, al.Temporary, "run", "limited")
	if out != nil || temporary != 1 {
		t.Fatal("timeout retried a temporary error")
	}
	for _, key := range []string{"fixture.read@1.0.0", "fixture.effectful@1.0.0"} {
		_, err := compiler.Compile(boundedFormula(key, 1))
		expectTimeoutError(t, err, al.Denied, "compile", "limited.control")
	}
	if read != 0 || calls != 1 {
		t.Fatal("validation dispatched a target")
	}
}

func TestStepTimeoutStrictJSONBounds(t *testing.T) {
	var r al.Registry
	registerTimeoutAtom(t, &r, "fixture.echo", al.Pure, func(_ context.Context, in al.Inputs) (any, error) {
		return in["n"], nil
	})
	compiler := al.Compiler{Atoms: r.Snapshot()}
	for _, tc := range []struct {
		control string
		code    al.Code
	}{
		{`{"op":"timeout","timeout_ms":1}`, ""},
		{`{"op":"timeout","timeout_ms":30000}`, ""},
		{`{"op":"timeout","timeout_ms":0}`, al.Limit},
		{`{"op":"timeout","timeout_ms":-1}`, al.Limit},
		{`{"op":"timeout","timeout_ms":30001}`, al.Limit},
		{`{"op":"timeout"}`, al.Invalid},
		{`{"op":"timeout","timeout_ms":1.0}`, al.Invalid},
		{`{"op":"timeout","timeout_ms":1e2}`, al.Invalid},
		{`{"op":"timeout","timeout_ms":"20"}`, al.Invalid},
		{`{"op":"timeout","timeout_ms":null}`, al.Invalid},
		{`{"op":"timeout","timeout_ms":20,"attempts":1}`, al.Invalid},
		{`{"op":"timeout","timeout_ms":20,"cases":{"else":"fixture.echo@1.0.0"}}`, al.Invalid},
		{`{"op":"call","timeout_ms":20}`, al.Invalid},
	} {
		t.Run(tc.control, func(t *testing.T) {
			raw := fmt.Sprintf(`{"schema":1,"name":"bounded","inputs":{"n":"int64"},"steps":[{"id":"limited","use":"fixture.echo@1.0.0","with":{"n":{"ref":"inputs.n"}},"control":%s}],"outputs":{"value":{"ref":"steps.limited"}}}`, tc.control)
			p, err := compiler.CompileJSON([]byte(raw))
			if tc.code != "" {
				if p != nil || !al.Is(err, tc.code) {
					t.Fatalf("expected %s, got %v", tc.code, err)
				}
			} else if p == nil || err != nil {
				t.Fatal(err)
			}
		})
	}
}
