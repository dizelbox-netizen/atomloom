package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

const referenceTraceBytes = 512 << 10

func referenceBindings(v any) (map[string]string, bool) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) > 128 {
		return nil, false
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		ref, ok := v.(string)
		if !ok {
			return nil, false
		}
		out[k] = ref
	}
	return out, true
}

func referenceTraces(v any) ([]lab.ReferenceTrace, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]lab.ReferenceTrace, 0, len(rows))
	for _, row := range rows {
		m, ok := row.(al.Inputs)
		if !ok || len(m) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, idOK := m["case_id"].(string)
		family, familyOK := m["family"].(string)
		steps, stepsOK := m["steps"].([]any)
		outputs, outputsOK := referenceBindings(m["outputs"])
		if !idOK || !familyOK || !stepsOK || !outputsOK {
			return nil, al.Reject(al.Invalid)
		}
		trace := lab.ReferenceTrace{ID: id, Family: family, Outputs: outputs, Steps: make([]lab.ReferenceStep, 0, len(steps))}
		for _, step := range steps {
			w, ok := step.(al.Inputs)
			if !ok || len(w) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			id, idOK := w["id"].(string)
			use, useOK := w["use"].(string)
			bindings, bindingsOK := referenceBindings(w["bindings"])
			if !idOK || !useOK || !bindingsOK {
				return nil, al.Reject(al.Invalid)
			}
			trace.Steps = append(trace.Steps, lab.ReferenceStep{ID: id, Use: use, Bindings: bindings})
		}
		out = append(out, trace)
	}
	return out, nil
}

func referenceHoldout(v any) ([]lab.Scenario, error) {
	rows, ok := v.([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > lab.MaxDraftCases {
		return nil, al.Reject(al.Limit)
	}
	out := make([]lab.Scenario, 0, len(rows))
	for _, row := range rows {
		m, ok := row.(al.Inputs)
		if !ok || len(m) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, idOK := m["case_id"].(string)
		family, familyOK := m["family"].(string)
		in, inOK := m["input"].(al.Inputs)
		expected, expectedOK := m["expected"].(al.Inputs)
		if !idOK || !familyOK || !inOK || !expectedOK {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, lab.Scenario{Schema: 1, ID: id, Family: family, Input: in, Expected: expected})
	}
	return out, nil
}

func inferTraceCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 4 || args[0] != "infer-trace-draft" {
		return nil, al.Reject(al.Invalid)
	}
	contract, traces, holdout, e := referenceFreezeArgs(args[1:])
	if e != nil {
		return nil, e
	}
	f, report, e := lab.InferReferenceDraft(ctx, s, contract, traces, holdout)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	return al.Inputs{"document": f, "status": report.Status, "plan_hash": report.PlanHash, "cases": report.Cases}, nil
}
