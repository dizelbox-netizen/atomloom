package atomloom

import "context"

// PreviewNestedStepDetail identifies one native let in one ordinary root call.
// Each value is detached and bounded the same way as a flat step detail.
type PreviewNestedStepDetail struct {
	CallID  string `json:"call_id"`
	Section string `json:"section"`
	Role    string `json:"role,omitempty"`
	PreviewStepDetail
}

func (p *Plan) nestedPreviewDetailPath(callID, section, id, role string) (string, error) {
	if p == nil || !idRE.MatchString(callID) || !idRE.MatchString(id) || !ValidOperationKey(section) {
		return "", Reject(Invalid)
	}
	if len(p.order) > maxPreviewValueSteps {
		return "", Reject(Limit)
	}
	block, ok := p.blocks[callID]
	if !ok {
		return "", Reject(Invalid)
	}
	var selected *Plan
	key := "main"
	for _, s := range p.order {
		if s.ID != callID {
			continue
		}
		switch {
		case role == "":
			if s.Control != nil || s.Use != section {
				return "", Reject(Denied)
			}
		case s.Control == nil || block.ctrl.Op != "parallel":
			return "", Reject(Denied)
		default:
			if len(block.targets) > 8 {
				return "", Reject(Limit)
			}
			key = role
			expected := s.Use
			if key != "main" {
				expected = block.ctrl.Cases[key]
			}
			if expected != section {
				return "", Reject(Denied)
			}
		}
		selected = block.targets[key].plan
		break
	}
	if selected == nil {
		return "", Reject(Denied)
	}
	if len(selected.order) > maxPreviewValueSteps {
		return "", Reject(Limit)
	}
	for _, s := range selected.order {
		if s.ID != id {
			continue
		}
		target := selected.blocks[id].targets["main"]
		if s.Control != nil || target.plan != nil || target.b.atom == nil || target.b.spec.Effect != Pure || len(target.b.spec.Capabilities) != 0 {
			return "", Reject(Denied)
		}
		return callID + "." + key + "." + id + ".main", nil
	}
	return "", Reject(Invalid)
}

// ExecutePreviewNestedStepDetail evaluates the pinned root exactly once. It
// does not return ordinary outputs, or any capture after an error/cancel.
// Hosts with authored bundles must separately validate unused definitions.
func (p *Plan) ExecutePreviewNestedStepDetail(ctx context.Context, in Inputs, l Limits, callID, section, id, pin string) (PreviewNestedStepDetail, error) {
	return p.executePreviewNestedStepDetail(ctx, in, l, callID, section, id, pin, "")
}

// ExecutePreviewParallelStepDetail observes exactly one statically selected
// named root PARALLEL target. This diagnostic always uses one worker.
func (p *Plan) ExecutePreviewParallelStepDetail(ctx context.Context, in Inputs, l Limits, callID, section, id, pin, role string) (PreviewNestedStepDetail, error) {
	if !idRE.MatchString(role) || role == "call" {
		return PreviewNestedStepDetail{}, Reject(Invalid)
	}
	return p.executePreviewNestedStepDetail(ctx, in, l, callID, section, id, pin, role)
}

func (p *Plan) executePreviewNestedStepDetail(ctx context.Context, in Inputs, l Limits, callID, section, id, pin, role string) (PreviewNestedStepDetail, error) {
	var zero PreviewNestedStepDetail
	if p == nil || ctx == nil {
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
	path, e := p.nestedPreviewDetailPath(callID, section, id, role)
	if e != nil {
		return zero, e
	}
	detail := PreviewStepDetail{ID: id}
	l.Workers = 1
	if _, e = p.executePlan(ctx, in, l, executionOptions{previewDetail: &detail, previewDetailPath: path}); e != nil {
		return zero, e
	}
	if ctx.Err() != nil {
		return zero, Reject(Canceled)
	}
	if detail.Args.Status == "" || detail.Result.Status == "" {
		return zero, Reject(Failed)
	}
	return PreviewNestedStepDetail{CallID: callID, Section: section, Role: role, PreviewStepDetail: detail}, nil
}
