package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestLiteralTuningReceipt(t *testing.T) {
	ctx := context.Background()
	var r al.Registry
	calls := 0
	desc := al.Spec{Name: "fixture.add", Version: "1.0.0", Inputs: al.Ports{"x": al.Int, "n": al.Int}, Output: al.Int, Effect: al.Pure}
	if err := r.Register(al.Func{Descriptor: desc, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		return in["x"].(int64) + in["n"].(int64), nil
	}}); err != nil {
		t.Fatal(err)
	}
	s := r.Snapshot()
	old := []byte(`{"schema":1,"name":"review","inputs":{"x":"int64"},"steps":[{"id":"add","use":"fixture.add@1.0.0","with":{"x":{"ref":"inputs.x"},"n":{"value":0}}}],"outputs":{"y":{"ref":"steps.add"}}}`)
	f, e := al.Parse(old)
	if e != nil {
		t.Fatal(e)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	c := DraftContract{Description: "hidden-description", Inputs: al.Ports{"x": al.Int}, Outputs: al.Ports{"y": al.Int}, Allow: []string{"fixture.add@1.0.0"}}
	ex := func(id, family string, n int64) Scenario {
		return Scenario{ID: id, Family: family, Input: al.Inputs{"x": n}, Expected: al.Inputs{"y": n + 1}}
	}
	cal := []Scenario{ex("private-case", "private-family", 912345678901), ex("derived", "same-family", 81)}
	loc := IntLiteralLocation{Step: "add", Port: "n"}
	tuned, raw, pin, e := TuneIntLiteralWithReceipt(ctx, s, c, old, p.Hash(), loc, []int64{1, 2}, cal)
	if e != nil || tuned.Selected == nil || calls != 6 {
		t.Fatal(tuned, e, calls)
	}
	for _, key := range [][]byte{[]byte("private-"), []byte("hidden-description"), []byte("912345678901")} {
		if bytes.Contains(raw, key) {
			t.Fatal("fixture leak")
		}
	}
	if _, e := OpenIntLiteralTuning(raw, p.Hash()); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	receipt, e := OpenIntLiteralTuning(raw, pin)
	if e != nil {
		t.Fatal(e)
	}
	reg, held := []Scenario{ex("reg", "known", 12)}, []Scenario{ex("fresh", "unseen", 13)}
	reused := []Scenario{ex("renamed", "other", 912345678901)}
	for _, tc := range []struct {
		old, new  []byte
		reg, held []Scenario
	}{
		{old, tuned.Document, reg, reused}, {old, tuned.Document, reused, held},
		{append(bytes.Clone(old), '\n'), tuned.Document, reg, held},
		{old, append(bytes.Clone(tuned.Document), '\n'), reg, held},
	} {
		if got, e := receipt.Verify(ctx, s, tc.old, tc.new, tc.reg, tc.held); !al.Is(e, al.Conflict) || got != (SplitDraftComparison{}) || calls != 6 {
			t.Fatal(got, e, calls)
		}
	}
	got, e := receipt.Verify(ctx, s, old, tuned.Document, reg, held)
	if e != nil || got.Fresh.Improvements != 1 || got.Regression.Improvements != 1 || calls != 10 {
		t.Fatal(got, e, calls)
	}
	var malformed literalTuningReceipt
	if e = json.Unmarshal(raw, &malformed); e != nil {
		t.Fatal(e)
	}
	malformed.Value = 2
	bad, _ := json.Marshal(malformed)
	altered, e := OpenIntLiteralTuning(bad, chainDigest(bad))
	if e != nil {
		t.Fatal(e)
	}
	if got, e := altered.Verify(ctx, s, old, tuned.Document, reg, held); !al.Is(e, al.Conflict) || got != (SplitDraftComparison{}) || calls != 10 {
		t.Fatal(got, e, calls)
	}
	nobest, b, pin, e := TuneIntLiteralWithReceipt(ctx, s, c, old, p.Hash(), loc, []int64{2}, cal)
	if e != nil || nobest.Status != "no_improvement" || b != nil || pin != "" {
		t.Fatal(nobest, e)
	}
}
