package lab

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestBenchmarkDrafts(t *testing.T) {
	reg := std.Registry()
	var calls atomic.Int64
	if e := reg.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.measure", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			if in["text"] == "private-case-data" {
				return nil, al.Reject(al.Invalid)
			}
			return strings.TrimSpace(in["text"].(string)), nil
		},
	}); e != nil {
		t.Fatal(e)
	}
	c := DraftContract{Description: "local exact", Inputs: al.Ports{"x": al.String}, Outputs: al.Ports{"y": al.String}, Allow: []string{"text.trim@1.0.0", "fixture.measure@1.0.0"}}
	before := []byte(draftFixture)
	failed := []byte(strings.ReplaceAll(draftFixture, "text.trim@1.0.0", "fixture.measure@1.0.0"))
	after := []byte(`loom 1;
formula second;
input x: string;
let stripped = text.trim@1.0.0(text = $inputs.x);
let y = text.trim@1.0.0(text = $steps.stripped);
output y = $steps.y;
`)
	cases := []Scenario{{ID: "a", Input: al.Inputs{"x": " b "}, Expected: al.Inputs{"y": "b"}},
		{ID: "b", Input: al.Inputs{"x": "private-case-data"}, Expected: al.Inputs{"y": "private-case-data"}}}
	ctx := context.Background()
	for _, bad := range []struct {
		docs [][]byte
		code al.Code
	}{
		{[][]byte{failed, failed}, al.Conflict},
		{[][]byte{failed, after, []byte(strings.Replace(draftFixture, "text.trim@1.0.0", "text.lower@1.0.0", 1))}, al.Denied},
	} {
		if _, e := BenchmarkDrafts(ctx, reg.Snapshot(), c, bad.docs, cases); !al.Is(e, bad.code) || calls.Load() != 0 {
			t.Fatalf("preflight ran a formula: %v calls=%d", e, calls.Load())
		}
	}
	report, e := BenchmarkDrafts(ctx, reg.Snapshot(), c, [][]byte{before, failed, after}, cases)
	if e != nil || report.Cases != 2 || len(report.Candidates) != 3 || calls.Load() != 2 {
		t.Fatal(report, e, calls.Load())
	}
	first, middle, last := report.Candidates[0], report.Candidates[1], report.Candidates[2]
	if !first.Comparable || first.NativeCalls != 2 || !last.Comparable || last.NativeCalls != 4 || middle.Comparable ||
		middle.Failed != 1 || middle.RunStats != nil || middle.Correct != 1 {
		t.Fatalf("wrong benchmark %+v", report)
	}
	raw, e := json.Marshal(report)
	if e != nil || strings.Contains(string(raw), "private-case-data") {
		t.Fatalf("data escaped: %s (%v)", raw, e)
	}
}
