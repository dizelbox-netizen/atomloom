package lab

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type CrossoverStepView struct {
	ID           string   `json:"id"`
	Operation    string   `json:"operation"`
	Kind         al.Kind  `json:"kind"`
	Dependencies []string `json:"dependencies"`
}
type CrossoverOutputView struct {
	Name     string   `json:"name"`
	Step     string   `json:"step"`
	Kind     al.Kind  `json:"kind"`
	Required al.Ports `json:"required"`
}
type CrossoverParentView struct {
	SHA256     string                `json:"sha256"`
	PlanSHA256 string                `json:"plan_sha256"`
	Contract   DraftContract         `json:"contract"`
	Steps      []CrossoverStepView   `json:"steps"`
	Outputs    []CrossoverOutputView `json:"step_outputs"`
}
type CrossoverInspection struct {
	Schema   int                 `json:"schema"`
	Status   string              `json:"status"`
	Receiver CrossoverParentView `json:"receiver"`
	Donor    CrossoverParentView `json:"donor"`
}

// crossoverInspectContract derives the actual operation set and typed ports
// without executing the plan. The existing crossoverLoad then independently
// enforces the exact native admission profile with the common allowlist.
func crossoverInspectContract(ctx context.Context, s al.Snapshot, raw []byte, pin, description string) (DraftContract, error) {
	var out DraftContract
	if ctx.Err() != nil {
		return out, al.Reject(al.Canceled)
	}
	if textdsl.IsBundle(raw) {
		return out, al.Reject(al.Invalid)
	}
	var f al.Formula
	var err error
	if textdsl.IsTextDocument(raw) {
		f, err = textdsl.Parse(raw)
	} else {
		if err = literalChainScalarJSON(string(raw)); err != nil {
			return out, err
		}
		f, err = al.Parse(raw)
	}
	if err != nil {
		return out, al.Reject(al.CodeOf(err))
	}
	if len(f.Steps) > crossoverSteps {
		return out, al.Reject(al.Limit)
	}
	if len(f.Steps) == 0 {
		return out, al.Reject(al.Invalid)
	}
	keys := map[string]bool{}
	for _, step := range f.Steps {
		if step.Control != nil || len(step.Depends) != 0 {
			return out, al.Reject(al.Denied)
		}
		spec, ok := s.Lookup(step.Use)
		if !ok || spec.Effect != al.Pure || len(spec.Capabilities) > 0 {
			return out, al.Reject(al.Denied)
		}
		keys[step.Use] = true
	}
	p, err := al.Compile(s, f)
	if err != nil {
		return out, al.Reject(al.CodeOf(err))
	}
	if err = p.RequirePure(); err != nil {
		return out, al.Reject(al.CodeOf(err))
	}
	if p.Hash() != pin {
		return out, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return out, al.Reject(al.Canceled)
	}
	return DraftContract{Description: description, Inputs: p.Inputs(), Outputs: p.Explain().Outputs, Allow: slices.Sorted(maps.Keys(keys))}, nil
}

// InspectStructuralCrossover provides graph topology and types, never literal
// values, oracle data, executions or mutations. The produced contracts contain
// exactly the union of operations actually used by both pure parents. A caller
// must review and explicitly accept this list before generating a request.
func InspectStructuralCrossover(ctx context.Context, s al.Snapshot, receiver []byte, receiverPin, receiverPlan string, donor []byte, donorPin, donorPlan string) (CrossoverInspection, error) {
	fail := func(c al.Code) (CrossoverInspection, error) { return CrossoverInspection{}, al.Reject(c) }
	if ctx == nil || !validDigest(receiverPin) || !validDigest(receiverPlan) || !validDigest(donorPin) || !validDigest(donorPlan) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(receiver) > MaxDraftBytes || len(donor) > MaxDraftBytes {
		return fail(al.Limit)
	}
	if chainDigest(receiver) != receiverPin || chainDigest(donor) != donorPin {
		return fail(al.Conflict)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	rc, e := crossoverInspectContract(ctx, s, receiver, receiverPlan, "reviewed receiver")
	if e != nil {
		return fail(al.CodeOf(e))
	}
	dc, e := crossoverInspectContract(ctx, s, donor, donorPlan, "reviewed donor")
	if e != nil {
		return fail(al.CodeOf(e))
	}
	allow := map[string]bool{}
	for _, k := range append(slices.Clone(rc.Allow), dc.Allow...) {
		allow[k] = true
	}
	rc.Allow = slices.Sorted(maps.Keys(allow))
	dc.Allow = slices.Clone(rc.Allow)
	r, e := crossoverLoad(ctx, s, receiver, rc, receiverPlan)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	d, e := crossoverLoad(ctx, s, donor, dc, donorPlan)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	project := func(g crossoverGraph, contract DraftContract, pin string) CrossoverParentView {
		v := CrossoverParentView{SHA256: pin, PlanSHA256: g.plan.Hash(), Contract: contract, Steps: []CrossoverStepView{}, Outputs: []CrossoverOutputView{}}
		for _, step := range g.f.Steps {
			deps := slices.Clone(g.deps[step.ID])
			slices.Sort(deps)
			deps = slices.Compact(deps)
			if deps == nil {
				deps = []string{}
			}
			v.Steps = append(v.Steps, CrossoverStepView{step.ID, step.Use, g.kinds["steps."+step.ID], deps})
		}
		for _, name := range slices.Sorted(maps.Keys(g.f.Outputs)) {
			root, ok := strings.CutPrefix(crossoverRef(g.f.Outputs[name]), "steps.")
			if !ok {
				continue
			}
			required := al.Ports{}
			for id := range crossoverClosure(g.deps, []string{root}) {
				for _, k := range g.inputs[id] {
					required[k] = g.kinds["inputs."+k]
				}
			}
			v.Outputs = append(v.Outputs, CrossoverOutputView{name, root, g.kinds["steps."+root], required})
		}
		return v
	}
	report := CrossoverInspection{1, "inspected_crossover", project(r, rc, receiverPin), project(d, dc, donorPin)}
	wire, e := json.Marshal(report)
	if e != nil {
		return fail(al.Failed)
	}
	if len(wire) > 256<<10 {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}
