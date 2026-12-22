package studio

import (
	"maps"
	"net/http"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type inventoryTarget struct {
	Catalog        bool      `json:"catalog,omitempty"`
	Role           string    `json:"role"`
	Operation      string    `json:"operation"`
	Implementation string    `json:"implementation"`
	Inputs         al.Ports  `json:"inputs"`
	Output         al.Kind   `json:"output"`
	Effect         al.Effect `json:"effect"`
}
type inventoryStep struct {
	ID      string            `json:"id"`
	Control string            `json:"control,omitempty"`
	Inputs  al.Ports          `json:"inputs"`
	Output  al.Kind           `json:"output"`
	Targets []inventoryTarget `json:"targets"`
}
type inventorySection struct {
	Key       string          `json:"key"`
	Reachable bool            `json:"reachable"`
	Inputs    al.Ports        `json:"inputs"`
	Outputs   al.Ports        `json:"outputs"`
	Steps     []inventoryStep `json:"steps"`
}

func (wb *local) visualInventory(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		respondError(w, 403, al.Reject(al.Denied))
		return
	}
	source, ok := m["formula"].(string)
	profile, hasProfile := m["profile"]
	if !ok || !isTextFormula(source) || (hasProfile && (profile != "kirov-live" || len(m) != 3)) || (!hasProfile && len(m) != 2) {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	if len(source) > maxFormula {
		respondError(w, 413, al.Reject(al.Limit))
		return
	}
	sections, err := inspectVisualInventory(source, wb.snapshot, hasProfile)
	if err != nil {
		respondError(w, 422, al.Reject(al.CodeOf(err)))
		return
	}
	respondJSON(w, al.Inputs{"schema": int64(1), "sections": sections})
}

func inspectVisualInventory(source string, atoms al.Snapshot, profile bool) ([]inventorySection, error) {
	compiler := al.Compiler{Atoms: atoms}
	var plan *al.Plan
	if profile {
		var err error
		_, err = kirov.InspectFormula(source)
		if err != nil {
			return nil, err
		}
		compiler, err = kirov.WorkflowEditorCompiler()
		if err != nil {
			return nil, err
		}
	}
	raw := []byte(source)
	if !textdsl.IsBundle(raw) {
		if plan == nil {
			f, e := textdsl.Parse(raw)
			if e != nil {
				return nil, e
			}
			plan, e = compiler.Compile(f)
			if e != nil {
				return nil, e
			}
		}
		section := makeInventorySection("", plan, nil, atoms)
		section.Reachable = true
		return []inventorySection{section}, nil
	}
	bundle, e := textdsl.ParseBundle(raw)
	if e != nil {
		return nil, e
	}
	compiler, e = bundle.Compiler(compiler)
	if e != nil {
		return nil, e
	}
	if plan == nil {
		plan, e = compiler.Compile(bundle.Entry)
		if e != nil {
			return nil, e
		}
	}
	out := []inventorySection{makeInventorySection("", plan, bundle.Definitions, atoms)}
	offsets := map[string]int{"": 0}
	for _, decl := range bundle.Declarations {
		if decl.Key == "" {
			continue
		}
		p, e := compiler.Compile(bundle.Definitions[decl.Key])
		if e != nil {
			return nil, e
		}
		offsets[decl.Key] = len(out)
		out = append(out, makeInventorySection(decl.Key, p, bundle.Definitions, atoms))
	}
	// Mark possible reachability, not an execution trace. Local definitions
	// are represented once; callers retain all named roles independently.
	ready := []int{0}
	out[0].Reachable = true
	for len(ready) != 0 {
		i := ready[len(ready)-1]
		ready = ready[:len(ready)-1]
		for _, step := range out[i].Steps {
			for _, t := range step.Targets {
				if t.Implementation != "formula" {
					continue
				}
				j := offsets[t.Operation]
				if !out[j].Reachable {
					out[j].Reachable = true
					ready = append(ready, j)
				}
			}
		}
	}
	return out, nil
}

func makeInventorySection(key string, plan *al.Plan, definitions map[string]al.Formula, catalog al.Snapshot) inventorySection {
	view := plan.Explain()
	section := inventorySection{Key: key, Inputs: plan.Inputs(), Outputs: view.Outputs, Steps: make([]inventoryStep, 0, len(view.Nodes))}
	for _, node := range view.Nodes {
		step := inventoryStep{ID: node.ID, Inputs: node.Atom.Inputs, Output: node.Atom.Output, Targets: make([]inventoryTarget, 0, len(node.Targets))}
		if node.Control != nil {
			step.Control = node.Control.Op
		}
		add := func(role string, spec al.Spec) {
			impl := "native"
			if _, local := definitions[spec.Key()]; local {
				impl = "formula"
			} else if studioOperationInfo[spec.Key()].domain {
				impl = "domain"
			}
			eligible := impl == "native" && stockAtomContract(catalog, spec)
			step.Targets = append(step.Targets, inventoryTarget{Catalog: eligible, Role: role, Operation: spec.Key(), Implementation: impl, Inputs: spec.Inputs, Output: spec.Output, Effect: spec.Effect})
		}
		if main, ok := node.Targets["main"]; ok {
			add("main", main)
		}
		for _, role := range slices.Sorted(maps.Keys(node.Targets)) {
			if role != "main" {
				add(role, node.Targets[role])
			}
		}
		section.Steps = append(section.Steps, step)
	}
	return section
}
