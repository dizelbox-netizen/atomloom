package lab

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

type splitIdentity struct {
	ID     string `json:"case_id_sha256"`
	Family string `json:"family_sha256"`
	Input  string `json:"input_sha256"`
}

func identify(s Scenario) splitIdentity {
	return splitIdentity{Key(al.Inputs{"case_id": s.ID}), Key(al.Inputs{"family": s.Family}), Key(s.Input)}
}

func isChainKind(kind al.Kind) bool {
	switch kind {
	case al.Bool, al.String, al.Int, al.Object, al.Array, al.Records, al.Money, al.Null:
		return true
	}
	return false
}

func validDigest(text string) bool {
	b, err := hex.DecodeString(text)
	return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == text
}

func chainDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type chainWire struct {
	Schema          int             `json:"schema"`
	Goal            ChainGoal       `json:"goal"`
	Document        json.RawMessage `json:"document"`
	PlanHash        string          `json:"plan_sha256"`
	CatalogHash     string          `json:"catalog_sha256"`
	TrainingHash    string          `json:"training_sha256"`
	ValidationHash  string          `json:"validation_sha256"`
	Operations      []string        `json:"operations"`
	Candidates      int             `json:"candidates"`
	TrainingCases   int             `json:"training_cases"`
	ValidationCases int             `json:"validation_cases"`
	Excluded        []splitIdentity `json:"excluded"`
}

// FreezeChain serializes an already selected pure draft, not its examples.
// Record the returned digest separately before unrestricted access to holdout.
func FreezeChain(s al.Snapshot, goal ChainGoal, draft ChainDraft) ([]byte, string, error) {
	p, err := chainPlan(s, goal, draft)
	if err != nil {
		return nil, "", err
	}
	goal.Allow = slices.Clone(goal.Allow)
	slices.Sort(goal.Allow)
	w := chainWire{1, goal, p.Canonical(), draft.PlanHash, draft.CatalogHash, draft.TrainingHash, draft.ValidationHash,
		append([]string{}, draft.Operations...), draft.Candidates, draft.TrainingCases, draft.ValidationCases, draft.excluded}
	b, err := json.Marshal(w)
	if err != nil {
		return nil, "", err
	}
	return b, chainDigest(b), nil
}

// FrozenChain is an artifact already validated without access to holdout data.
type FrozenChain struct {
	snapshot al.Snapshot
	goal     ChainGoal
	draft    ChainDraft
}

// OpenChain verifies the pinned digest and reconstructs the plan from the live
// pure catalog before the caller opens holdout. A digest authenticates nothing
// unless the evaluator pinned it through a trusted channel before scoring.
func OpenChain(s al.Snapshot, b []byte, expectedDigest string) (*FrozenChain, error) {
	if len(b) > 64<<10 {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(expectedDigest) || chainDigest(b) != expectedDigest {
		return nil, al.Reject(al.Conflict)
	}
	var w chainWire
	if err := json.Unmarshal(b, &w); err != nil || w.Schema != 1 {
		return nil, al.Reject(al.Invalid)
	}
	f, err := al.Parse(w.Document)
	if err != nil {
		return nil, err
	}
	draft := ChainDraft{f, w.PlanHash, w.CatalogHash, w.TrainingHash, w.ValidationHash,
		w.Operations, w.Candidates, w.TrainingCases, w.ValidationCases, w.Excluded}
	canonical, _, err := FreezeChain(s, w.Goal, draft)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(canonical, b) {
		// Reject extra/duplicate fields, null arrays and alternate JSON encodings.
		return nil, al.Reject(al.Invalid)
	}
	return &FrozenChain{snapshot: s, goal: w.Goal, draft: draft}, nil
}

func (f *FrozenChain) Verify(ctx context.Context, independent []Scenario) (Metrics, error) {
	if f == nil {
		return Metrics{}, al.Reject(al.Invalid)
	}
	return VerifyChain(ctx, f.snapshot, f.goal, f.draft, independent)
}
