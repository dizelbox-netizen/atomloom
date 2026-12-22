package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxExperimentSplitBytes = 256 << 10
const MaxExperimentArtifactBytes = 384 << 10
const MaxExperimentCandidates = 8

type ExperimentSpec struct {
	Schema           int           `json:"schema"`
	Dataset          string        `json:"dataset"`
	Revision         string        `json:"revision"`
	ValidationSHA256 string        `json:"validation_sha256"`
	HoldoutSHA256    string        `json:"holdout_sha256"`
	CutoffUnix       int64         `json:"cutoff_unix"`
	MinCorrect       int           `json:"min_correct"`
	Contract         DraftContract `json:"contract"`
}

type ExperimentCandidate struct {
	ID      string          `json:"id"`
	SHA256  string          `json:"sha256"`
	Formula json.RawMessage `json:"formula"`
}

type ExperimentScore struct {
	ID         string `json:"id"`
	SHA256     string `json:"sha256"`
	PlanSHA256 string `json:"plan_sha256"`
	Correct    int    `json:"correct"`
	Wrong      int    `json:"wrong"`
	Failed     int    `json:"failed"`
}

type ExperimentSelection struct {
	Status string            `json:"status"`
	Cases  int               `json:"cases"`
	Winner string            `json:"winner,omitempty"`
	Scores []ExperimentScore `json:"scores"`
}

type ExperimentEvaluation struct {
	Status      string `json:"status"`
	Winner      string `json:"winner"`
	PlanSHA256  string `json:"plan_sha256"`
	ArtifactSHA string `json:"artifact_sha256"`
	HoldoutSHA  string `json:"holdout_sha256"`
	Cases       int    `json:"cases"`
	Correct     int    `json:"correct"`
	Wrong       int    `json:"wrong"`
	Failed      int    `json:"failed"`
}

type experimentCase struct {
	ID       string    `json:"id"`
	Group    string    `json:"group"`
	AsOfUnix int64     `json:"as_of_unix"`
	Input    al.Inputs `json:"input"`
	Expected al.Inputs `json:"expected"`
}

type experimentSplit struct {
	Schema   int              `json:"schema"`
	Dataset  string           `json:"dataset"`
	Revision string           `json:"revision"`
	Split    string           `json:"split"`
	Cases    []experimentCase `json:"cases"`
}

type experimentArtifact struct {
	Schema    int                 `json:"schema"`
	Type      string              `json:"type"`
	Spec      ExperimentSpec      `json:"spec"`
	Selection ExperimentSelection `json:"selection"`
	Document  json.RawMessage     `json:"document"`
	Excluded  []splitIdentity     `json:"excluded"`
}

func experimentLabel(s string) bool {
	return len(s) <= 64 && al.ValidOperationKey(s+"@1.0.0") && !strings.Contains(s, ".")
}

