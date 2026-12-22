package atomloom

import (
	"context"
	"encoding/json"
)

type PreviewDetailValue struct {
	Status string `json:"status"`
	JSON   string `json:"json,omitempty"`
}

// PreviewStepDetail contains only the selected call's actual normalized
// arguments before invocation and validated result from that invocation.
type PreviewStepDetail struct {
	ID     string             `json:"id"`
	Args   PreviewDetailValue `json:"args"`
	Result PreviewDetailValue `json:"result"`
}

// ExecutePreviewStepDetail executes a pinned flat capability-free native plan
// once and discards ordinary results. Host hooks/resume are not accepted. Any
// error or cancellation returns no detail, including later failures.
func (p *Plan) ExecutePreviewStepDetail(ctx context.Context, in Inputs, l Limits, id, pin string) (PreviewStepDetail, error) {
	return p.executePreviewStepDetail(ctx, in, l, id, pin, false)
}

// ExecutePreviewEntryStepDetail permits sibling entry lets to call pure
// subformulas, but the selected step must still be one native entry let.
// Hosts with a source bundle must separately validate even unreachable
// definitions before calling; a compiled Plan only knows reachable targets.
func (p *Plan) ExecutePreviewEntryStepDetail(ctx context.Context, in Inputs, l Limits, id, pin string) (PreviewStepDetail, error) {
	return p.executePreviewStepDetail(ctx, in, l, id, pin, true)
}

func (p *Plan) executePreviewStepDetail(ctx context.Context, in Inputs, l Limits, id, pin string, composed bool) (PreviewStepDetail, error) {
	var zero PreviewStepDetail
	if p == nil || ctx == nil || !idRE.MatchString(id) {
		return zero, Reject(Invalid)
	}
	if pin == "" || p.Hash() != pin {
		return zero, Reject(Conflict)
	}
	if ctx.Err() != nil {
		return zero, Reject(Canceled)
	}
	if l.Checkpoint != nil || l.Guard != nil || l.Simulate != nil || l.OnStep != nil || l.OnSimulation != nil || l.Clock != nil || l.Jitter != nil {
		return zero, Reject(Denied)
	}
	if err := p.RequirePure(); err != nil {
		return zero, err
	}
	if len(p.order) > maxPreviewValueSteps {
		return zero, Reject(Limit)
	}
	found := false
	for _, step := range p.order {
		target := p.blocks[step.ID].targets["main"]
		if step.Control != nil || (!(composed && step.ID != id) && (target.plan != nil || target.b.atom == nil)) {
			return zero, Reject(Denied)
		}
		found = found || step.ID == id
	}
	if !found {
		return zero, Reject(Invalid)
	}
	detail := PreviewStepDetail{ID: id}
	if _, e := p.executePlan(ctx, in, l, executionOptions{previewDetail: &detail}); e != nil {
		return zero, e
	}
	if ctx.Err() != nil {
		return zero, Reject(Canceled)
	}
	if detail.Args.Status == "" || detail.Result.Status == "" {
		return zero, Reject(Failed)
	}
	return detail, nil
}

func boundedStepDetailValue(value any) PreviewDetailValue {
	// A cheap, short-circuiting lower bound on encoded size avoids marshalling
	// unbounded repeats of a shared value. Normalized strings/keys escaping can
	// expand by up to 6x, so the subsequent marshal is itself bounded.
	room := maxPreviewValueBytes
	if !detailMayFit(value, &room) {
		return PreviewDetailValue{Status: "too_large"}
	}
	data, e := json.Marshal(value)
	if e != nil {
		return PreviewDetailValue{Status: "unavailable"}
	}
	if len(data) > maxPreviewValueBytes {
		return PreviewDetailValue{Status: "too_large"}
	}
	return PreviewDetailValue{Status: "shown", JSON: string(data)}
}

func detailMayFit(value any, room *int) bool {
	*room--
	if *room < 0 {
		return false
	}
	switch x := value.(type) {
	case string:
		*room -= len(x) + 1
	case Inputs:
		for key, v := range x {
			*room -= len(key) + 3
			if *room < 0 || !detailMayFit(v, room) {
				return false
			}
		}
	case []any:
		for _, v := range x {
			if !detailMayFit(v, room) {
				return false
			}
		}
	}
	return *room >= 0
}
