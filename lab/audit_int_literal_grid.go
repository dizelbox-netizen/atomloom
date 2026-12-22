package lab

import (
	"context"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxIntGridAxisValues = 4
	MaxIntGridCases      = 16
	MaxIntGridRuns       = 256
	MaxIntGridRunSteps   = 128
)

type IntLiteralGridAxis struct {
	Step   string  `json:"step"`
	Port   string  `json:"port"`
	Values []int64 `json:"values"`
}

type IntLiteralGridBudget struct {
	MaxRuns        int `json:"max_runs"`
	MaxStepsPerRun int `json:"max_steps_per_run"`
}

type IntLiteralGridScore struct {
	Correct int `json:"correct"`
	Failed  int `json:"failed"`
}

type IntLiteralGridTrial struct {
	Values       [2]int64 `json:"values"`
	PlanHash     string   `json:"plan_hash"`
	Correct      int      `json:"correct"`
	Failed       int      `json:"failed"`
	Regressions  int      `json:"regressions"`
	Improvements int      `json:"improvements"`
}

type IntLiteralGridReport struct {
	Schema        int                   `json:"schema"`
	Status        string                `json:"status"`
	IncumbentPlan string                `json:"incumbent_plan"`
	Axes          [2]IntLiteralGridAxis `json:"axes"`
	Cases         int                   `json:"cases"`
	Runs          int                   `json:"runs"`
	Budget        IntLiteralGridBudget  `json:"budget"`
	Baseline      IntLiteralGridScore   `json:"baseline"`
	Trials        []IntLiteralGridTrial `json:"trials"`
}

