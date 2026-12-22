package lab

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestScoredHoldoutGroupsPreflightAndExactFloor(t *testing.T) {
	var reg al.Registry
	calls, runs := 0, 0
	if e := reg.Register(al.Func{Descriptor: al.Spec{Name: "tests.scored", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			n := in["n"].(int64)
			if n == -1 {
				return nil, &al.Error{Code: al.Limit, Message: "private-limit"}
			}
			return n, nil
		}}); e != nil {
		t.Fatal(e)
	}
	if e := reg.Register(al.Func{Descriptor: al.Spec{Name: "tests.scorer", Version: "1.0.0", Inputs: al.Ports{"actual": al.Object}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			runs++
			return in["actual"].(al.Inputs)["out"], nil
		}}); e != nil {
		t.Fatal(e)
	}
	s := reg.Snapshot()
	in, out := al.Ports{"n": al.Int}, al.Ports{"out": al.Int}
	p := al.New("candidate", in)
	p.Outputs["out"] = p.Add("chosen", "tests.scored@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	q := al.New("scorer", al.Ports{"actual": al.Object, "expected": al.Object})
	q.Outputs["score"] = q.Add("scored", "tests.scorer@1.0.0", al.Args{"actual": al.Ref("inputs.actual")})
	compile := func(f al.Formula) *al.Plan {
		t.Helper()
		p, e := al.Compile(s, f)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	plan, scorer := compile(p), compile(q)
	row := func(id, group string, n int64) experimentCase {
		return experimentCase{ID: id, Group: group, AsOfUnix: 100, Input: al.Inputs{"n": n}, Expected: al.Inputs{"out": int64(0)}}
	}
	orig := []experimentCase{row("a1", "common", 100), row("a2", "common", 101), row("a3", "common", 102), row("a4", "common", 103), row("b1", "rare", 1), row("b2", "rare", 2)}
	makeView := func(rows []experimentCase) (*FrozenScoredExperiment, []byte) {
		raw := experimentTestJSON(t, experimentSplit{Schema: 1, Dataset: "group-example", Revision: "1", Split: "holdout", Cases: rows})
		return &FrozenScoredExperiment{spec: ScoredExperimentSpec{Dataset: "group-example", Revision: "1", CutoffUnix: 100,
			HoldoutSHA256: chainDigest(raw), HoldoutMinMean: 60}, plan: plan, scorer: scorer, gate: draftGate{in: in, out: out}, pin: chainDigest(nil)}, raw
	}
	view, raw := makeView(orig)
	got, e := view.VerifyGroups(t.Context(), raw)
	want := ScoredHoldoutGroupsReport{Schema: 1, Status: "not_passed", PlanSHA256: plan.Hash(), ScorerPlanSHA256: scorer.Hash(),
		ArtifactSHA256: view.pin, HoldoutSHA256: chainDigest(raw), Cases: 6, Groups: 2, FailingGroups: 1, PooledPassed: true}
	if e != nil || !reflect.DeepEqual(got, want) || calls != 6 || runs != 6 {
		t.Fatal(got, e, calls, runs)
	}
	rejected := func(ctx context.Context, f *FrozenScoredExperiment, raw []byte, code al.Code, wantCalls, wantRuns int) {
		t.Helper()
		calls, runs = 0, 0
		report, err := f.VerifyGroups(ctx, raw)
		if !al.Is(err, code) || !reflect.DeepEqual(report, ScoredHoldoutGroupsReport{}) || calls != wantCalls || runs != wantRuns {
			t.Fatal(report, err, calls, runs)
		}
	}
	rejected(t.Context(), view, append(append([]byte(nil), raw...), ' '), al.Conflict, 0, 0)
	small, smallRaw := makeView(orig[:5])
	rejected(t.Context(), small, smallRaw, al.Invalid, 0, 0)
	view.excluded = []splitIdentity{identify(Scenario{ID: "previous", Family: "previous-family", Input: orig[5].Input})}
	rejected(t.Context(), view, raw, al.Conflict, 0, 0)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	rejected(canceled, view, raw, al.Canceled, 0, 0)
	failure, failRaw := makeView(append(append([]experimentCase(nil), orig[:5]...), row("b2", "rare", -1)))
	rejected(t.Context(), failure, failRaw, al.Limit, 6, 5)
	exact, exactRaw := makeView(append(append([]experimentCase(nil), orig[:4]...), row("b1", "rare", 59), row("b2", "rare", 61)))
	got, e = exact.VerifyGroups(t.Context(), exactRaw)
	if e != nil || got.Status != "passed" || !got.PooledPassed || got.FailingGroups != 0 {
		t.Fatal(got, e)
	}
}
