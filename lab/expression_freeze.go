package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxExpressionArtifactBytes = 64 << 10

type expressionArtifact struct {
	Schema          int             `json:"schema"`
	Type            string          `json:"type"`
	Goal            ExpressionGoal  `json:"goal"`
	Document        json.RawMessage `json:"document"`
	PlanHash        string          `json:"plan_sha256"`
	CatalogHash     string          `json:"catalog_sha256"`
	TrainingHash    string          `json:"training_sha256"`
	ValidationHash  string          `json:"validation_sha256"`
	Calls           int             `json:"calls"`
	Candidates      int             `json:"candidates"`
	SearchStates    int             `json:"search_states"`
	TrainingCases   int             `json:"training_cases"`
	ValidationCases int             `json:"validation_cases"`
	Excluded        []splitIdentity `json:"excluded"`
}

func expressionSplitFingerprints(d ExpressionDraft) bool {
	ids, inputs, families := map[string]bool{}, map[string]bool{}, map[string]bool{}
	sides := [2]int{}
	for pos, id := range d.excluded {
		inTraining := pos < d.TrainingCases
		side, seen := families[id.Family]
		if !validDigest(id.ID) || !validDigest(id.Family) || !validDigest(id.Input) ||
			ids[id.ID] || inputs[id.Input] || seen && side != inTraining {
			return false
		}
		if !seen {
			if inTraining {
				sides[0]++
			} else {
				sides[1]++
			}
		}
		ids[id.ID], inputs[id.Input], families[id.Family] = true, true, inTraining
	}
	return sides[0] >= 2 && sides[1] >= 2
}

func expressionPlan(s al.Snapshot, goal ExpressionGoal, draft ExpressionDraft) (*al.Plan, error) {
	cat, err := expressionSpec(s, goal)
	if err != nil {
		return nil, err
	}
	if !validDigest(draft.PlanHash) || draft.CatalogHash != cat.hash ||
		!validDigest(draft.TrainingHash) || !validDigest(draft.ValidationHash) ||
		draft.Calls < 1 || draft.Calls > goal.MaxCalls ||
		draft.Candidates < 1 || draft.Candidates > goal.MaxCandidates ||
		draft.SearchStates < 1 || draft.SearchStates > goal.MaxStates ||
		draft.TrainingCases < 2 || draft.TrainingCases > maxExpressionCases ||
		draft.ValidationCases < 2 || draft.ValidationCases > maxExpressionCases ||
		len(draft.excluded) != draft.TrainingCases+draft.ValidationCases ||
		!expressionSplitFingerprints(draft) {
		return nil, al.Reject(al.Conflict)
	}
	// Enumerate descriptors only, without training examples or dispatching
	// operations. The stored document never participates in plan construction.
	var rebuilt al.Formula
	err = walkExpressions(context.Background(), goal, cat, func(t *expressionTerm, r expressionRank) (bool, error) {
		if r.candidates != draft.Candidates {
			return false, nil
		}
		if r.calls != draft.Calls || r.states != draft.SearchStates {
			return false, al.Reject(al.Conflict)
		}
		rebuilt = expressionDocument(goal, t)
		return true, nil
	})
	if err != nil {
		return nil, al.Reject(al.Conflict)
	}
	p, err := al.Compile(s, rebuilt)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(draft.Document)
	if err != nil || p.Hash() != draft.PlanHash || !bytes.Equal(raw, p.Canonical()) {
		return nil, al.Reject(al.Conflict)
	}
	return p, nil
}

