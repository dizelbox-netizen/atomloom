package lab

import (
	"context"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const MaxIntLiteralTrials = 16

type IntLiteralLocation struct {
	Step string `json:"step"`
	Port string `json:"port"`
}

type IntLiteralTrial struct {
	Value        int64  `json:"value"`
	PlanHash     string `json:"plan_hash"`
	Correct      int    `json:"correct"`
	Failed       int    `json:"failed"`
	Regressions  int    `json:"regressions"`
	Improvements int    `json:"improvements"`
}

type IntLiteralTuning struct {
	Status        string             `json:"status"`
	IncumbentPlan string             `json:"incumbent_plan"`
	Location      IntLiteralLocation `json:"location"`
	Cases         int                `json:"cases"`
	TrialCount    int                `json:"trial_count"`
	Trials        []IntLiteralTrial  `json:"trials"`
	Selected      *IntLiteralTrial   `json:"selected,omitempty"`
	Document      json.RawMessage    `json:"document,omitempty"`
}

// TuneIntLiteral tries only the supplied values at one authored int64 literal.
// A unique highest-correctness improvement with no regression or execution
// failure is returned as a draft only. It never takes or reads holdout data.
func TuneIntLiteral(ctx context.Context, s al.Snapshot, c DraftContract, incumbent []byte, expectedPin string, location IntLiteralLocation, values []int64, calibration []Scenario) (IntLiteralTuning, error) {
	fail := func(code al.Code) (IntLiteralTuning, error) { return IntLiteralTuning{}, al.Reject(code) }
	if len(values) == 0 {
		return fail(al.Invalid)
	}
	if len(values) > MaxIntLiteralTrials {
		return fail(al.Limit)
	}
	values = slices.Clone(values)
	slices.Sort(values)
	if len(slices.Compact(slices.Clone(values))) != len(values) {
		return fail(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, err := comparisonGate(ctx, s, c, incumbent, nil, calibration)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	baseline, err := g.compileTuningFlat(ctx, s, incumbent)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if !validDigest(expectedPin) || baseline.Hash() != expectedPin {
		return fail(al.Conflict)
	}
	f, err := al.Parse(baseline.Canonical())
	if err != nil {
		return fail(al.CodeOf(err))
	}
	pos := slices.IndexFunc(f.Steps, func(st al.Step) bool { return st.ID == location.Step })
	if pos < 0 || f.Steps[pos].Control != nil {
		return fail(al.Invalid)
	}
	target := f.Steps[pos]
	spec, found := s.Lookup(target.Use)
	if !found || spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
		return fail(al.Denied)
	}
	expr, found := target.With[location.Port]
	if !found || spec.Inputs[location.Port] != al.Int {
		return fail(al.Invalid)
	}
	raw, err := json.Marshal(expr)
	if err != nil {
		return fail(al.Invalid)
	}
	value, err := al.Decode(raw)
	shape, ok := value.(al.Inputs)
	if err != nil || !ok || len(shape) != 1 {
		return fail(al.Invalid)
	}
	if _, ok := shape["value"].(int64); !ok {
		return fail(al.Invalid)
	}
	// Finish compiling every trial before starting the oracle evaluation.
	plans := make([]*al.Plan, len(values))
	for i, v := range values {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		target.With[location.Port] = al.Value(v)
		f.Steps[pos] = target
		plans[i], err = g.compileParsed(s, f)
		if err != nil {
			return fail(al.CodeOf(err))
		}
	}
	known := make([]bool, len(g.cases))
	var baselineSide DraftComparisonSide
	for i, ex := range g.cases {
		out, code := evaluateComparedDraft(ctx, baseline, ex)
		if code == al.Denied || code == al.Canceled {
			return fail(code)
		}
		known[i] = baselineSide.add(out, ex.Expected, code)
	}
	result := IntLiteralTuning{Status: "no_improvement", IncumbentPlan: expectedPin, Location: location, Cases: len(g.cases), TrialCount: len(values), Trials: make([]IntLiteralTrial, len(values))}
	winning, valueTies := -1, 0
	for i, p := range plans {
		trial := IntLiteralTrial{Value: values[i], PlanHash: p.Hash()}
		var side DraftComparisonSide
		for j, ex := range g.cases {
			out, code := evaluateComparedDraft(ctx, p, ex)
			if code == al.Denied || code == al.Canceled {
				return fail(code)
			}
			correct := side.add(out, ex.Expected, code)
			if known[j] && !correct {
				trial.Regressions++
			}
			if !known[j] && correct {
				trial.Improvements++
			}
		}
		trial.Correct, trial.Failed = side.Correct, side.Failed
		result.Trials[i] = trial
		if trial.Failed == 0 && trial.Regressions == 0 && trial.Improvements > 0 {
			switch {
			case winning < 0 || trial.Correct > result.Trials[winning].Correct:
				winning, valueTies = i, 1
			case trial.Correct == result.Trials[winning].Correct:
				valueTies++
			}
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if winning >= 0 {
		if valueTies > 1 {
			result.Status = "ambiguous"
		} else {
			result.Status = "review_only"
			selected := result.Trials[winning]
			result.Selected = &selected
			result.Document = slices.Clone(plans[winning].Canonical())
		}
	}
	return result, nil
}

// Tuning serializes a flat document. Never compile a bundle and then silently
// discard its definitions when forming a mutation.
func (g draftGate) compileTuningFlat(ctx context.Context, s al.Snapshot, raw []byte) (*al.Plan, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(raw) > MaxDraftBytes {
		return nil, al.Reject(al.Limit)
	}
	if textdsl.IsBundle(raw) {
		return nil, al.Reject(al.Invalid)
	}
	if textdsl.IsTextDocument(raw) {
		f, err := textdsl.Parse(raw)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		return g.compileParsed(s, f)
	}
	return g.compile(ctx, s, raw)
}
