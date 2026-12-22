package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// ReferenceTrace preserves explicit lineage only; it cannot hold observations,
// literal values, or a full executable formula.
type ReferenceTrace struct {
	ID      string            `json:"case_id"`
	Family  string            `json:"family"`
	Steps   []ReferenceStep   `json:"steps"`
	Outputs map[string]string `json:"outputs"`
}

type ReferenceStep struct {
	ID       string            `json:"id"`
	Use      string            `json:"use"`
	Bindings map[string]string `json:"bindings"`
}

const (
	referenceMaxTraces   = 32
	referenceMaxSteps    = 128
	referenceMaxPorts    = 128
	referenceMaxMetadata = 1 << 20
)

func referenceName(s string) bool {
	return len(s) <= 64 && !strings.Contains(s, ".") && al.ValidOperationKey(s+"@1.0.0")
}

type referenceValue struct {
	expr al.Expr
	kind al.Kind
}

func referenceContractPath(ref string, names map[string]referenceValue, want al.Kind) (al.Expr, error) {
	// The lookup whitelist contains only exact contract inputs and previously
	// declared step IDs. No expression, literal, or forward reference exists.
	if len(ref) > 71 {
		return al.Expr{}, al.Reject(al.Limit)
	}
	value, ok := names[ref]
	if !ok || value.kind != want {
		return al.Expr{}, al.Reject(al.Invalid)
	}
	return value.expr, nil
}

func referenceMetadataSize(ctx context.Context, trace ReferenceTrace, size *int) error {
	if len(trace.Steps) > referenceMaxSteps || len(trace.Outputs) > referenceMaxPorts {
		return al.Reject(al.Limit)
	}
	if len(trace.Steps) == 0 {
		return al.Reject(al.Invalid)
	}
	add := func(length int) error {
		if length > referenceMaxMetadata-*size {
			return al.Reject(al.Limit)
		}
		*size += length
		return nil
	}
	for _, s := range trace.Steps {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(s.ID) > 64 || len(s.Use) > 158 || len(s.Bindings) > referenceMaxPorts {
			return al.Reject(al.Limit)
		}
		if s.Bindings == nil {
			return al.Reject(al.Invalid)
		}
		if e := add(len(s.ID) + len(s.Use)); e != nil {
			return e
		}
		for k, v := range s.Bindings {
			if len(k) > 64 || len(v) > 71 {
				return al.Reject(al.Limit)
			}
			if e := add(len(k) + len(v)); e != nil {
				return e
			}
		}
	}
	for k, v := range trace.Outputs {
		if len(k) > 64 || len(v) > 71 {
			return al.Reject(al.Limit)
		}
		if e := add(len(k) + len(v)); e != nil {
			return e
		}
	}
	return nil
}

func referenceFormula(ctx context.Context, g draftGate, specs map[string]al.Spec, trace ReferenceTrace) (al.Formula, error) {
	formula := al.New("reference_draft", maps.Clone(g.in))
	names := make(map[string]referenceValue, len(g.in)+len(trace.Steps))
	for port, kind := range g.in {
		ref := "inputs." + port
		names[ref] = referenceValue{al.Ref(ref), kind}
	}
	for i, step := range trace.Steps {
		if ctx.Err() != nil {
			return al.Formula{}, al.Reject(al.Canceled)
		}
		ref := "steps." + step.ID
		if !referenceName(step.ID) || !al.ValidOperationKey(step.Use) {
			return al.Formula{}, al.Reject(al.Invalid)
		}
		if _, exists := names[ref]; exists {
			return al.Formula{}, al.Reject(al.Invalid)
		}
		spec, ok := specs[step.Use]
		if !ok {
			return al.Formula{}, al.Reject(al.Denied)
		}
		if len(step.Bindings) != len(spec.Inputs) {
			return al.Formula{}, al.Reject(al.Invalid)
		}
		args := al.Args{}
		for port, kind := range spec.Inputs {
			expr, e := referenceContractPath(step.Bindings[port], names, kind)
			if e != nil {
				return al.Formula{}, e
			}
			args[port] = expr
		}
		// Never emit source ids: only fixed deterministic synthetic names.
		expr := formula.Add(fmt.Sprintf("step%d", i+1), step.Use, args)
		names[ref] = referenceValue{expr, spec.Output}
	}
	if len(trace.Outputs) != len(g.out) {
		return al.Formula{}, al.Reject(al.Invalid)
	}
	for port, kind := range g.out {
		expr, e := referenceContractPath(trace.Outputs[port], names, kind)
		if e != nil {
			return al.Formula{}, e
		}
		formula.Outputs[port] = expr
	}
	return formula, nil
}

