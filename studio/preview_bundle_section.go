package studio

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const portableInspectDepth = 8
const portableInspectBytes = 128 << 10

type portableInspectEdge struct {
	Step      string `json:"step"`
	Role      string `json:"role"`
	Operation string `json:"operation"`
}

func portableChildEdges(plan *al.Plan) []portableInspectEdge {
	out := []portableInspectEdge{}
	for _, n := range plan.Explain().Nodes {
		for _, role := range slices.Sorted(maps.Keys(n.Plans)) {
			label := role
			if n.Control == nil {
				label = "call"
			}
			if target, ok := n.Targets[role]; ok {
				out = append(out, portableInspectEdge{n.ID, label, target.Key()})
			}
		}
	}
	return out
}

func (wb *local) inspectPortableBundleSection(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { definitionImportError(w, status, code) }
	if !definitionImportOrigin(r, deny) {
		return
	}
	reject := func(code al.Code) { deny(422, code) }
	source, a := m["formula"].(string)
	rawPin, b := m["expected_source"].(string)
	entryPin, c := m["expected_entry"].(string)
	path, d := m["path"].([]any)
	expressionOnly := m["action"] == "inspect_portable_bundle_step_expression"
	stepID, hasStepID := m["step"].(string)
	sectionPin, hasSectionPin := m["expected_section"].(string)
	validFields := (!expressionOnly && m["action"] == "inspect_portable_bundle_section" && len(m) == 5) ||
		(expressionOnly && len(m) == 7 && hasStepID && authorID.MatchString(stepID) &&
			hasSectionPin && labSplitPin(sectionPin))
	if !validFields || !a || !b || !c || !d ||
		!labSplitPin(rawPin) || !labSplitPin(entryPin) || len(path) == 0 {
		deny(400, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(path) > portableInspectDepth {
		deny(413, al.Limit)
		return
	}
	targets := make([]portableInspectEdge, len(path))
	for i, value := range path {
		item, ok := value.(al.Inputs)
		step, hasStep := item["step"].(string)
		role, hasRole := item["role"].(string)
		op, hasOp := item["operation"].(string)
		if !ok || len(item) != 3 || !hasStep || !hasRole || !hasOp || !authorID.MatchString(step) ||
			!authorID.MatchString(role) || !al.ValidOperationKey(op) {
			deny(400, al.Invalid)
			return
		}
		targets[i] = portableInspectEdge{step, role, op}
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		reject(al.Canceled)
		return
	}
	if visualBundleIdentity(source) != rawPin {
		reject(al.Conflict)
		return
	}
	bundle, bundled, err := textdsl.ParseBundleDocumentJSON([]byte(source))
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	if !bundled {
		reject(al.Invalid)
		return
	}
	if !definitionDraftBundleFits(bundle) {
		reject(al.Limit)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	plan, err := bundle.Compile(base)
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	if plan.Hash() != entryPin {
		reject(al.Conflict)
		return
	}
	if plan.RequirePure() != nil {
		reject(al.Denied)
		return
	}
	compiler, err := bundle.Compiler(base)
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			reject(al.Canceled)
			return
		}
		want := ""
		for _, n := range plan.Explain().Nodes {
			if n.ID != target.Step {
				continue
			}
			role := target.Role
			if n.Control == nil {
				if role != "call" {
					break
				}
				role = "main"
			}
			if spec, ok := n.Targets[role]; ok && spec.Key() == target.Operation {
				want = n.Plans[role]
			}
			break
		}
		def, exists := bundle.Definitions[target.Operation]
		if want == "" || !exists {
			reject(al.Conflict)
			return
		}
		child, err := compiler.Compile(def)
		if err != nil {
			reject(al.CodeOf(err))
			return
		}
		if child.Hash() != want {
			reject(al.Conflict)
			return
		}
		if child.RequirePure() != nil {
			reject(al.Denied)
			return
		}
		plan = child
	}
	graph, err := compiledGraph(plan, plan.Canonical())
	if err != nil {
		reject(al.CodeOf(err))
		return
	}
	// The ordinary graph endpoint remains metadata-only. Only this explicit,
	// pin-bound user-selected step may expose its canonical source expressions,
	// never current formula inputs or runtime values.
	if expressionOnly {
		if plan.Hash() != sectionPin {
			reject(al.Conflict)
			return
		}
		expressions, err := portableStepExpressions(plan.Canonical(), graph, stepID)
		if err != nil {
			reject(al.CodeOf(err))
			return
		}
		wire, err := json.Marshal(al.Inputs{"source_sha256": rawPin, "entry_plan_sha256": entryPin,
			"section": targets[len(targets)-1].Operation, "section_plan_sha256": sectionPin,
			"step": stepID, "arguments": expressions})
		if err != nil || len(wire) > portableInspectBytes {
			reject(al.Limit)
			return
		}
		if ctx.Err() != nil {
			reject(al.Canceled)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(wire)
		return
	}
	children := []portableInspectEdge{}
	if len(path) < portableInspectDepth {
		children = portableChildEdges(plan)
	}
	reply := al.Inputs{"source_sha256": rawPin, "entry_plan_sha256": entryPin,
		"section": targets[len(targets)-1].Operation, "section_plan_sha256": plan.Hash(),
		"graph": graph, "children": children, "depth_limit_reached": len(path) == portableInspectDepth}
	wire, err := json.Marshal(reply)
	if err != nil || len(wire) > portableInspectBytes {
		reject(al.Limit)
		return
	}
	if ctx.Err() != nil {
		reject(al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(wire)
}

// portableStepExpressions returns only ports present in the pinned compiled
// graph, preserving exact JSON numeric tokens as text. The requested step
// must resolve uniquely. Control-supplied values have no authored binding and
// are not invented.
func portableStepExpressions(canonical []byte, graph graphView, id string) (al.Inputs, error) {
	type argument struct {
		Ref   string          `json:"ref"`
		Value json.RawMessage `json:"value"`
	}
	var layout struct {
		Steps []struct {
			ID   string              `json:"id"`
			With map[string]argument `json:"with"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(canonical, &layout); err != nil {
		return nil, al.Reject(al.Invalid)
	}
	found := false
	ports := al.Inputs{}
	for _, step := range layout.Steps {
		if step.ID != id {
			continue
		}
		if found {
			return nil, al.Reject(al.Invalid)
		}
		found = true
		bindings := graph.PortBindings[id]
		for _, binding := range bindings {
			a, ok := step.With[binding.Port]
			if !ok || (a.Ref == "") == (len(a.Value) == 0) || a.Ref != binding.Ref {
				return nil, al.Reject(al.Invalid)
			}
			expression := string(a.Value)
			if a.Ref != "" {
				expression = "$" + a.Ref
			}
			if len(expression) > 4<<10 {
				return nil, al.Reject(al.Limit)
			}
			ports[binding.Port] = al.Inputs{"kind": binding.Kind, "expression": expression}
		}
		if len(ports) != len(bindings) {
			return nil, al.Reject(al.Invalid)
		}
	}
	if !found {
		return nil, al.Reject(al.Conflict)
	}
	return ports, nil
}
