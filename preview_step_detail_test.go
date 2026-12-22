package atomloom

import (
	"context"
	"testing"
)

func TestPreviewStepDetailCancelAndHooks(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := new(Registry)
	n := 0
	if e := r.Register(Func{Descriptor: Spec{Name: "fixture.cancel", Version: "1.0.0", Inputs: Ports{}, Output: Int, Effect: Pure}, Apply: func(context.Context, Inputs) (any, error) { n++; cancel(); return int64(1), nil }}); e != nil {
		t.Fatal(e)
	}
	f := New("example", Ports{})
	ref := f.Add("only", "fixture.cancel@1.0.0", Args{})
	f.Outputs["result"] = ref
	p, e := Compile(r.Snapshot(), f)
	if e != nil {
		t.Fatal(e)
	}
	if d, e := p.ExecutePreviewStepDetail(ctx, Inputs{}, Limits{OnStep: func(string, int, int) { t.Fatal("hook") }}, "only", p.Hash()); !Is(e, Denied) || d != (PreviewStepDetail{}) || n != 0 {
		t.Fatal("host hook permitted")
	}
	if d, e := p.ExecutePreviewStepDetail(ctx, Inputs{}, Limits{}, "only", p.Hash()); !Is(e, Canceled) || d != (PreviewStepDetail{}) || n != 1 {
		t.Fatal("cancellation disclosed selected details")
	}
}
