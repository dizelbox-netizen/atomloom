package lab

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDraftCachePairExactCompileOnly(t *testing.T) {
	var reg al.Registry
	calls := 0
	spec := al.Spec{Name: "object.get_int64", Version: "1.0.0", Inputs: al.Ports{"object": al.Object, "field": al.String}, Output: al.Int, Effect: al.Pure}
	if err := reg.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(0), nil }}); err != nil {
		t.Fatal(err)
	}
	snap := reg.Snapshot()
	f := al.New("exact-cache-spy", al.Ports{"item": al.Object, "other": al.Object})
	f.Outputs["first"] = f.Add("first", spec.Key(), al.Args{"object": al.Ref("inputs.item"), "field": al.Value("n")})
	f.Outputs["second"] = f.Add("second", spec.Key(), al.Args{"object": al.Ref("inputs.item"), "field": al.Value("n")}, "first")
	f.Outputs["other"] = f.Add("other", spec.Key(), al.Args{"object": al.Ref("inputs.other"), "field": al.Value("n")})
	raw := experimentTestJSON(t, f)
	p, err := al.Compile(snap, f)
	if err != nil {
		t.Fatal(err)
	}
	req := CachePairDraftRequest{ExpectedSource: chainDigest(raw), ExpectedPlan: p.Hash(), First: "first", Second: "second"}
	draft, err := draftCachePair(t.Context(), snap, raw, req)
	if err != nil || draft.Status != "review_only" || draft.DraftPlanSHA256 == req.ExpectedPlan ||
		draft.DraftSHA256 != chainDigest([]byte(draft.Formula)) || calls != 0 {
		t.Fatal("wrong or executed draft", err, calls)
	}
	f.Steps[0].Control = &al.Control{Op: "cache"}
	f.Steps[1].Control = &al.Control{Op: "cache"}
	want, err := json.Marshal(f)
	if err != nil || draft.Formula != string(want) {
		t.Fatal("candidate bytes differ beyond two wrappers")
	}
	repeat, err := draftCachePair(t.Context(), snap, raw, req)
	if err != nil || draft != repeat || calls != 0 {
		t.Fatal("candidate not deterministic")
	}
	reject := func(ctx context.Context, b []byte, r CachePairDraftRequest, code al.Code) {
		t.Helper()
		got, err := draftCachePair(ctx, snap, b, r)
		if !al.Is(err, code) || got != (CachePairDraft{}) || calls != 0 {
			t.Fatal("bad refusal or dispatch", err, calls)
		}
	}
	stale := append(append([]byte(nil), raw...), ' ')
	reject(t.Context(), stale, req, al.Conflict)
	req.ExpectedSource = chainDigest(stale)
	req.ExpectedPlan = strings.Repeat("0", 64)
	reject(t.Context(), stale, req, al.Conflict)
	req.ExpectedPlan = p.Hash()
	req.First, req.Second = "second", "first"
	reject(t.Context(), stale, req, al.Invalid)
	req.First, req.Second = "first", "other"
	reject(t.Context(), stale, req, al.Invalid)
	req.Second = "missing"
	reject(t.Context(), stale, req, al.Invalid)
	req.Second = "second"
	controlled := experimentTestJSON(t, f)
	req.ExpectedSource = chainDigest(controlled)
	reject(t.Context(), controlled, req, al.Denied)
	f.Steps[0].Control, f.Steps[1].Control = nil, nil
	f.Steps[1].With["object"] = al.Value(al.Inputs{"n": int64(9223372036854775807)})
	literal := experimentTestJSON(t, f)
	literalPlan, err := al.Compile(snap, f)
	if err != nil {
		t.Fatal(err)
	}
	req.ExpectedSource, req.ExpectedPlan = chainDigest(literal), literalPlan.Hash()
	reject(t.Context(), literal, req, al.Invalid)
	f.Steps[2].Use = "test.unapproved@1.0.0"
	denied := experimentTestJSON(t, f)
	req.ExpectedSource = chainDigest(denied)
	reject(t.Context(), denied, req, al.Denied)
	overflow := []byte(strings.Replace(string(literal), "9223372036854775807", "9223372036854775808", 1))
	req.ExpectedSource = chainDigest(overflow)
	reject(t.Context(), overflow, req, al.Invalid)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	reject(ctx, overflow, req, al.Canceled)
}
