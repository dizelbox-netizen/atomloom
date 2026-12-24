package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const MaxCrossoverRequestBytes = 32 << 10
const crossoverSteps = 32

type CrossoverRequest struct {
	Schema           int               `json:"schema"`
	ReceiverPlan     string            `json:"receiver_plan"`
	DonorPlan        string            `json:"donor_plan"`
	ReceiverContract DraftContract     `json:"receiver_contract"`
	DonorContract    DraftContract     `json:"donor_contract"`
	Target           string            `json:"target"`
	DonorOutput      string            `json:"donor_output"`
	Bindings         map[string]string `json:"bindings"`
}

type CrossoverReport struct {
	Schema             int               `json:"schema"`
	Status             string            `json:"status"`
	ReceiverSHA256     string            `json:"receiver_sha256"`
	DonorSHA256        string            `json:"donor_sha256"`
	RequestSHA256      string            `json:"request_sha256"`
	ReceiverPlanSHA256 string            `json:"receiver_plan_sha256"`
	DonorPlanSHA256    string            `json:"donor_plan_sha256"`
	Target             string            `json:"target"`
	DonorOutput        string            `json:"donor_output"`
	Bindings           map[string]string `json:"bindings"`
	Imported           map[string]string `json:"imported"`
	Retained           []string          `json:"retained"`
	Removed            []string          `json:"removed"`
	ExcludedDonor      []string          `json:"excluded_donor"`
	FormulaSHA256      string            `json:"formula_sha256"`
	PlanSHA256         string            `json:"plan_sha256"`
	FormulaJSON        string            `json:"formula_json"`
}

