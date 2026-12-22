package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxGuardedPairArtifactBytes = 64 << 10

type guardedPairArtifact struct {
	Schema          int             `json:"schema"`
	Type            string          `json:"type"`
	Goal            GuardedPairGoal `json:"goal"`
	Document        json.RawMessage `json:"document"`
	PlanHash        string          `json:"plan_sha256"`
	CatalogHash     string          `json:"catalog_sha256"`
	TrainingHash    string          `json:"training_sha256"`
	ValidationHash  string          `json:"validation_sha256"`
	TrueOperation   string          `json:"true_operation"`
	FalseOperation  string          `json:"false_operation"`
	LeftPort        string          `json:"left_port"`
	RightPort       string          `json:"right_port"`
	Candidates      int             `json:"candidates"`
	TrainingCases   int             `json:"training_cases"`
	ValidationCases int             `json:"validation_cases"`
	Excluded        []splitIdentity `json:"excluded"`
}

func guardedPairPlan(snapshot al.Snapshot, goal GuardedPairGoal, draft GuardedPairDraft) (*al.Plan, error) {
	c, err := guardedPairSpec(snapshot, goal)
	if err != nil {
		return nil, err
	}
	if draft.CatalogHash != c.hash || !validDigest(draft.PlanHash) ||
		!validDigest(draft.TrainingHash) || !validDigest(draft.ValidationHash) ||
		draft.TrainingCases < 2 || draft.TrainingCases > maxGuardedPairCases ||
		draft.ValidationCases < 2 || draft.ValidationCases > maxGuardedPairCases ||
		len(draft.excluded) != draft.TrainingCases+draft.ValidationCases ||
		draft.Candidates < 1 || draft.Candidates > goal.MaxCandidates {
		return nil, al.Reject(al.Conflict)
	}
	choices := guardedPairCandidates(c, goal)
	if draft.Candidates > len(choices) {
		return nil, al.Reject(al.Conflict)
	}
	chosen := choices[draft.Candidates-1]
	if chosen.TrueOperation != draft.TrueOperation || chosen.FalseOperation != draft.FalseOperation ||
		chosen.LeftPort != draft.LeftPort || chosen.RightPort != draft.RightPort {
		return nil, al.Reject(al.Conflict)
	}
	ids, inputs, families := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for pos, id := range draft.excluded {
		inTraining := pos < draft.TrainingCases
		familySide, seen := families[id.Family]
		if !validDigest(id.ID) || !validDigest(id.Family) || !validDigest(id.Input) ||
			ids[id.ID] || inputs[id.Input] || (seen && familySide != inTraining) {
			return nil, al.Reject(al.Conflict)
		}
		ids[id.ID], inputs[id.Input], families[id.Family] = true, true, inTraining
	}
	f, err := guardedPairDocument(c, goal, draft)
	if err != nil {
		return nil, err
	}
	plan, err := al.Compile(snapshot, f)
	if err != nil {
		return nil, err
	}
	// The supplied document never selects a compile target: compare against
	// the one reconstructed using the two reviewed pure signatures.
	raw, err := json.Marshal(draft.Document)
	if err != nil || plan.Hash() != draft.PlanHash || !bytes.Equal(raw, plan.Canonical()) {
		return nil, al.Reject(al.Conflict)
	}
	return plan, nil
}

// FreezeGuardedPair stores a selected draft and split fingerprints, not raw
// examples. The returned digest needs an independent trusted record.
func FreezeGuardedPair(snapshot al.Snapshot, goal GuardedPairGoal, draft GuardedPairDraft) ([]byte, string, error) {
	plan, err := guardedPairPlan(snapshot, goal, draft)
	if err != nil {
		return nil, "", err
	}
	return marshalGuardedPair(goal, draft, plan)
}

func marshalGuardedPair(goal GuardedPairGoal, draft GuardedPairDraft, plan *al.Plan) ([]byte, string, error) {
	goal.Allow = slices.Clone(goal.Allow)
	slices.Sort(goal.Allow)
	wire := guardedPairArtifact{
		Schema: 1, Type: "guarded_pair", Goal: goal, Document: plan.Canonical(),
		PlanHash: draft.PlanHash, CatalogHash: draft.CatalogHash,
		TrainingHash: draft.TrainingHash, ValidationHash: draft.ValidationHash,
		TrueOperation: draft.TrueOperation, FalseOperation: draft.FalseOperation,
		LeftPort: draft.LeftPort, RightPort: draft.RightPort, Candidates: draft.Candidates,
		TrainingCases: draft.TrainingCases, ValidationCases: draft.ValidationCases,
		Excluded: draft.excluded,
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	if len(raw) > MaxGuardedPairArtifactBytes {
		return nil, "", al.Reject(al.Limit)
	}
	return raw, chainDigest(raw), nil
}

// FrozenGuardedPair can score independent holdouts only after the artifact is
// pinned and reconstructed against the reviewed local catalog.
type FrozenGuardedPair struct {
	goal     GuardedPairGoal
	plan     *al.Plan
	excluded []splitIdentity
}

// OpenGuardedPair verifies canonical bytes and rebuilds the precise typed plan
// without accepting or accessing any holdout data.
func OpenGuardedPair(snapshot al.Snapshot, raw []byte, pin string) (*FrozenGuardedPair, error) {
	if len(raw) > MaxGuardedPairArtifactBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) || chainDigest(raw) != pin {
		return nil, al.Reject(al.Conflict)
	}
	if _, err := al.Decode(raw); err != nil {
		return nil, err
	}
	var wire guardedPairArtifact
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Schema != 1 || wire.Type != "guarded_pair" {
		return nil, al.Reject(al.Invalid)
	}
	doc, err := al.Parse(wire.Document)
	if err != nil {
		return nil, err
	}
	draft := GuardedPairDraft{
		Document: doc, PlanHash: wire.PlanHash, CatalogHash: wire.CatalogHash,
		TrainingHash: wire.TrainingHash, ValidationHash: wire.ValidationHash,
		TrueOperation: wire.TrueOperation, FalseOperation: wire.FalseOperation,
		LeftPort: wire.LeftPort, RightPort: wire.RightPort, Candidates: wire.Candidates,
		TrainingCases: wire.TrainingCases, ValidationCases: wire.ValidationCases,
		excluded: wire.Excluded,
	}
	plan, err := guardedPairPlan(snapshot, wire.Goal, draft)
	if err != nil {
		return nil, err
	}
	canonical, _, err := marshalGuardedPair(wire.Goal, draft, plan)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(canonical, raw) {
		return nil, al.Reject(al.Invalid)
	}
	return &FrozenGuardedPair{goal: wire.Goal, plan: plan, excluded: wire.Excluded}, nil
}

// Verify scores the already-frozen candidate without searching or choosing
// new candidates based on holdout outcomes.
func (f *FrozenGuardedPair) Verify(ctx context.Context, holdout []Scenario) (Metrics, error) {
	if f == nil || f.plan == nil {
		return Metrics{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, guardedPairTime)
	defer cancel()
	cases, err := guardedPairSplit(ctx, holdout, f.goal)
	if err != nil {
		return Metrics{}, err
	}
	for _, ex := range cases {
		id := identify(ex)
		for _, old := range f.excluded {
			if id.ID == old.ID || id.Family == old.Family || id.Input == old.Input {
				return Metrics{}, al.Reject(al.Conflict)
			}
		}
	}
	return scoreGuardedPair(ctx, f.plan, cases)
}
