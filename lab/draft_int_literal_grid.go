package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxIntGridReportBytes = 8 << 10

type IntLiteralGridDraft struct {
	Schema        int             `json:"schema"`
	Status        string          `json:"status"`
	IncumbentPlan string          `json:"incumbent_plan"`
	Values        [2]int64        `json:"values"`
	CandidatePlan string          `json:"candidate_plan"`
	Formula       json.RawMessage `json:"formula"`
}

// DraftIntLiteralGrid reconstructs only the caller-selected tuple, checks the
// plan against a supplied receipt, and never runs a formula or verifies scores.
func DraftIntLiteralGrid(ctx context.Context, s al.Snapshot, c DraftContract, incumbent []byte, expectedPlan string, axes [2]IntLiteralGridAxis, calibration []Scenario, budget IntLiteralGridBudget, receipt []byte, values [2]int64) (IntLiteralGridDraft, error) {
	fail := func(code al.Code) (IntLiteralGridDraft, error) { return IntLiteralGridDraft{}, al.Reject(code) }
	if ctx == nil || !validDigest(expectedPlan) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(receipt) > MaxIntGridReportBytes {
		return fail(al.Limit)
	}
	var report IntLiteralGridReport
	if json.Unmarshal(receipt, &report) != nil {
		return fail(al.Invalid)
	}
	// Require exact stock compact JSON and one LF, excluding omitted fields,
	// duplicate keys, unknown members, and alternate encodings.
	canonical, err := json.Marshal(report)
	if err != nil || !bytes.Equal(receipt, append(canonical, '\n')) ||
		report.Schema != 1 || report.Status != "int_literal_grid_audit" || !validDigest(report.IncumbentPlan) {
		return fail(al.Invalid)
	}
	if report.IncumbentPlan != expectedPlan {
		return fail(al.Conflict)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	p, err := prepareIntGrid(ctx, s, c, incumbent, expectedPlan, axes, calibration, budget)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	n := len(p.gate.cases)
	if report.Cases != n || report.Runs != p.runs || report.Budget != budget || len(report.Trials) != p.trials {
		return fail(al.Conflict)
	}
	for i, want := range p.axes {
		have := report.Axes[i]
		if have.Step != want.Step || have.Port != want.Port || !slices.Equal(have.Values, want.Values) {
			return fail(al.Conflict)
		}
	}
	base := report.Baseline.Correct
	if !gridCountsValid(n, base, report.Baseline.Failed) {
		return fail(al.Invalid)
	}
	i, selected := 0, ""
	for _, first := range p.axes[0].Values {
		for _, second := range p.axes[1].Values {
			trial := report.Trials[i]
			pair := [2]int64{first, second}
			if trial.Values != pair || !validDigest(trial.PlanHash) ||
				!gridCountsValid(n, trial.Correct, trial.Failed) ||
				trial.Regressions < 0 || trial.Regressions > base ||
				trial.Improvements < 0 || trial.Improvements > n-base ||
				trial.Correct != base-trial.Regressions+trial.Improvements {
				return fail(al.Invalid)
			}
			if pair == values {
				selected = trial.PlanHash
			}
			i++
		}
	}
	if selected == "" {
		return fail(al.Invalid)
	}
	plan, err := p.compile(s, values)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if plan.Hash() != selected {
		return fail(al.Conflict)
	}
	for _, ex := range p.gate.cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if err := p.baseline.ValidateInputs(ex.Input); err != nil {
			return fail(al.CodeOf(err))
		}
		if err := plan.ValidateInputs(ex.Input); err != nil {
			return fail(al.CodeOf(err))
		}
	}
	formula := plan.Canonical()
	if len(formula) > MaxDraftBytes {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return IntLiteralGridDraft{
		Schema: 1, Status: "int_literal_grid_draft", IncumbentPlan: expectedPlan,
		Values: values, CandidatePlan: selected, Formula: formula,
	}, nil
}

func gridCountsValid(cases, correct, failed int) bool {
	return correct >= 0 && correct <= cases && failed >= 0 && failed <= cases-correct
}