func ParseCrossoverRequest(raw []byte) (CrossoverRequest, error) {
	var q CrossoverRequest
	fail := func(c al.Code) (CrossoverRequest, error) { return CrossoverRequest{}, al.Reject(c) }
	if len(raw) > MaxCrossoverRequestBytes {
		return fail(al.Limit)
	}
	if e := literalChainScalarJSON(string(raw)); e != nil {
		return fail(al.CodeOf(e))
	}
	v, e := al.Decode(raw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok || !experimentKeys(m, "schema", "receiver_plan", "donor_plan", "receiver_contract", "donor_contract", "target", "donor_output", "bindings") {
		return fail(al.Invalid)
	}
	schema, a := m["schema"].(int64)
	rp, b := m["receiver_plan"].(string)
	dp, c := m["donor_plan"].(string)
	target, d := m["target"].(string)
	output, f := m["donor_output"].(string)
	bindings, g := m["bindings"].(al.Inputs)
	if !a || schema != 1 || !b || !c || !d || !f || !g || !validDigest(rp) || !validDigest(dp) || !relationLabel.MatchString(target) || !relationLabel.MatchString(output) {
		return fail(al.Invalid)
	}
	if len(bindings) > 128 {
		return fail(al.Limit)
	}
	rc, e := DecodeDraftContract(m["receiver_contract"])
	if e != nil {
		return fail(al.CodeOf(e))
	}
	dc, e := DecodeDraftContract(m["donor_contract"])
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if !slices.Equal(slices.Sorted(slices.Values(rc.Allow)), slices.Sorted(slices.Values(dc.Allow))) {
		return fail(al.Invalid)
	}
	bind := map[string]string{}
	for k, v := range bindings {
		ref, ok := v.(string)
		scope, name, valid := strings.Cut(ref, ".")
		if !ok || !valid || !relationLabel.MatchString(k) || !relationLabel.MatchString(name) || (scope != "inputs" && scope != "steps") {
			return fail(al.Invalid)
		}
		bind[k] = ref
	}
	q = CrossoverRequest{1, rp, dp, rc, dc, target, output, bind}
	return q, nil
}

type crossoverGraph struct {
	f      al.Formula
	plan   *al.Plan
	gate   draftGate
	nodes  map[string]al.Step
	kinds  map[string]al.Kind
	deps   map[string][]string
	inputs map[string][]string
}

// Expr is already compiler-validated. Marshal its public wire form rather than
// inspecting private representation or treating literal objects as references.
func crossoverRef(expr al.Expr) string {
	raw, _ := json.Marshal(expr)
	v, _ := al.Decode(raw)
	m, _ := v.(al.Inputs)
	ref, _ := m["ref"].(string)
	return ref
}

func crossoverClosure(deps map[string][]string, roots []string) map[string]bool {
	seen := map[string]bool{}
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, d := range deps[id] {
			visit(d)
		}
	}
	for _, id := range roots {
		visit(id)
	}
	return seen
}
func crossoverRoots(outputs al.Args) []string {
	roots := []string{}
	for _, expr := range outputs {
		if id, ok := strings.CutPrefix(crossoverRef(expr), "steps."); ok {
			roots = append(roots, id)
		}
	}
	return roots
}
func crossoverIndex(f al.Formula) (map[string][]string, map[string][]string) {
	deps, ins := map[string][]string{}, map[string][]string{}
	for _, step := range f.Steps {
		for _, expr := range step.With {
			ref := crossoverRef(expr)
			if id, ok := strings.CutPrefix(ref, "steps."); ok {
				deps[step.ID] = append(deps[step.ID], id)
			}
			if id, ok := strings.CutPrefix(ref, "inputs."); ok {
				ins[step.ID] = append(ins[step.ID], id)
			}
		}
	}
	return deps, ins
}
func crossoverLoad(ctx context.Context, s al.Snapshot, raw []byte, contract DraftContract, pin string) (crossoverGraph, error) {
	var g crossoverGraph
	if ctx.Err() != nil {
		return g, al.Reject(al.Canceled)
	}
	if textdsl.IsBundle(raw) {
		return g, al.Reject(al.Invalid)
	}
	var f al.Formula
	var e error
	if textdsl.IsTextDocument(raw) {
		f, e = textdsl.Parse(raw)
	} else {
		if e = literalChainScalarJSON(string(raw)); e != nil {
			return g, e
		}
		f, e = al.Parse(raw)
	}
	if e != nil {
		return g, al.Reject(al.CodeOf(e))
	}
	if len(f.Steps) > crossoverSteps {
		return g, al.Reject(al.Limit)
	}
	if len(f.Steps) == 0 {
		return g, al.Reject(al.Invalid)
	}
	for _, step := range f.Steps {
		if step.Control != nil || len(step.Depends) != 0 {
			return g, al.Reject(al.Denied)
		}
	}
	gate, e := newDraftContractGate(ctx, s, contract)
	if e != nil {
		return g, e
	}
	p, e := gate.compileParsed(s, f)
	if e != nil {
		return g, e
	}
	if e = p.RequirePure(); e != nil {
		return g, e
	}
	if p.Hash() != pin {
		return g, al.Reject(al.Conflict)
	}
	// Canonical parent, not aliasing any caller-owned byte slice.
	f, e = al.Parse(p.Canonical())
	if e != nil {
		return g, e
	}
	deps, ins := crossoverIndex(f)
	if len(crossoverClosure(deps, crossoverRoots(f.Outputs))) != len(f.Steps) {
		return g, al.Reject(al.Invalid)
	}
	g = crossoverGraph{f: f, plan: p, gate: gate, nodes: map[string]al.Step{}, kinds: map[string]al.Kind{}, deps: deps, inputs: ins}
	for _, step := range f.Steps {
		g.nodes[step.ID] = step
		spec, _ := s.Lookup(step.Use)
		g.kinds["steps."+step.ID] = spec.Output
	}
	for key, kind := range f.Inputs {
		g.kinds["inputs."+key] = kind
	}
	return g, nil
}

