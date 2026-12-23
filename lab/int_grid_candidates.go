package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxIntGridCandidateRequestBytes = 32 << 10
const maxIntGridCandidateReplyBytes = 64 << 10

type IntGridCandidateRequest struct {
	Schema        int                   `json:"schema"`
	IncumbentPlan string                `json:"incumbent_plan"`
	Contract      DraftContract         `json:"contract"`
	Axes          [2]IntLiteralGridAxis `json:"axes"`
	MaxCandidates int                   `json:"max_candidates"`
}

type IntGridCandidate struct {
	ID            string   `json:"id"`
	Values        [2]int64 `json:"values"`
	FormulaSHA256 string   `json:"formula_sha256"`
	PlanSHA256    string   `json:"plan_sha256"`
	FormulaJSON   string   `json:"formula_json"`
}

type IntGridCandidateReport struct {
	Schema        int                   `json:"schema"`
	Status        string                `json:"status"`
	BaseSHA256    string                `json:"base_sha256"`
	RequestSHA256 string                `json:"request_sha256"`
	IncumbentPlan string                `json:"incumbent_plan"`
	Axes          [2]IntLiteralGridAxis `json:"axes"`
	Candidates    []IntGridCandidate    `json:"candidates"`
}

func ParseIntGridCandidateRequest(raw []byte) (IntGridCandidateRequest, error) {
	var req IntGridCandidateRequest
	fail := func(c al.Code) (IntGridCandidateRequest, error) { return IntGridCandidateRequest{}, al.Reject(c) }
	if len(raw) > MaxIntGridCandidateRequestBytes {
		return fail(al.Limit)
	}
	if e := literalChainScalarJSON(string(raw)); e != nil {
		return req, e
	}
	v, e := al.Decode(raw)
	if e != nil {
		return req, e
	}
	m, ok := v.(al.Inputs)
	if !ok || !experimentKeys(m, "schema", "incumbent_plan", "contract", "axes", "max_candidates") {
		return fail(al.Invalid)
	}
	schema, a := m["schema"].(int64)
	plan, b := m["incumbent_plan"].(string)
	rawAxes, c := m["axes"].([]any)
	max, d := m["max_candidates"].(int64)
	if !a || !b || !c || !d || schema != 1 || !validDigest(plan) || len(rawAxes) != 2 || max < 1 {
		return fail(al.Invalid)
	}
	if max > MaxExperimentCandidates {
		return fail(al.Limit)
	}
	if !experimentKeys(m["contract"], "description", "inputs", "outputs", "allow") {
		return fail(al.Invalid)
	}
	contract, e := DecodeDraftContract(m["contract"])
	if e != nil {
		return req, e
	}
	req = IntGridCandidateRequest{Schema: 1, IncumbentPlan: plan, Contract: contract, MaxCandidates: int(max)}
	for i, rawAxis := range rawAxes {
		x, ok := rawAxis.(al.Inputs)
		if !ok || !experimentKeys(x, "step", "port", "values") {
			return fail(al.Invalid)
		}
		step, a := x["step"].(string)
		port, b := x["port"].(string)
		values, c := x["values"].([]any)
		if !a || !b || !c || !relationLabel.MatchString(step) || !relationLabel.MatchString(port) || len(values) < 2 {
			return fail(al.Invalid)
		}
		if len(values) > MaxIntGridAxisValues {
			return fail(al.Limit)
		}
		axis := IntLiteralGridAxis{Step: step, Port: port, Values: make([]int64, 0, len(values))}
		for _, v := range values {
			n, ok := v.(int64)
			if !ok {
				return fail(al.Invalid)
			}
			axis.Values = append(axis.Values, n)
		}
		slices.Sort(axis.Values)
		for j := 1; j < len(axis.Values); j++ {
			if axis.Values[j] == axis.Values[j-1] {
				return fail(al.Invalid)
			}
		}
		req.Axes[i] = axis
	}
	a0, a1 := req.Axes[0], req.Axes[1]
	if a0.Step == a1.Step && a0.Port == a1.Port {
		return fail(al.Invalid)
	}
	if a1.Step < a0.Step || (a1.Step == a0.Step && a1.Port < a0.Port) {
		req.Axes = [2]IntLiteralGridAxis{a1, a0}
	}
	if len(a0.Values)*len(a1.Values) > req.MaxCandidates {
		return fail(al.Limit)
	}
	return req, nil
}

