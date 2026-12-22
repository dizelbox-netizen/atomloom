package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

// MaxPairArtifactBytes bounds canonical pair artifacts at creation and load.
const MaxPairArtifactBytes = 64 << 10

type pairArtifact struct {
	Schema          int             `json:"schema"`
	Type            string          `json:"type"`
	Goal            PairGoal        `json:"goal"`
	Document        json.RawMessage `json:"document"`
	PlanHash        string          `json:"plan_sha256"`
	CatalogHash     string          `json:"catalog_sha256"`
	TrainingHash    string          `json:"training_sha256"`
	ValidationHash  string          `json:"validation_sha256"`
	LeftOperations  []string        `json:"left_operations"`
	RightOperations []string        `json:"right_operations"`
	Merge           string          `json:"merge"`
	MergeLeftPort   string          `json:"merge_left_port"`
	MergeRightPort  string          `json:"merge_right_port"`
	Candidates      int             `json:"candidates"`
	TrainingCases   int             `json:"training_cases"`
	ValidationCases int             `json:"validation_cases"`
	Excluded        []splitIdentity `json:"excluded"`
}

// FreezePair serializes a reconstructed pure draft without example values.
// Record the returned digest through a trusted channel before holdout access.
func FreezePair(s al.Snapshot, goal PairGoal, draft PairDraft) ([]byte, string, error) {
	p, err := pairPlan(s, goal, draft)
	if err != nil {
		return nil, "", err
	}
	goal.Allow = slices.Clone(goal.Allow)
	slices.Sort(goal.Allow)
	wire := pairArtifact{
		Schema: 1, Type: "pair", Goal: goal, Document: p.Canonical(),
		PlanHash: draft.PlanHash, CatalogHash: draft.CatalogHash, TrainingHash: draft.TrainingHash, ValidationHash: draft.ValidationHash,
		LeftOperations: append([]string{}, draft.LeftOperations...), RightOperations: append([]string{}, draft.RightOperations...),
		Merge: draft.Merge, MergeLeftPort: draft.MergeLeftPort, MergeRightPort: draft.MergeRightPort,
		Candidates: draft.Candidates, TrainingCases: draft.TrainingCases, ValidationCases: draft.ValidationCases,
		Excluded: draft.excluded,
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	if len(raw) > MaxPairArtifactBytes {
		return nil, "", al.Reject(al.Limit)
	}
	return raw, chainDigest(raw), nil
}

// FrozenPair was pinned and reconstructed before use of the holdout.
type FrozenPair struct {
	snapshot al.Snapshot
	goal     PairGoal
	draft    PairDraft
}

// OpenPair checks a separately trusted digest and then reconstructs the
// canonical artifact against the live catalog. The digest is not a signature.
func OpenPair(s al.Snapshot, raw []byte, expectedDigest string) (*FrozenPair, error) {
	if len(raw) > MaxPairArtifactBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(expectedDigest) || chainDigest(raw) != expectedDigest {
		return nil, al.Reject(al.Conflict)
	}
	if _, err := al.Decode(raw); err != nil {
		return nil, err
	}
	var wire pairArtifact
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Schema != 1 || wire.Type != "pair" {
		return nil, al.Reject(al.Invalid)
	}
	f, err := al.Parse(wire.Document)
	if err != nil {
		return nil, err
	}
	draft := PairDraft{
		Document: f, PlanHash: wire.PlanHash, CatalogHash: wire.CatalogHash, TrainingHash: wire.TrainingHash, ValidationHash: wire.ValidationHash,
		LeftOperations: wire.LeftOperations, RightOperations: wire.RightOperations,
		Merge: wire.Merge, MergeLeftPort: wire.MergeLeftPort, MergeRightPort: wire.MergeRightPort,
		Candidates: wire.Candidates, TrainingCases: wire.TrainingCases, ValidationCases: wire.ValidationCases, excluded: wire.Excluded,
	}
	rebuilt, _, err := FreezePair(s, wire.Goal, draft)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, rebuilt) {
		return nil, al.Reject(al.Invalid)
	}
	return &FrozenPair{snapshot: s, goal: wire.Goal, draft: draft}, nil
}

// Verify evaluates only this pair on the supplied independent scenarios.
func (f *FrozenPair) Verify(ctx context.Context, independent []Scenario) (Metrics, error) {
	if f == nil {
		return Metrics{}, al.Reject(al.Invalid)
	}
	return VerifyPair(ctx, f.snapshot, f.goal, f.draft, independent)
}