// InferReferenceDraft requires agreement from at least three distinct source
// families. The exact candidate is checked by the pure draft evaluator on a
// separate fixture set; no candidate choice can depend on the holdout.
func InferReferenceDraft(ctx context.Context, s al.Snapshot, c DraftContract, traces []ReferenceTrace, holdout []Scenario) (al.Formula, DraftReport, error) {
	fail := func(e error) (al.Formula, DraftReport, error) { return al.Formula{}, DraftReport{}, e }
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	if len(traces) > referenceMaxTraces || len(holdout) > MaxDraftCases {
		return fail(al.Reject(al.Limit))
	}
	if len(traces) < 3 {
		return fail(al.Reject(al.Invalid))
	}
	ids, families := map[string]bool{}, map[string]bool{}
	size := 0
	for _, trace := range traces {
		if len(trace.ID) > 256 || len(trace.Family) > 256 {
			return fail(al.Reject(al.Limit))
		}
		if !motifLabelOK(trace.ID) || !motifLabelOK(trace.Family) || ids[trace.ID] {
			return fail(al.Reject(al.Invalid))
		}
		ids[trace.ID], families[trace.Family] = true, true
		if e := referenceMetadataSize(ctx, trace, &size); e != nil {
			return fail(e)
		}
	}
	if len(families) < 3 {
		return fail(al.Reject(al.Invalid))
	}
	for _, ex := range holdout {
		if len(ex.ID) > 256 || len(ex.Family) > 256 {
			return fail(al.Reject(al.Limit))
		}
		if !motifLabelOK(ex.ID) || !motifLabelOK(ex.Family) || len(ex.Allowed) != 0 || ex.State != "" || !ex.AsOf.IsZero() {
			return fail(al.Reject(al.Invalid))
		}
		if ids[ex.ID] || families[ex.Family] {
			return fail(al.Reject(al.Conflict))
		}
	}
	g, e := newDraftGate(ctx, s, c, holdout)
	if e != nil {
		return fail(e)
	}
	specs := make(map[string]al.Spec, len(g.specs))
	for _, spec := range g.specs {
		specs[spec.Key()] = spec
	}
	var proposal al.Formula
	var raw []byte
	for i, trace := range traces {
		f, e := referenceFormula(ctx, g, specs, trace)
		if e != nil {
			return fail(e)
		}
		// Every trace was type-checked and lowered to deterministic stepN
		// references. Compare the normalized formulas, not source-local
		// labels; ordered operations, exact versions, ports and edges remain.
		normalized, e := json.Marshal(f)
		if e != nil {
			return fail(al.Reject(al.Invalid))
		}
		if len(normalized) > MaxDraftBytes {
			return fail(al.Reject(al.Limit))
		}
		if i == 0 {
			proposal, raw = f, normalized
		} else if !bytes.Equal(raw, normalized) {
			return fail(al.Reject(al.Conflict))
		}
	}
	// The same compiled pure oracle gate as CheckDraft validates the one
	// candidate without passing fixture data to any provider.
	report, e := g.check(ctx, s, raw)
	if e != nil {
		return fail(e)
	}
	return proposal, report, nil
}
