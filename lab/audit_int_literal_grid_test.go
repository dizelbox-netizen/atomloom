package lab

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestAuditIntLiteralGridNoPartialAndLiterals(t *testing.T) {
	var registry al.Registry
	calls := 0
	var stop context.CancelFunc
	spec := al.Spec{Name: "fixture.gate", Version: "1.0.0", Inputs: al.Ports{
		"x": al.Int, "y": al.Int, "left": al.Int, "right": al.Int,
	}, Output: al.Bool, Effect: al.Pure}
	if err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		if stop != nil && calls == 4 {
			stop()
		}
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
	collision := axes
	collision[1].Port = "left"
	ref := axes
	ref[0].Port = "x"
	duplicate := axes
	duplicate[0].Values = []int64{1, 1}
	tooMany := axes
	tooMany[0].Values = []int64{0, 1, 2, 3, 4}
	caseSteps := slices.Clone(cases)
	caseSteps[0].MaxSteps = 2
	for _, tc := range []struct {
		axes   [2]IntLiteralGridAxis
		cases  []Scenario
		pin    string
		budget IntLiteralGridBudget
		code   al.Code
	}{
		{collision, cases, plan.Hash(), b, al.Invalid},
		{ref, cases, plan.Hash(), b, al.Invalid},
		{duplicate, cases, plan.Hash(), b, al.Invalid},
		{tooMany, cases, plan.Hash(), b, al.Limit},
		{axes, cases, strings.Repeat("0", 64), b, al.Conflict},
		{axes, cases, plan.Hash(), IntLiteralGridBudget{MaxRuns: 14, MaxStepsPerRun: 1}, al.Limit},
		{axes, caseSteps, plan.Hash(), b, al.Limit},
	} {
		got, err := AuditIntLiteralGrid(t.Context(), atoms, contract, []byte(plain), tc.pin, tc.axes, tc.cases, tc.budget)
		if got.Trials != nil || !al.Is(err, tc.code) || calls != 0 {
			t.Fatalf("preflight did not refuse before Apply: %v / %v / %d", got, err, calls)
		}
	}
	got, err := AuditIntLiteralGrid(t.Context(), atoms, contract, []byte(plain), plan.Hash(), axes, cases, b)
	if err != nil || calls != 15 || got.Runs != 15 || got.Baseline.Correct != 1 || len(got.Trials) != 4 ||
		axes[0].Values[0] != 1 || got.Trials[0].PlanHash != plan.Hash() {
		t.Fatalf("grid differs: %v / %v / %d", got, err, calls)
	}
	for i, values := range [][2]int64{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}} {
		row := got.Trials[i]
		improved := []int{0, 1, 1, 2}[i]
		if row.Values != values || row.Improvements != improved || row.Correct != 1+improved || row.Regressions != 0 || row.Failed != 0 {
			t.Fatalf("oracle differs at %d: %v", i, row)
		}
	}
	calls = 0
	bounds := axes
	bounds[0].Values = []int64{math.MaxInt64, math.MinInt64}
	got, err = AuditIntLiteralGrid(t.Context(), atoms, contract, []byte(plain), plan.Hash(), bounds, cases, b)
	if err != nil || got.Trials[0].Values[0] != math.MinInt64 || got.Trials[3].Values[0] != math.MaxInt64 {
		t.Fatal("signed bounds not exact")
	}
	calls = 0
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stop = cancel
	got, err = AuditIntLiteralGrid(ctx, atoms, contract, []byte(plain), plan.Hash(), axes, cases, b)
	if !al.Is(err, al.Canceled) || got.Trials != nil || got.Runs != 0 || calls != 4 {
		t.Fatalf("canceled run emitted a partial report: %v / %v / %d", got, err, calls)
	}
}
