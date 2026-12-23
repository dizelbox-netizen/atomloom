package studio

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const previewTopLevelScope = "top_level"

type previewCompletedStep struct {
	ID         string  `json:"id"`
	OutputKind al.Kind `json:"output_kind"`
	State      string  `json:"state"`
}
type previewExecutionTrace struct {
	Scope string                 `json:"scope"`
	Steps []previewCompletedStep `json:"steps"`
}

func collectPreviewTrace(nodes []stepView) (*previewExecutionTrace, func(string, int, int)) {
	trace := &previewExecutionTrace{Scope: previewTopLevelScope, Steps: make([]previewCompletedStep, 0, len(nodes))}
	kinds := make(map[string]al.Kind, len(nodes))
	for _, step := range nodes {
		kinds[step.ID] = step.Output
	}
	// Native OnStep is synchronous and fires only for completed top-level
	// logical steps, including logical completions served from a run cache.
	return trace, func(id string, _, _ int) {
		kind, ok := kinds[id]
		if !ok || len(trace.Steps) >= len(nodes) {
			return
		}
		trace.Steps = append(trace.Steps, previewCompletedStep{ID: id, OutputKind: kind, State: "completed"})
	}
}

func attachPreviewTrace(reply al.Inputs, trace *previewExecutionTrace, stepCount int) {
	if trace == nil || len(trace.Steps) != stepCount {
		return
	}
	reply["trace"] = trace
	raw, err := json.Marshal(reply)
	if err != nil || len(raw) > maxResponse {
		delete(reply, "trace")
	}
}

// This marker is an eligibility statement about the complete compiled plan,
// including unexecuted branches. It is not a signature or execution receipt.
func attachPurePreviewTraceMarker(reply al.Inputs, p *al.Plan) {
	if reply["trace"] == nil || reply["outputs"] == nil || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
		return
	}
	reply["trace_pure"] = true
	raw, err := json.Marshal(reply)
	if err != nil || len(raw) > maxResponse {
		delete(reply, "trace_pure")
	}
}