// PrepareStructuralCrossover creates one unscored candidate from two pinned
// flat, pure plans. It never dispatches an atom or reads any oracle/holdout.
// Independent outputs are preserved; consumers of target deliberately change.
func PrepareStructuralCrossover(ctx context.Context, s al.Snapshot, receiver []byte, receiverPin string, donor []byte, donorPin string, request []byte, requestPin string) (CrossoverReport, error) {
	fail := func(c al.Code) (CrossoverReport, error) { return CrossoverReport{}, al.Reject(c) }
	if ctx == nil || !validDigest(receiverPin) || !validDigest(donorPin) || !validDigest(requestPin) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(receiver) > MaxDraftBytes || len(donor) > MaxDraftBytes || len(request) > MaxCrossoverRequestBytes {
		return fail(al.Limit)
	}
	if chainDigest(receiver) != receiverPin || chainDigest(donor) != donorPin || chainDigest(request) != requestPin {
		return fail(al.Conflict)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	q, e := ParseCrossoverRequest(request)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	r, e := crossoverLoad(ctx, s, receiver, q.ReceiverContract, q.ReceiverPlan)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	d, e := crossoverLoad(ctx, s, donor, q.DonorContract, q.DonorPlan)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	targetRef := "steps." + q.Target
	root, ok := strings.CutPrefix(crossoverRef(d.f.Outputs[q.DonorOutput]), "steps.")
	if _, exists := r.nodes[q.Target]; !exists || !ok || d.kinds["steps."+root] != r.kinds[targetRef] {
		return fail(al.Invalid)
	}
	closure := crossoverClosure(d.deps, []string{root})
	required := map[string]bool{}
	for id := range closure {
		for _, key := range d.inputs[id] {
			required[key] = true
		}
	}
	if len(q.Bindings) != len(required) {
		return fail(al.Invalid)
	}
	for key, ref := range q.Bindings {
		if !required[key] || r.kinds[ref] != d.kinds["inputs."+key] {
			return fail(al.Invalid)
		}
		if id, ok := strings.CutPrefix(ref, "steps."); ok && crossoverClosure(r.deps, []string{id})[q.Target] {
			return fail(al.Invalid)
		}
	}
	// Reserve all old receiver IDs, even those later pruned; root takes target ID.
	imported := map[string]string{root: q.Target}
	used := map[string]bool{}
	for id := range r.nodes {
		used[id] = true
	}
	next := 1
	for _, id := range slices.Sorted(maps.Keys(closure)) {
		if id == root {
			continue
		}
		for {
			name := fmt.Sprintf("cross_%d", next)
			next++
			if !used[name] {
				imported[id] = name
				used[name] = true
				break
			}
		}
	}
	f := al.New(r.f.Name, maps.Clone(r.f.Inputs))
	f.Outputs = maps.Clone(r.f.Outputs)
	for _, step := range r.f.Steps {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if step.ID != q.Target {
			f.Steps = append(f.Steps, step)
			continue
		}
		// Preserve receiver step order and donor authored order within the splice.
		for _, original := range d.f.Steps {
			if !closure[original.ID] {
				continue
			}
			args := al.Args{}
			for key, expr := range original.With {
				ref := crossoverRef(expr)
				if id, ok := strings.CutPrefix(ref, "steps."); ok {
					args[key] = al.Ref("steps." + imported[id])
				} else if id, ok := strings.CutPrefix(ref, "inputs."); ok {
					args[key] = al.Ref(q.Bindings[id])
				} else {
					args[key] = expr
				}
			}
			f.Add(imported[original.ID], original.Use, args)
		}
	}
	// No unrelated dead nodes existed at admission. Only old target ancestors
	// may become unreachable now; verify that invariant before pruning.
	dep, _ := crossoverIndex(f)
	alive := crossoverClosure(dep, crossoverRoots(f.Outputs))
	former := crossoverClosure(r.deps, []string{q.Target})
	kept := []al.Step{}
	retained, removed, excluded := []string{}, []string{q.Target}, []string{}
	for _, step := range f.Steps {
		if !alive[step.ID] {
			if !former[step.ID] || !rHasNode(r, step.ID) {
				return fail(al.Invalid)
			}
			removed = append(removed, step.ID)
			continue
		}
		kept = append(kept, step)
		if rHasNode(r, step.ID) && step.ID != q.Target {
			retained = append(retained, step.ID)
		}
	}
	for id := range d.nodes {
		if !closure[id] {
			excluded = append(excluded, id)
		}
	}
	slices.Sort(retained)
	slices.Sort(removed)
	slices.Sort(excluded)
	f.Steps = kept
	if len(f.Steps) > crossoverSteps {
		return fail(al.Limit)
	}
	child, e := r.gate.compileParsed(s, f)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if e = child.RequirePure(); e != nil {
		return fail(al.CodeOf(e))
	}
	if child.Hash() == r.plan.Hash() {
		return fail(al.Conflict)
	}
	doc := child.Canonical()
	if len(doc) > MaxDraftBytes || len(receiver)+len(donor)+len(request)+len(doc) > 1<<20 {
		return fail(al.Limit)
	}
	report := CrossoverReport{Schema: 1, Status: "unscored_crossover", ReceiverSHA256: receiverPin, DonorSHA256: donorPin, RequestSHA256: requestPin,
		ReceiverPlanSHA256: r.plan.Hash(), DonorPlanSHA256: d.plan.Hash(), Target: q.Target, DonorOutput: q.DonorOutput, Bindings: maps.Clone(q.Bindings), Imported: imported,
		Retained: retained, Removed: removed, ExcludedDonor: excluded, FormulaSHA256: chainDigest(doc), PlanSHA256: child.Hash(), FormulaJSON: string(doc)}
	wire, e := json.Marshal(report)
	if e != nil {
		return fail(al.Failed)
	}
	if len(wire) > 1<<20 {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}
func rHasNode(g crossoverGraph, id string) bool { _, ok := g.nodes[id]; return ok }