// GenerateIntGridCandidates exports the whole unscored grid from two pinned
// documents. No examples/calibration or handler execution is involved. Only
// authored top-level int64 literal slots in one flat pure JSON plan can vary.
func GenerateIntGridCandidates(ctx context.Context, s al.Snapshot, base []byte, expectedBase string, request []byte, expectedRequest string) (IntGridCandidateReport, error) {
	fail := func(c al.Code) (IntGridCandidateReport, error) { return IntGridCandidateReport{}, al.Reject(c) }
	if ctx == nil || !validDigest(expectedBase) || !validDigest(expectedRequest) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(base) > MaxDraftBytes || len(request) > MaxIntGridCandidateRequestBytes {
		return fail(al.Limit)
	}
	if chainDigest(base) != expectedBase || chainDigest(request) != expectedRequest {
		return fail(al.Conflict)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, e := ParseIntGridCandidateRequest(request)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if e = literalChainScalarJSON(string(base)); e != nil {
		return fail(al.CodeOf(e))
	}
	f, e := al.Parse(base)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	for _, step := range f.Steps {
		if step.Control != nil {
			return fail(al.Denied)
		}
	}
	g, e := newDraftContractGate(ctx, s, req.Contract)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	baseline, e := g.compileParsed(s, f)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if e = baseline.RequirePure(); e != nil {
		return fail(al.CodeOf(e))
	}
	if baseline.Hash() != req.IncumbentPlan {
		return fail(al.Conflict)
	}
	canonical := baseline.Canonical()
	original, e := al.Parse(canonical)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	var slots [2]int
	for i, a := range req.Axes {
		slots[i], e = gridLiteralSlot(s, original, a)
		if e != nil {
			return fail(al.CodeOf(e))
		}
	}
	// Reuse the stock exact clone-and-compile tuple logic, not its
	// calibration/assessment preparation or execution.
	p := preparedIntGrid{gate: g, baseline: baseline, canonical: canonical, axes: req.Axes, slots: slots}
	report := IntGridCandidateReport{Schema: 1, Status: "int_literal_grid_candidates", BaseSHA256: expectedBase, RequestSHA256: expectedRequest,
		IncumbentPlan: baseline.Hash(), Axes: req.Axes, Candidates: []IntGridCandidate{}}
	seen := map[string]string{}
	for _, a := range req.Axes[0].Values {
		for _, b := range req.Axes[1].Values {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			values := [2]int64{a, b}
			plan, e := p.compile(s, values)
			if e != nil {
				return fail(al.CodeOf(e))
			}
			doc := plan.Canonical()
			if len(doc) > MaxDraftBytes {
				return fail(al.Limit)
			}
			digest := chainDigest(doc)
			if previous, ok := seen[plan.Hash()]; ok {
				if previous != digest {
					return fail(al.Conflict)
				}
				continue
			}
			seen[plan.Hash()] = digest
			report.Candidates = append(report.Candidates, IntGridCandidate{ID: fmt.Sprintf("candidate%d", len(report.Candidates)+1), Values: values,
				FormulaSHA256: digest, PlanSHA256: plan.Hash(), FormulaJSON: string(doc)})
		}
	}
	wire, e := json.Marshal(report)
	if e != nil {
		return fail(al.Failed)
	}
	if len(wire) > maxIntGridCandidateReplyBytes-1 {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}