func experimentDecode(raw []byte, target any) error {
	// Generic decoding rejects duplicate object keys; typed decoding additionally
	// checks known fields and retains exact signed integers inside input maps.
	v, e := al.Decode(raw)
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	switch target.(type) {
	case *ExperimentSpec:
		m, ok := v.(al.Inputs)
		if !ok || !experimentKeys(m, "schema", "dataset", "revision", "validation_sha256", "holdout_sha256", "cutoff_unix", "min_correct", "contract") ||
			!experimentKeys(m["contract"], "description", "inputs", "outputs", "allow") {
			return al.Reject(al.Invalid)
		}
	case *experimentSplit:
		m, ok := v.(al.Inputs)
		if !ok || !experimentKeys(m, "schema", "dataset", "revision", "split", "cases") {
			return al.Reject(al.Invalid)
		}
		cases, ok := m["cases"].([]any)
		if !ok {
			return al.Reject(al.Invalid)
		}
		for _, row := range cases {
			if !experimentKeys(row, "id", "group", "as_of_unix", "input", "expected") {
				return al.Reject(al.Invalid)
			}
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	d.DisallowUnknownFields()
	if e := d.Decode(target); e != nil {
		return al.Reject(al.Invalid)
	}
	return nil
}

func experimentKeys(v any, keys ...string) bool {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, exists := m[key]; !exists {
			return false
		}
	}
	return true
}

// ParseExperimentSpec reads a strict standalone versioned experiment spec.
func ParseExperimentSpec(raw []byte) (ExperimentSpec, error) {
	var s ExperimentSpec
	if len(raw) > 32<<10 {
		return ExperimentSpec{}, al.Reject(al.Limit)
	}
	if e := experimentDecode(raw, &s); e != nil {
		return ExperimentSpec{}, e
	}
	if !validExperimentSpec(s) {
		return ExperimentSpec{}, al.Reject(al.Invalid)
	}
	return s, nil
}

func validExperimentSpec(s ExperimentSpec) bool {
	return s.Schema == 1 && experimentLabel(s.Dataset) && experimentLabel(s.Revision) &&
		validDigest(s.ValidationSHA256) && validDigest(s.HoldoutSHA256) &&
		s.ValidationSHA256 != s.HoldoutSHA256 && s.CutoffUnix > 0 && s.CutoffUnix < 253402300799 &&
		s.MinCorrect > 0 && s.MinCorrect <= MaxDraftCases
}

func experimentCases(ctx context.Context, s ExperimentSpec, raw []byte, split, pin string, g draftGate, excluded []splitIdentity) ([]Scenario, []splitIdentity, error) {
	if len(raw) > MaxExperimentSplitBytes {
		return nil, nil, al.Reject(al.Limit)
	}
	if chainDigest(raw) != pin {
		return nil, nil, al.Reject(al.Conflict)
	}
	var wire experimentSplit
	if err := experimentDecode(raw, &wire); err != nil {
		return nil, nil, err
	}
	if wire.Schema != 1 || wire.Split != split || wire.Dataset != s.Dataset || wire.Revision != s.Revision {
		return nil, nil, al.Reject(al.Conflict)
	}
	if len(wire.Cases) > MaxDraftCases {
		return nil, nil, al.Reject(al.Limit)
	}
	if len(wire.Cases) < 2 || (split == "validation" && len(wire.Cases) < s.MinCorrect) {
		return nil, nil, al.Reject(al.Invalid)
	}
	type flags struct{ before, current bool }
	ids, inputs, groups := map[string]bool{}, map[string]bool{}, map[string]flags{}
	for _, x := range excluded {
		ids[x.ID], inputs[x.Input], groups[x.Family] = true, true, flags{before: true}
	}
	var cases []Scenario
	var fingerprints []splitIdentity
	groupCount := 0
	for _, x := range wire.Cases {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		if !experimentLabel(x.ID) || !experimentLabel(x.Group) || x.AsOfUnix < 1 || x.AsOfUnix > 253402300799 {
			return nil, nil, al.Reject(al.Invalid)
		}
		if (split == "validation") != (x.AsOfUnix < s.CutoffUnix) {
			return nil, nil, al.Reject(al.Conflict)
		}
		in, _, e := draftData(x.Input, g.in)
		if e != nil {
			return nil, nil, e
		}
		out, _, e := draftData(x.Expected, g.out)
		if e != nil {
			return nil, nil, e
		}
		row := Scenario{ID: x.ID, Family: x.Group, Input: in, Expected: out}
		fp := identify(row)
		f := groups[fp.Family]
		if f.before || ids[fp.ID] || inputs[fp.Input] {
			return nil, nil, al.Reject(al.Conflict)
		}
		if !f.current {
			groupCount++
		}
		f.current = true
		groups[fp.Family] = f
		ids[fp.ID], inputs[fp.Input] = true, true
		cases = append(cases, row)
		fingerprints = append(fingerprints, fp)
	}
	if groupCount < 2 {
		return nil, nil, al.Reject(al.Invalid)
	}
	return cases, fingerprints, nil
}

func experimentScore(ctx context.Context, plan *al.Plan, cases []Scenario, score ExperimentScore) (ExperimentScore, error) {
	side := DraftComparisonSide{}
	for _, row := range cases {
		if ctx.Err() != nil {
			return ExperimentScore{}, al.Reject(al.Canceled)
		}
		out, code := evaluateComparedDraft(ctx, plan, row)
		if ctx.Err() != nil || code == al.Canceled || code == al.Denied {
			return ExperimentScore{}, al.Reject(experimentCodeOrCancel(ctx, code))
		}
		side.add(out, row.Expected, code)
	}
	score.Correct, score.Wrong, score.Failed = side.Correct, side.Wrong, side.Failed
	return score, nil
}

func experimentCodeOrCancel(ctx context.Context, code al.Code) al.Code {
	if ctx.Err() != nil {
		return al.Canceled
	}
	return code
}

func experimentWinner(scores []ExperimentScore, minimum int) (string, string) {
	winner, best, ties := "", minimum-1, 0
	for _, score := range scores {
		if score.Failed > 0 || score.Correct < minimum || score.Correct < best {
			continue
		}
		if score.Correct > best {
			winner, best, ties = score.ID, score.Correct, 1
		} else {
			ties++
		}
	}
	switch ties {
	case 0:
		return "", "no_selection"
	case 1:
		return winner, "selected"
	default:
		return "", "ambiguous"
	}
}

// SelectExperiment uses validation data only. A non-selected report has no artifact.
func SelectExperiment(ctx context.Context, s al.Snapshot, spec ExperimentSpec, candidates []ExperimentCandidate, validation []byte) (ExperimentSelection, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	fail := func(e error) (ExperimentSelection, []byte, error) { return ExperimentSelection{}, nil, e }
	if !validExperimentSpec(spec) || len(candidates) < 2 {
		return fail(al.Reject(al.Invalid))
	}
	if len(candidates) > MaxExperimentCandidates {
		return fail(al.Reject(al.Limit))
	}
	g, e := newDraftContractGate(ctx, s, spec.Contract)
	if e != nil {
		return fail(e)
	}
	validationCases, excluded, e := experimentCases(ctx, spec, validation, "validation", spec.ValidationSHA256, g, nil)
	if e != nil {
		return fail(e)
	}
	candidates = slices.Clone(candidates)
	slices.SortFunc(candidates, func(a, b ExperimentCandidate) int { return strings.Compare(a.ID, b.ID) })
	plans := make([]*al.Plan, len(candidates))
	report := ExperimentSelection{Cases: len(validationCases), Scores: make([]ExperimentScore, len(candidates))}
	total := 0
	for i, c := range candidates {
		if !experimentLabel(c.ID) || !validDigest(c.SHA256) || (i > 0 && candidates[i-1].ID == c.ID) {
			return fail(al.Reject(al.Invalid))
		}
		if len(c.Formula) > MaxDraftBytes || total+len(c.Formula) > 1<<20 {
			return fail(al.Reject(al.Limit))
		}
		total += len(c.Formula)
		raw := bytes.Clone(c.Formula)
		if chainDigest(raw) != c.SHA256 {
			return fail(al.Reject(al.Conflict))
		}
		p, e := g.compile(ctx, s, raw)
		if e != nil {
			return fail(e)
		}
		plans[i] = p
		report.Scores[i] = ExperimentScore{ID: c.ID, SHA256: c.SHA256, PlanSHA256: p.Hash()}
	}
	for i, p := range plans {
		report.Scores[i], e = experimentScore(ctx, p, validationCases, report.Scores[i])
		if e != nil {
			return fail(e)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	report.Winner, report.Status = experimentWinner(report.Scores, spec.MinCorrect)
	if report.Winner == "" {
		return report, nil, nil
	}
	i := slices.IndexFunc(report.Scores, func(x ExperimentScore) bool { return x.ID == report.Winner })
	spec.Contract.Allow = slices.Clone(spec.Contract.Allow)
	slices.Sort(spec.Contract.Allow)
	raw, e := json.Marshal(experimentArtifact{1, "formula_experiment", spec, report, plans[i].Canonical(), excluded})
	if e != nil {
		return fail(al.Reject(al.Invalid))
	}
	if len(raw) > MaxExperimentArtifactBytes {
		return fail(al.Reject(al.Limit))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return report, raw, nil
}