// AuditIntLiteralGrid compares explicitly listed pairs of literal values on
// one fixed pure oracle workload. It returns scores only and never selects,
// produces source for, or promotes a candidate.
func AuditIntLiteralGrid(ctx context.Context, s al.Snapshot, c DraftContract, incumbent []byte, expectedPlan string, axes [2]IntLiteralGridAxis, calibration []Scenario, budget IntLiteralGridBudget) (IntLiteralGridReport, error) {
	if ctx == nil {
		return IntLiteralGridReport{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	fail := func(code al.Code) (IntLiteralGridReport, error) { return IntLiteralGridReport{}, al.Reject(code) }
	p, err := prepareIntGrid(ctx, s, c, incumbent, expectedPlan, axes, calibration, budget)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	axes = p.axes
	g, baseline, runs, trials := p.gate, p.baseline, p.runs, p.trials
	report := IntLiteralGridReport{
		Schema: 1, Status: "int_literal_grid_audit", IncumbentPlan: expectedPlan, Axes: axes,
		Cases: len(g.cases), Runs: runs, Budget: budget, Trials: make([]IntLiteralGridTrial, 0, trials),
	}
	plans := make([]*al.Plan, 0, trials)
	for _, first := range axes[0].Values {
		for _, second := range axes[1].Values {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			plan, err := p.compile(s, [2]int64{first, second})
			if err != nil {
				return fail(al.CodeOf(err))
			}
			plans = append(plans, plan)
			report.Trials = append(report.Trials, IntLiteralGridTrial{Values: [2]int64{first, second}, PlanHash: plan.Hash()})
		}
	}
	// Every plan and every input has passed native validation before any Apply.
	all := append([]*al.Plan{baseline}, plans...)
	for i := range g.cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if g.cases[i].MaxSteps == 0 {
			g.cases[i].MaxSteps = budget.MaxStepsPerRun
		}
		for _, plan := range all {
			if err := plan.ValidateInputs(g.cases[i].Input); err != nil {
				return fail(al.CodeOf(err))
			}
		}
	}
	known := make([]bool, len(g.cases))
	var baselineScore DraftComparisonSide
	for i, ex := range g.cases {
		out, code := evaluateComparedDraft(ctx, baseline, ex)
		if code == al.Canceled || code == al.Denied {
			return fail(code)
		}
		known[i] = baselineScore.add(out, ex.Expected, code)
	}
	report.Baseline = IntLiteralGridScore{Correct: baselineScore.Correct, Failed: baselineScore.Failed}
	for i, plan := range plans {
		row := &report.Trials[i]
		var score DraftComparisonSide
		for j, ex := range g.cases {
			out, code := evaluateComparedDraft(ctx, plan, ex)
			if code == al.Canceled || code == al.Denied {
				return fail(code)
			}
			correct := score.add(out, ex.Expected, code)
			if known[j] && !correct {
				row.Regressions++
			}
			if !known[j] && correct {
				row.Improvements++
			}
		}
		row.Correct, row.Failed = score.Correct, score.Failed
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}

type preparedIntGrid struct {
	gate      draftGate
	baseline  *al.Plan
	canonical []byte
	axes      [2]IntLiteralGridAxis
	slots     [2]int
	runs      int
	trials    int
}

func prepareIntGrid(ctx context.Context, s al.Snapshot, c DraftContract, incumbent []byte, expectedPlan string, axes [2]IntLiteralGridAxis, calibration []Scenario, budget IntLiteralGridBudget) (*preparedIntGrid, error) {
	fail := func(code al.Code) (*preparedIntGrid, error) { return nil, al.Reject(code) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if !validDigest(expectedPlan) || len(calibration) == 0 ||
		budget.MaxRuns < 1 || budget.MaxStepsPerRun < 1 {
		return fail(al.Invalid)
	}
	if budget.MaxRuns > MaxIntGridRuns || budget.MaxStepsPerRun > MaxIntGridRunSteps ||
		len(calibration) > MaxIntGridCases || len(incumbent) > MaxDraftBytes {
		return fail(al.Limit)
	}
	if axes[0].Step == axes[1].Step && axes[0].Port == axes[1].Port {
		return fail(al.Invalid)
	}
	for i, axis := range axes {
		if !relationLabel.MatchString(axis.Step) || !relationLabel.MatchString(axis.Port) || len(axis.Values) < 2 {
			return fail(al.Invalid)
		}
		if len(axis.Values) > MaxIntGridAxisValues {
			return fail(al.Limit)
		}
		axes[i].Values = slices.Clone(axis.Values)
		slices.Sort(axes[i].Values)
		for j := 1; j < len(axes[i].Values); j++ {
			if axes[i].Values[j-1] == axes[i].Values[j] {
				return fail(al.Invalid)
			}
		}
	}
	trialCount := len(axes[0].Values) * len(axes[1].Values)
	runs := (trialCount + 1) * len(calibration)
	if runs > budget.MaxRuns {
		return fail(al.Limit)
	}
	for _, ex := range calibration {
		if ex.MaxSteps > budget.MaxStepsPerRun {
			return fail(al.Limit)
		}
	}
	g, err := comparisonGate(ctx, s, c, incumbent, nil, calibration)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	baseline, err := g.compileTuningFlat(ctx, s, incumbent)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if err = baseline.RequirePure(); err != nil {
		return fail(al.CodeOf(err))
	}
	if baseline.Hash() != expectedPlan {
		return fail(al.Conflict)
	}
	canonical := baseline.Canonical()
	original, err := al.Parse(canonical)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	for _, step := range original.Steps {
		if step.Control != nil {
			return fail(al.Denied)
		}
	}
	var slots [2]int
	for i, axis := range axes {
		n, err := gridLiteralSlot(s, original, axis)
		if err != nil {
			return fail(al.CodeOf(err))
		}
		slots[i] = n
	}
	return &preparedIntGrid{g, baseline, canonical, axes, slots, runs, trialCount}, nil
}

func (p *preparedIntGrid) compile(s al.Snapshot, values [2]int64) (*al.Plan, error) {
	f, err := al.Parse(p.canonical)
	if err != nil {
		return nil, err
	}
	for i, axis := range p.axes {
		f.Steps[p.slots[i]].With[axis.Port] = al.Value(values[i])
	}
	plan, err := p.gate.compileParsed(s, f)
	if err != nil {
		return nil, err
	}
	if err := plan.RequirePure(); err != nil {
		return nil, err
	}
	return plan, nil
}

func gridLiteralSlot(s al.Snapshot, f al.Formula, axis IntLiteralGridAxis) (int, error) {
	i := slices.IndexFunc(f.Steps, func(st al.Step) bool { return st.ID == axis.Step })
	if i < 0 {
		return 0, al.Reject(al.Invalid)
	}
	step := f.Steps[i]
	spec, found := s.Lookup(step.Use)
	if !found || spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
		return 0, al.Reject(al.Denied)
	}
	expr, found := step.With[axis.Port]
	if !found || spec.Inputs[axis.Port] != al.Int {
		return 0, al.Reject(al.Invalid)
	}
	raw, err := json.Marshal(expr)
	if err != nil {
		return 0, al.Reject(al.Invalid)
	}
	value, err := al.Decode(raw)
	shape, ok := value.(al.Inputs)
	if err != nil || !ok || len(shape) != 1 {
		return 0, al.Reject(al.Invalid)
	}
	if _, ok := shape["value"].(int64); !ok {
		return 0, al.Reject(al.Invalid)
	}
	return i, nil
}
