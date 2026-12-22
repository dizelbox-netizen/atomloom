package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxIntLiteralReceiptBytes = 64 << 10

type literalTuningReceipt struct {
	Schema            int                `json:"schema"`
	Type              string             `json:"type"`
	Contract          DraftContract      `json:"contract"`
	Location          IntLiteralLocation `json:"location"`
	Value             int64              `json:"value"`
	IncumbentFile     string             `json:"incumbent_sha256"`
	IncumbentPlan     string             `json:"incumbent_plan"`
	CandidateFile     string             `json:"candidate_sha256"`
	CandidatePlan     string             `json:"candidate_plan"`
	CalibrationInputs []string           `json:"calibration_inputs"`
}

// TuneIntLiteralWithReceipt records exact normalized calibration input
// exclusions for a unique draft. Digests are not anonymization or attestation.
func TuneIntLiteralWithReceipt(ctx context.Context, s al.Snapshot, c DraftContract, incumbent []byte, expectedPin string, location IntLiteralLocation, values []int64, calibration []Scenario) (IntLiteralTuning, []byte, string, error) {
	fail := func(code al.Code) (IntLiteralTuning, []byte, string, error) {
		return IntLiteralTuning{}, nil, "", al.Reject(code)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, err := comparisonGate(ctx, s, c, incumbent, nil, calibration)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	excluded := make([]string, 0, len(g.cases))
	for _, ex := range g.cases {
		excluded = append(excluded, identify(ex).Input)
	}
	slices.Sort(excluded)
	if !literalReceiptInputs(excluded) {
		return fail(al.Invalid)
	}
	// The receipt never stores the free-text contract description.
	c = DraftContract{Description: "literal tuning", Inputs: g.in, Outputs: g.out, Allow: slices.Clone(c.Allow)}
	slices.Sort(c.Allow)
	result, err := TuneIntLiteral(ctx, s, c, incumbent, expectedPin, location, values, calibration)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if result.Selected == nil {
		return result, nil, "", nil
	}
	w := literalTuningReceipt{Schema: 1, Type: "int_literal_tuning", Contract: c, Location: location, Value: result.Selected.Value,
		IncumbentFile: chainDigest(incumbent), IncumbentPlan: expectedPin, CandidateFile: chainDigest(result.Document), CandidatePlan: result.Selected.PlanHash, CalibrationInputs: excluded}
	raw, err := json.Marshal(w)
	if err != nil {
		return fail(al.Invalid)
	}
	if len(raw) > MaxIntLiteralReceiptBytes {
		return fail(al.Limit)
	}
	return result, raw, chainDigest(raw), nil
}

func literalReceiptInputs(in []string) bool {
	if len(in) == 0 || len(in) > MaxDraftCases {
		return false
	}
	for i, h := range in {
		if !validDigest(h) || i > 0 && in[i-1] >= h {
			return false
		}
	}
	return true
}

type FrozenIntLiteralTuning struct{ wire literalTuningReceipt }

// OpenIntLiteralTuning authenticates nothing: the caller supplies an
// independently trusted exact pin through their own review process.
func OpenIntLiteralTuning(raw []byte, pin string) (*FrozenIntLiteralTuning, error) {
	if len(raw) > MaxIntLiteralReceiptBytes {
		return nil, al.Reject(al.Limit)
	}
	if !validDigest(pin) || chainDigest(raw) != pin {
		return nil, al.Reject(al.Conflict)
	}
	if _, err := al.Decode(raw); err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	var w literalTuningReceipt
	if err := json.Unmarshal(raw, &w); err != nil || w.Schema != 1 || w.Type != "int_literal_tuning" ||
		w.Contract.Description != "literal tuning" || !draftPorts(w.Contract.Inputs) || !draftPorts(w.Contract.Outputs) ||
		len(w.Contract.Outputs) == 0 || len(w.Contract.Allow) == 0 || len(w.Contract.Allow) > 128 || !slices.IsSorted(w.Contract.Allow) ||
		w.Location.Step == "" || w.Location.Port == "" || !validDigest(w.IncumbentFile) || !validDigest(w.IncumbentPlan) ||
		!validDigest(w.CandidateFile) || !validDigest(w.CandidatePlan) || !literalReceiptInputs(w.CalibrationInputs) {
		return nil, al.Reject(al.Invalid)
	}
	for i, k := range w.Contract.Allow {
		if !al.ValidOperationKey(k) || i > 0 && w.Contract.Allow[i-1] == k {
			return nil, al.Reject(al.Invalid)
		}
	}
	canonical, err := json.Marshal(w)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, al.Reject(al.Invalid)
	}
	return &FrozenIntLiteralTuning{wire: w}, nil
}

// Verify performs a fresh paired evaluation after rejecting exact calibration
// reuse in either suite, even if labels were changed. It does not detect
// semantic overlap, rerank candidates, or promote the draft.
func (t *FrozenIntLiteralTuning) Verify(ctx context.Context, s al.Snapshot, incumbent, candidate []byte, regression, fresh []Scenario) (SplitDraftComparison, error) {
	fail := func(c al.Code) (SplitDraftComparison, error) { return SplitDraftComparison{}, al.Reject(c) }
	if t == nil {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(incumbent) > MaxDraftBytes || len(candidate) > MaxDraftBytes || len(regression) > MaxDraftCases || len(fresh) > MaxDraftCases-len(regression) {
		return fail(al.Limit)
	}
	if len(regression) == 0 || len(fresh) == 0 {
		return fail(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	w := t.wire
	if chainDigest(incumbent) != w.IncumbentFile || chainDigest(candidate) != w.CandidateFile {
		return fail(al.Conflict)
	}
	cases := make([]Scenario, 0, len(regression)+len(fresh))
	cases = append(cases, regression...)
	cases = append(cases, fresh...)
	g, err := comparisonGate(ctx, s, w.Contract, incumbent, candidate, cases)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	for _, ex := range g.cases {
		if _, found := slices.BinarySearch(w.CalibrationInputs, identify(ex).Input); found {
			return fail(al.Conflict)
		}
	}
	before, err := g.compileTuningFlat(ctx, s, incumbent)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	after, err := g.compileTuningFlat(ctx, s, candidate)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if before.Hash() != w.IncumbentPlan || after.Hash() != w.CandidatePlan {
		return fail(al.Conflict)
	}
	f, err := al.Parse(before.Canonical())
	if err != nil {
		return fail(al.CodeOf(err))
	}
	at := slices.IndexFunc(f.Steps, func(step al.Step) bool { return step.ID == w.Location.Step })
	if at < 0 || f.Steps[at].Control != nil {
		return fail(al.Invalid)
	}
	expr, ok := f.Steps[at].With[w.Location.Port]
	if !ok {
		return fail(al.Invalid)
	}
	raw, err := json.Marshal(expr)
	if err != nil {
		return fail(al.Invalid)
	}
	val, err := al.Decode(raw)
	shape, ok := val.(al.Inputs)
	if err != nil || !ok || len(shape) != 1 {
		return fail(al.Invalid)
	}
	if _, ok := shape["value"].(int64); !ok {
		return fail(al.Invalid)
	}
	f.Steps[at].With[w.Location.Port] = al.Value(w.Value)
	reconstructed, err := g.compileParsed(s, f)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if reconstructed.Hash() != after.Hash() || !bytes.Equal(reconstructed.Canonical(), candidate) {
		return fail(al.Conflict)
	}
	return CompareDraftsSplit(ctx, s, w.Contract, incumbent, candidate, w.IncumbentPlan, regression, fresh)
}
