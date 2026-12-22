package lab

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestDraftIntLiteralGridNoApply(t *testing.T) {
	var registry al.Registry
	calls := 0
	spec := al.Spec{Name: "fixture.gate", Version: "1.0.0", Inputs: al.Ports{
		"x": al.Int, "y": al.Int, "left": al.Int, "right": al.Int,
	}, Output: al.Bool, Effect: al.Pure}
	if err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		return in["x"].(int64) > in["left"].(int64) && in["y"].(int64) > in["right"].(int64), nil
	}}); err != nil {
		t.Fatal(err)
	}
	atoms := registry.Snapshot()
	const plain = `loom 1; formula check_grid;
input x:int64; input y:int64;
let gate=fixture.gate@1.0.0(x=$inputs.x,y=$inputs.y,left=-1,right=-1); output result=$steps.gate;`
	contract := DraftContract{Description: "closed grid", Inputs: al.Ports{"x": al.Int, "y": al.Int},
		Outputs: al.Ports{"result": al.Bool}, Allow: []string{spec.Key()}}
	plan, err := textdsl.CompileWorkflowDocument([]byte(plain), al.Compiler{Atoms: atoms})
	if err != nil {
		t.Fatal(err)
	}
	axes := [2]IntLiteralGridAxis{{Step: "gate", Port: "left", Values: []int64{1, -1}},
		{Step: "gate", Port: "right", Values: []int64{1, -1}}}
	scenario := func(id string, x, y int64, pass bool) Scenario {
		return Scenario{ID: id, Input: al.Inputs{"x": x, "y": y}, Expected: al.Inputs{"result": pass}}
	}
	cases := []Scenario{scenario("pass", 2, 2, true), scenario("low-x", 1, 4, false), scenario("low-y", 4, 1, false)}
	b := IntLiteralGridBudget{MaxRuns: 15, MaxStepsPerRun: 1}
	report, err := AuditIntLiteralGrid(t.Context(), atoms, contract, []byte(plain), plan.Hash(), axes, cases, b)
	if err != nil || calls != 15 {
		t.Fatal(err, calls)
	}
	calls = 0
	wire := func(v IntLiteralGridReport) []byte {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return append(raw, '\n')
	}
	original := wire(report)
	draft := func(ctx context.Context, raw []byte, values [2]int64) (IntLiteralGridDraft, error) {
		return DraftIntLiteralGrid(ctx, atoms, contract, []byte(plain), plan.Hash(), axes, cases, b, raw, values)
	}
	// Explicitly select the lower scoring pair; no winner or rerun.
	got, err := draft(t.Context(), original, [2]int64{-1, 1})
	wantSource := strings.Replace(plain, "right=-1", "right=1", 1)
	want, wantErr := textdsl.CompileWorkflowDocument([]byte(wantSource), al.Compiler{Atoms: atoms})
	if err != nil || wantErr != nil || calls != 0 || got.CandidatePlan != want.Hash() ||
		string(got.Formula) != string(want.Canonical()) || got.IncumbentPlan != plan.Hash() {
		t.Fatal("selected draft differs or executed", err, wantErr, calls)
	}
	report.Trials[1].PlanHash = report.Trials[2].PlanHash
	for _, tc := range []struct {
		raw  []byte
		pair [2]int64
		code al.Code
	}{
		{original, [2]int64{5, 1}, al.Invalid},
		{original[:len(original)-1], [2]int64{-1, 1}, al.Invalid},
		{append([]byte(`{"schema":1,`), original[1:]...), [2]int64{-1, 1}, al.Invalid},
		{wire(report), [2]int64{-1, 1}, al.Conflict},
	} {
		got, err = draft(t.Context(), tc.raw, tc.pair)
		if !al.Is(err, tc.code) || got.Formula != nil || calls != 0 {
			t.Fatal("refusal emitted a draft or executed", err, calls)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err = draft(ctx, original, [2]int64{-1, 1})
	if !al.Is(err, al.Canceled) || got.Formula != nil || calls != 0 {
		t.Fatal("cancellation emitted a draft or executed", err, calls)
	}
}
