package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// AtomRepairTrial records a single edit and its score on the historical suite.
// Only the selected edit includes a document in the enclosing report.
type AtomRepairTrial struct {
	Step  string          `json:"step"`
	From  string          `json:"from"`
	To    string          `json:"to"`
	Score ExperimentScore `json:"score"`
}

type AtomRepairReport struct {
	Status         string            `json:"status"`
	Cases          int               `json:"cases"`
	Incumbent      ExperimentScore   `json:"incumbent"`
	Trials         []AtomRepairTrial `json:"trials"`
	Winner         string            `json:"winner,omitempty"`
	Document       json.RawMessage   `json:"document,omitempty"`
	ArtifactSHA256 string            `json:"artifact_sha256,omitempty"`
}

// SearchAtomRepair replays a pinned flat plan and every allowable single
// substitution at a step without a control operator. Alternatives must share all port names
// and types. The entire search must fit MaxExperimentCandidates, including the
// incumbent. A draft is returned only for a broken incumbent and a unique
// replacement that passes every historical case, even if MinCorrect is lower.
//
// The second return value, when present, is a SelectExperiment artifact.
// Pin it separately and pass it to OpenExperiment before verifying holdout.
// No holdout cases are accepted for search. This API never deploys a draft.
func SearchAtomRepair(ctx context.Context, s al.Snapshot, spec ExperimentSpec, incumbent []byte, expectedPlan string, validation []byte) (AtomRepairReport, []byte, error) {
	fail := func(code al.Code) (AtomRepairReport, []byte, error) {
		return AtomRepairReport{}, nil, al.Reject(code)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if !validExperimentSpec(spec) {
		return fail(al.Invalid)
	}
	g, err := newDraftContractGate(ctx, s, spec.Contract)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	p, err := g.compileTuningFlat(ctx, s, incumbent)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if !validDigest(expectedPlan) || p.Hash() != expectedPlan {
		return fail(al.Conflict)
	}
	cases, _, err := experimentCases(ctx, spec, validation, "validation", spec.ValidationSHA256, g, nil)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	spec.MinCorrect = len(cases)
	spec.Contract.Inputs, spec.Contract.Outputs = g.in, g.out
	spec.Contract.Allow = slices.Clone(spec.Contract.Allow)

	// Use the same canonical input format for both authored DSL and JSON.
	raw := p.Canonical()
	if len(raw) > MaxDraftBytes {
		return fail(al.Limit)
	}
	f, err := al.Parse(raw)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	const original = "incumbent"
	candidates := []ExperimentCandidate{{ID: original, SHA256: chainDigest(raw), Formula: raw}}
	positions := map[string]int{}
	report := AtomRepairReport{Status: "no_repair", Cases: len(cases), Trials: []AtomRepairTrial{}}
	slices.SortFunc(g.specs, func(a, b al.Spec) int { return strings.Compare(a.Key(), b.Key()) })
	total := len(raw)
	for i, step := range f.Steps {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if step.Control != nil {
			continue
		}
		current, ok := s.Lookup(step.Use)
		if !ok {
			return fail(al.Denied)
		}
		for _, other := range g.specs {
			key := other.Key()
			if key == step.Use || current.Output != other.Output || !maps.Equal(current.Inputs, other.Inputs) {
				continue
			}
			if len(candidates) == MaxExperimentCandidates {
				return fail(al.Limit)
			}
			f.Steps[i].Use = key
			doc, err := json.Marshal(f)
			f.Steps[i].Use = step.Use
			if err != nil {
				return fail(al.Invalid)
			}
			total += len(doc)
			if len(doc) > MaxDraftBytes || total > 1<<20 {
				return fail(al.Limit)
			}
			id := "repair" + strconv.Itoa(len(candidates))
			positions[id] = len(candidates)
			report.Trials = append(report.Trials, AtomRepairTrial{Step: step.ID, From: step.Use, To: key})
			candidates = append(candidates, ExperimentCandidate{ID: id, SHA256: chainDigest(doc), Formula: doc})
		}
	}

	// Single-plan diagnostics still run the incumbent against the oracle.
	if len(report.Trials) == 0 {
		report.Incumbent, err = experimentScore(ctx, p, cases, ExperimentScore{ID: original, SHA256: candidates[0].SHA256, PlanSHA256: expectedPlan})
		if err != nil {
			return fail(al.CodeOf(err))
		}
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if report.Incumbent.Correct == len(cases) {
			report.Status = "healthy"
		} else {
			report.Status = "no_alternative"
		}
		return report, nil, nil
	}

	selection, artifact, err := SelectExperiment(ctx, s, spec, candidates, validation)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	// Selection sorts by candidate ID. Recover lineage by ID, independently
	// of the ordering used by the evaluator or the caller's allowlist.
	for _, score := range selection.Scores {
		if score.ID == original {
			report.Incumbent = score
			continue
		}
		i := positions[score.ID]
		report.Trials[i-1].Score = score
	}
	if report.Incumbent.PlanSHA256 != expectedPlan {
		return fail(al.Conflict)
	}
	switch {
	case report.Incumbent.Correct == len(cases):
		report.Status = "healthy"
	case selection.Status == "ambiguous":
		report.Status = "ambiguous"
	case selection.Status == "selected":
		i := positions[selection.Winner]
		report.Status, report.Winner = "review_only", selection.Winner
		report.Document = bytes.Clone(candidates[i].Formula)
		report.ArtifactSHA256 = chainDigest(artifact)
		return report, artifact, nil
	}
	return report, nil, nil
}
