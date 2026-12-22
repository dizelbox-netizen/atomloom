package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxFanoutArtifactBytes = 64 << 10

type fanoutArtifact struct {
	Schema          int             `json:"schema"`
	Type            string          `json:"type"`
	Goal            FanoutGoal      `json:"goal"`
	Document        json.RawMessage `json:"document"`
	PlanHash        string          `json:"plan_sha256"`
	CatalogHash     string          `json:"catalog_sha256"`
	TrainingHash    string          `json:"training_sha256"`
	ValidationHash  string          `json:"validation_sha256"`
	Choice          fanoutChoice    `json:"choice"`
	Candidates      int             `json:"candidates"`
	TrainingCases   int             `json:"training_cases"`
	ValidationCases int             `json:"validation_cases"`
	Excluded        []splitIdentity `json:"excluded"`
}

func fanoutPlan(s al.Snapshot, goal FanoutGoal, draft FanoutDraft) (*al.Plan, error) {
	c, err := fanoutSpec(s, goal)
	if err != nil {
		return nil, err
	}
	if draft.CatalogHash != c.hash || !validDigest(draft.PlanHash) ||
		!validDigest(draft.TrainingHash) || !validDigest(draft.ValidationHash) ||
		draft.TrainingCases < 2 || draft.TrainingCases > maxFanoutCases ||
		draft.ValidationCases < 2 || draft.ValidationCases > maxFanoutCases ||
		len(draft.excluded) != draft.TrainingCases+draft.ValidationCases ||
		draft.Candidates < 1 || draft.Candidates > goal.MaxCandidates ||
		draft.Candidates > len(c.choices) || draft.choice != c.choices[draft.Candidates-1] {
		return nil, al.Reject(al.Conflict)
	}
	ids, inputs, families := map[string]bool{}, map[string]bool{}, map[string]bool{}
	sides := [2]int{}
	for pos, id := range draft.excluded {
		inTraining := pos < draft.TrainingCases
		side, seen := families[id.Family]
		if !validDigest(id.ID) || !validDigest(id.Family) || !validDigest(id.Input) ||
			ids[id.ID] || inputs[id.Input] || seen && side != inTraining {
			return nil, al.Reject(al.Conflict)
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
	if sides[0] < 2 || sides[1] < 2 {
		return nil, al.Reject(al.Conflict)
	}
	// Reconstruct from the allowed rank, never from supplied operations in
	// Document. The stored document is evidence, not an execution source.
	p, err := al.Compile(s, fanoutDocument(goal, c, draft.choice))
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(draft.Document)
	if err != nil || p.Hash() != draft.PlanHash || !bytes.Equal(raw, p.Canonical()) {
		return nil, al.Reject(al.Conflict)
	}
	return p, nil
}

func marshalFanout(goal FanoutGoal, draft FanoutDraft, p *al.Plan) ([]byte, string, error) {
	goal.Allow = slices.Clone(goal.Allow)
	slices.Sort(goal.Allow)
	wire := fanoutArtifact{
		Schema: 1, Type: "fanout", Goal: goal, Document: p.Canonical(),
		PlanHash: draft.PlanHash, CatalogHash: draft.CatalogHash, TrainingHash: draft.TrainingHash, ValidationHash: draft.ValidationHash,
		Choice: draft.choice, Candidates: draft.Candidates, TrainingCases: draft.TrainingCases,
		ValidationCases: draft.ValidationCases, Excluded: draft.excluded,
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, "", al.Reject(al.Invalid)
	}
	if len(raw) > MaxFanoutArtifactBytes {
		return nil, "", al.Reject(al.Limit)
	}
	return raw, chainDigest(raw), nil
}

// FreezeFanout records a canonical draft and split fingerprints, not the
// raw examples. Keep its returned pin separately before obtaining holdout.
func FreezeFanout(s al.Snapshot, goal FanoutGoal, draft FanoutDraft) ([]byte, string, error) {
	p, err := fanoutPlan(s, goal, draft)
	if err != nil {
		return nil, "", err
	}
	return marshalFanout(goal, draft, p)
}

type FrozenFanout struct {
	goal     FanoutGoal
	plan     *al.Plan
	excluded []splitIdentity
}

// OpenFanout verifies an independently supplied pin and reconstructs the
// legal graph against this snapshot, with no holdout access or execution.
func OpenFanout(s al.Snapshot, raw []byte, pin string) (*FrozenFanout, error) {
	if len(raw) > MaxFanoutArtifactBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) || chainDigest(raw) != pin {
		return nil, al.Reject(al.Conflict)
	}
	if _, err := al.Decode(raw); err != nil {
		return nil, err
	}
	var wire fanoutArtifact
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Schema != 1 || wire.Type != "fanout" {
		return nil, al.Reject(al.Invalid)
	}
	doc, err := al.Parse(wire.Document)
	if err != nil {
		return nil, err
	}
	draft := FanoutDraft{
		Document: doc, PlanHash: wire.PlanHash, CatalogHash: wire.CatalogHash,
		TrainingHash: wire.TrainingHash, ValidationHash: wire.ValidationHash, Candidates: wire.Candidates,
		TrainingCases: wire.TrainingCases, ValidationCases: wire.ValidationCases, choice: wire.Choice, excluded: wire.Excluded,
	}
	p, err := fanoutPlan(s, wire.Goal, draft)
	if err != nil {
		return nil, err
	}
	canonical, _, err := marshalFanout(wire.Goal, draft, p)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(canonical, raw) {
		return nil, al.Reject(al.Invalid)
	}
	return &FrozenFanout{goal: wire.Goal, plan: p, excluded: wire.Excluded}, nil
}

func (f *FrozenFanout) PlanHash() string {
	if f == nil || f.plan == nil {
		return ""
	}
	return f.plan.Hash()
}

// Verify evaluates only the frozen graph; holdout outcomes cannot trigger
// another search or select an alternative candidate.
func (f *FrozenFanout) Verify(ctx context.Context, holdout []Scenario) (Metrics, error) {
	if f == nil || f.plan == nil {
		return Metrics{}, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, fanoutTime)
	defer cancel()
	if ctx.Err() != nil {
		return Metrics{}, al.Reject(al.Canceled)
	}
	cases, err := fanoutSplit(ctx, holdout, f.goal)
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
	m := Metrics{Cases: len(cases)}
	timings := make([]int64, 0, len(cases))
	for _, ex := range cases {
		if ctx.Err() != nil {
			return Metrics{}, al.Reject(al.Canceled)
		}
		raw, _ := json.Marshal(ex.Input)
		m.Bytes += len(raw)
		start := time.Now()
		match, err := fanoutCase(ctx, f.plan, ex)
		timings = append(timings, time.Since(start).Microseconds())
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
		return Metrics{}, al.Reject(al.Canceled)
	}
	slices.Sort(timings)
	m.P50us, m.P95us = timings[(len(timings)-1)/2], timings[(len(timings)*95+99)/100-1]
	m.Autonomy = float64(m.Correct+m.Wrong) / float64(m.Cases)
	return m, nil
}
