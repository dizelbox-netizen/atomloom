package studio

import (
	"context"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const inspectProjectionLimit = 16

type inspectedProjection struct {
	Step      string  `json:"step"`
	Call      string  `json:"call"`
	Operation string  `json:"operation"`
	Plan      string  `json:"plan_sha256"`
	Output    string  `json:"output"`
	Kind      al.Kind `json:"kind"`
}

// Match only compiled, direct stock projections from a named local call.
// A string literal is disclosed only if it equals an existing declaration.
func inspectProjectedOutputs(ctx context.Context, p *al.Plan, portable string, atoms al.Snapshot) []inspectedProjection {
	if p.RequirePure() != nil || len(portable) > maxFormula {
		return nil
	}
	bundle, ok, err := textdsl.ParseBundleDocumentJSON([]byte(portable))
	if err != nil || !ok || !definitionDraftBundleFits(bundle) {
		return nil
	}
	compiler, err := bundle.Compiler(al.Compiler{Atoms: atoms})
	if err != nil {
		return nil
	}
	type arg struct {
		Ref   string          `json:"ref"`
		Value json.RawMessage `json:"value"`
	}
	var doc struct {
		Steps []struct {
			ID   string         `json:"id"`
			With map[string]arg `json:"with"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(p.Canonical(), &doc); err != nil {
		return nil
	}
	nodes := make(map[string]al.Node)
	for _, node := range p.Explain().Nodes {
		nodes[node.ID] = node
	}
	getters := map[string]al.Kind{
		"object.get_string@1.0.0":  al.String,
		"object.get_int64@1.0.0":   al.Int,
		"object.get_records@1.0.0": al.Records,
		"object.get_object@1.0.0":  al.Object,
	}
	children := make(map[string]*al.Plan)
	var out []inspectedProjection
	for _, step := range doc.Steps {
		if ctx.Err() != nil {
			return nil
		}
		node := nodes[step.ID]
		kind, hasGetter := getters[node.Atom.Key()]
		if !hasGetter || node.Control != nil || len(node.Plans) != 0 || node.Atom.Output != kind ||
			node.Atom.Effect != al.Pure || len(node.Atom.Capabilities) != 0 || len(step.With) != 2 {
			continue
		}
		object, field := step.With["object"], step.With["field"]
		call, direct := strings.CutPrefix(object.Ref, "steps.")
		var output string
		if !direct || !authorID.MatchString(call) || len(object.Value) != 0 || field.Ref != "" ||
			json.Unmarshal(field.Value, &output) != nil || !authorID.MatchString(output) {
			continue
		}
		target := nodes[call]
		spec, hasTarget := target.Targets["main"]
		planPin := target.Plans["main"]
		if target.Control != nil || !hasTarget || len(target.Plans) != 1 || planPin == "" ||
			target.Atom.Output != al.Object {
			continue
		}
		key := spec.Key()
		def, declared := bundle.Definitions[key]
		if !declared {
			continue
		}
		if _, declared := def.Outputs[output]; !declared {
			continue
		}
		child := children[key]
		if child == nil {
			if len(children) == inspectProjectionLimit {
				return nil
			}
			child, err = compiler.Compile(def)
			if err != nil || child.Hash() != planPin || child.RequirePure() != nil {
				return nil
			}
			children[key] = child
		}
		if child.Hash() != planPin || child.Outputs()[output] != kind {
			continue
		}
		if len(out) == inspectProjectionLimit {
			return nil
		}
		out = append(out, inspectedProjection{step.ID, call, key, planPin, output, kind})
	}
	if ctx.Err() != nil {
		return nil
	}
	return out
}

func attachInspectedProjections(reply al.Inputs, rows []inspectedProjection) {
	if len(rows) == 0 {
		return
	}
	reply["projected_outputs"] = rows
	if encoded, err := json.Marshal(reply); err != nil || len(encoded) > maxResponse {
		delete(reply, "projected_outputs")
	}
}
