package lab

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCompareDraftsSplit(t *testing.T) {
	var r al.Registry
	var calls atomic.Int64
	var cancelDuring context.CancelFunc
	for _, name := range []string{"older", "newer"} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			x := in["x"].(int64)
			if x == 9 && cancelDuring != nil {
				cancelDuring()
			}
			if name == "newer" {
				x++
			}
			return x, nil
		}}); e != nil {
			t.Fatal(e)
		}
	}
	s := r.Snapshot()
	doc := func(name string) []byte {
		return []byte(`{"schema":1,"name":"split","inputs":{"x":"int64"},"steps":[{"id":"s","use":"fixture.` + name + `@1.0.0","with":{"x":{"ref":"inputs.x"}}}],"outputs":{"y":{"ref":"steps.s"}}}`)
	}
	old, next := doc("older"), doc("newer")
	f, e := al.Parse(old)
	if e != nil {
		t.Fatal(e)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	c := DraftContract{Description: "offline split", Inputs: al.Ports{"x": al.Int}, Outputs: al.Ports{"y": al.Int}, Allow: []string{"fixture.older@1.0.0", "fixture.newer@1.0.0"}}
	ex := func(id, family string, x, y int64) Scenario {
		return Scenario{ID: id, Family: family, Input: al.Inputs{"x": x}, Expected: al.Inputs{"y": y}}
	}
	oldCases := []Scenario{ex("private-r1", "private-reg", 2, 2), ex("private-r2", "private-reg", 3, 3)}
	fresh := []Scenario{ex("private-f1", "private-fresh", 9, 10)}
	ctx := context.Background()
	for _, bad := range []struct {
		pin       string
		candidate []byte
		fresh     []Scenario
		code      al.Code
	}{
		{p.Hash(), next, []Scenario{ex("private-other", "private-fresh", 2, 77)}, al.Conflict},
		{p.Hash(), next, []Scenario{ex("private-other", "private-reg", 4, 77)}, al.Conflict},
		{p.Hash(), next, []Scenario{ex("private-r1", "private-fresh", 4, 77)}, al.Invalid},
		{strings.Repeat("0", 64), next, fresh, al.Conflict},
		{p.Hash(), doc("illegal"), fresh, al.Denied},
		{p.Hash(), next, nil, al.Invalid},
		{p.Hash(), next, make([]Scenario, MaxDraftCases), al.Limit},
	} {
		got, e := CompareDraftsSplit(ctx, s, c, old, bad.candidate, bad.pin, oldCases, bad.fresh)
		if got != (SplitDraftComparison{}) || !al.Is(e, bad.code) || calls.Load() != 0 {
			t.Fatal(got, e, calls.Load())
		}
	}
	split, e := CompareDraftsSplit(ctx, s, c, old, next, p.Hash(), oldCases, fresh)
	if e != nil || split.Status != "draft_split_comparison" || split.Regression.Regressions != 2 || split.Regression.Improvements != 0 || split.Fresh.Improvements != 1 || split.Fresh.Regressions != 0 || calls.Load() != 6 {
		t.Fatal(split, e, calls.Load())
	}
	wire, _ := json.Marshal(split)
	if strings.Contains(string(wire), "private-") {
		t.Fatal("case label leaked")
	}
	separate, e := CompareDrafts(ctx, s, c, old, next, oldCases)
	if e != nil || separate != split.Regression {
		t.Fatal(separate, e)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancelDuring = cancel
	if got, e := CompareDraftsSplit(cancelCtx, s, c, old, next, p.Hash(), oldCases, fresh); got != (SplitDraftComparison{}) || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}
