package lab

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCompareDraftsDetailed(t *testing.T) {
	ctx := context.Background()
	var r al.Registry
	calls := map[string]int{}
	for _, name := range []string{"before", "after"} {
		err := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				calls[name]++
				x := in["x"].(int64)
				if name == "after" && x == 1 {
					return nil, al.Reject(al.Invalid)
				}
				if name == "after" && x == math.MaxInt64 {
					return x - 1, nil
				}
				return x, nil
			}})
		if err != nil {
			t.Fatal(err)
		}
	}
	formula := func(name string) []byte {
		return []byte(`{"schema":1,"name":"detail","inputs":{"x":"int64"},"steps":[{"id":"s","use":"fixture.` + name + `@1.0.0","with":{"x":{"ref":"inputs.x"}}}],"outputs":{"z":{"ref":"steps.s"},"a":{"ref":"steps.s"}}}`)
	}
	c := DraftContract{Description: "local cases", Inputs: al.Ports{"x": al.Int}, Outputs: al.Ports{"z": al.Int, "a": al.Int}, Allow: []string{"fixture.before@1.0.0", "fixture.after@1.0.0"}}
	testCase := func(i string, x, z, a int64) Scenario {
		return Scenario{ID: i, Input: al.Inputs{"x": x}, Expected: al.Inputs{"z": z, "a": a}}
	}
	cases := []Scenario{testCase("private-done", 0, 0, 0), testCase("private-bound", math.MaxInt64, math.MaxInt64, math.MaxInt64), testCase("private-code", 1, 1, 1), testCase("private-both", 2, 292922, 2)}
	got, err := CompareDraftsDetailed(ctx, r.Snapshot(), c, formula("before"), formula("after"), cases)
	want := []DraftCaseDifference{
		{CaseIndex: 1, Incumbent: "correct", Candidate: "wrong", CandidateWrongOutputs: []string{"a", "z"}},
		{CaseIndex: 2, Incumbent: "correct", Candidate: "failed", CandidateCode: al.Invalid},
		{CaseIndex: 3, Incumbent: "wrong", Candidate: "wrong", IncumbentWrongOutputs: []string{"z"}, CandidateWrongOutputs: []string{"z"}},
	}
	if err != nil || !reflect.DeepEqual(got.Differences, want) || got.Comparison.Regressions != 2 || got.Comparison.OutputDisagreements != 1 {
		t.Fatal(got, err)
	}
	if calls["before"] != len(cases) || calls["after"] != len(cases) {
		t.Fatal(calls)
	}
	raw, _ := json.Marshal(got)
	for _, s := range []string{"private-", "292922", "9223372036854775807"} {
		if strings.Contains(string(raw), s) {
			t.Fatal(string(raw))
		}
	}
	plain, err := CompareDrafts(ctx, r.Snapshot(), c, formula("before"), formula("after"), cases)
	if err != nil || plain != got.Comparison {
		t.Fatal(plain, err)
	}
	before := calls["before"]
	if g, e := CompareDraftsDetailed(ctx, r.Snapshot(), c, formula("before"), formula("unlisted"), cases); e == nil || !reflect.DeepEqual(g, DetailedDraftComparison{}) || calls["before"] != before {
		t.Fatal(g, e, calls)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if g, e := CompareDraftsDetailed(canceled, r.Snapshot(), c, formula("before"), formula("after"), cases); !al.Is(e, al.Canceled) || !reflect.DeepEqual(g, DetailedDraftComparison{}) {
		t.Fatal(g, e)
	}
	if diagnosticCode(al.Code("private-handler-text")) != al.Failed {
		t.Fatal("unknown code leaked")
	}
	d := draftDetails{bytes: MaxDraftDetailsBytes}
	if e := d.add(0, al.Inputs{}, nil, nil, al.Invalid, al.Invalid, false, false); !al.Is(e, al.Limit) || len(d.rows) != 0 {
		t.Fatal(e, d)
	}
}