func marshalExpression(goal ExpressionGoal, d ExpressionDraft, p *al.Plan) ([]byte, string, error) {
	goal.Allow = slices.Clone(goal.Allow)
	slices.Sort(goal.Allow)
	wire := expressionArtifact{
		Schema: 1, Type: "expression", Goal: goal, Document: p.Canonical(),
		PlanHash: d.PlanHash, CatalogHash: d.CatalogHash, TrainingHash: d.TrainingHash, ValidationHash: d.ValidationHash,
		Calls: d.Calls, Candidates: d.Candidates, SearchStates: d.SearchStates,
		TrainingCases: d.TrainingCases, ValidationCases: d.ValidationCases, Excluded: d.excluded,
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	if len(raw) > MaxExpressionArtifactBytes {
		return nil, "", al.Reject(al.Limit)
	}
	return raw, chainDigest(raw), nil
}

// FreezeExpression serializes a reconstructed selection and split
// fingerprints, not raw examples. Obtain its pin separately before holdout.
func FreezeExpression(s al.Snapshot, goal ExpressionGoal, draft ExpressionDraft) ([]byte, string, error) {
	p, err := expressionPlan(s, goal, draft)
	if err != nil {
		return nil, "", err
	}
	return marshalExpression(goal, draft, p)
}

// FrozenExpression holds a typed expression reconstructed without holdout
// access or execution. The pin is not a signature or an approval.
type FrozenExpression struct {
	goal     ExpressionGoal
	plan     *al.Plan
	excluded []splitIdentity
}

// OpenExpression checks the separate pin and strict canonical structure, then
// restores the sole plan that may be scored. It invokes no atoms.
func OpenExpression(s al.Snapshot, raw []byte, pin string) (*FrozenExpression, error) {
	if len(raw) > MaxExpressionArtifactBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) || chainDigest(raw) != pin {
		return nil, al.Reject(al.Conflict)
	}
	if _, err := al.Decode(raw); err != nil {
		return nil, err
	}
	var wire expressionArtifact
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Schema != 1 || wire.Type != "expression" {
		return nil, al.Reject(al.Invalid)
	}
	f, err := al.Parse(wire.Document)
	if err != nil {
		return nil, err
	}
	d := ExpressionDraft{
		Document: f, PlanHash: wire.PlanHash, CatalogHash: wire.CatalogHash,
		TrainingHash: wire.TrainingHash, ValidationHash: wire.ValidationHash,
		Calls: wire.Calls, Candidates: wire.Candidates, SearchStates: wire.SearchStates,
		TrainingCases: wire.TrainingCases, ValidationCases: wire.ValidationCases, excluded: wire.Excluded,
	}
	p, err := expressionPlan(s, wire.Goal, d)
	if err != nil {
		return nil, err
	}
	canonical, _, err := marshalExpression(wire.Goal, d, p)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, canonical) {
		return nil, al.Reject(al.Invalid)
	}
	return &FrozenExpression{goal: wire.Goal, plan: p, excluded: wire.Excluded}, nil
}

func (f *FrozenExpression) PlanHash() string {
	if f == nil || f.plan == nil {
		return ""
	}
	return f.plan.Hash()
}

// Verify evaluates only the frozen choice. It never tries an alternative
// and reports aggregate counts without labels, values or timing.
func (f *FrozenExpression) Verify(ctx context.Context, holdout []Scenario) (ExpressionScore, error) {
	if f == nil || f.plan == nil {
		return ExpressionScore{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, expressionTime)
	defer cancel()
	if ctx.Err() != nil {
		return ExpressionScore{}, al.Reject(al.Canceled)
	}
	cases, err := expressionSplit(ctx, holdout, f.goal)
	if err != nil {
		return ExpressionScore{}, err
	}
	for _, ex := range cases {
		id := identify(ex)
		for _, old := range f.excluded {
			if id.ID == old.ID || id.Family == old.Family || id.Input == old.Input {
				return ExpressionScore{}, al.Reject(al.Conflict)
			}
		}
	}
	m := ExpressionScore{Cases: len(cases)}
	for _, ex := range cases {
		if ctx.Err() != nil {
			return ExpressionScore{}, al.Reject(al.Canceled)
		}
		match, err := expressionCase(ctx, f.plan, ex)
		switch {
		case al.Is(err, al.Denied):
			m.Violations++
		case err != nil:
			m.Missing++
		case match:
			m.Correct++
		default:
			m.Wrong++
		}
	}
	if ctx.Err() != nil {
		return ExpressionScore{}, al.Reject(al.Canceled)
	}
	return m, nil
}
