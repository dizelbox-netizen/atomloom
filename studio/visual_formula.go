package studio

import (
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type visualAtom struct {
	authorAtom
	Substitute bool `json:"substitute,omitempty"`
}

type visualStatement struct {
	LocalVersions  []string              `json:"local_versions,omitempty"`
	OutputRef      string                `json:"output_ref,omitempty"`
	TransformItems *visualTransformItems `json:"transform_items,omitempty"`
	Scan           *visualScanBindings   `json:"scan,omitempty"`
	Role           string                `json:"role"`
	Name           string                `json:"name"`
	Syntax         string                `json:"syntax"`
	Operation      string                `json:"operation,omitempty"`
	Args           map[string]string     `json:"args,omitempty"`
	After          []string              `json:"after,omitempty"`
	Sections       []string              `json:"sections,omitempty"`
}

func visualRole(keyword string) string {
	switch keyword {
	case "input", "output":
		return keyword
	default:
		return "step"
	}
}

func (wb *local) visualFormula(w http.ResponseWriter, m al.Inputs, action string) {
	if action == "visual_convert" {
		wb.visualConvert(w, m)
		return
	}
	if action == "visual_detach_m2_card" && len(m) == 1 {
		source := kirov.M2CardFormula()
		doc, e := textdsl.Parse([]byte(source))
		if e == nil {
			_, e = al.Compile(wb.snapshot, doc)
		}
		if e != nil {
			respondError(w, 422, e)
			return
		}
		respondJSON(w, al.Inputs{"formula": source})
		return
	}
	if action == "visual_detach_kirov" && len(m) == 1 {
		source := kirov.Formula()
		statements, e := textdsl.Declarations([]byte(source))
		if e != nil {
			respondError(w, 500, al.Reject(al.Failed))
			return
		}
		for i := len(statements) - 1; i >= 0; i-- {
			d := statements[i]
			if d.Name == "groups" && (d.Keyword == "output" || d.Keyword == "let") {
				source = source[:d.Start] + source[d.End:]
			}
		}
		source = strings.ReplaceAll(source, "# Необязательное предметное правило: предложить пары по адресам.\n", "")
		source = strings.ReplaceAll(source, "# Studio подставляет готовые карточки двух источников и прошлый реестр.\n# Studio показывает четыре подформулы чтения и разбора перед этой сверкой.", "# Самостоятельная сверка: принимает карточки, прошлый реестр и полигон.\n# Не обращается к сайтам и не записывает реестр.")
		doc, e := textdsl.Parse([]byte(source))
		if e == nil {
			_, e = al.Compile(wb.snapshot, doc)
		}
		if e != nil {
			respondError(w, 500, al.Reject(al.Failed))
			return
		}
		respondJSON(w, al.Inputs{"formula": source})
		return
	}
	source, ok := m["formula"].(string)
	if !ok || !isTextFormula(source) || len(source) > maxFormula {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}

	outerSource := source
	var sectionKeys []string
	section, hasSection := m["section"].(string)
	extra := 0
	if _, present := m["section"]; present {
		if !hasSection {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		extra = 1
	}
	compactNamed := false
	if v, present := m["compact_named"]; present {
		if enabled, ok := v.(bool); !ok || !enabled || action != "visual_describe" || !textdsl.IsBundle([]byte(source)) || m["profile"] != nil {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		compactNamed = true
		extra++
	}
	compactFlat := false
	if v, present := m["compact_flat"]; present {
		if enabled, ok := v.(bool); !ok || !enabled || action != "visual_describe" || textdsl.IsBundle([]byte(source)) || compactNamed || m["profile"] != nil || section != "" {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		compactFlat = true
		extra++
	}
	compiler := al.Compiler{Atoms: wb.snapshot}
	hasKirovProfile := false
	if tag, present := m["profile"]; present {
		if tag != "kirov-live" {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		hasKirovProfile = true
		extra++
		if _, e := kirov.InspectFormula(source); e != nil {
			respondSourceError(w, 422, e, source, "", "formula")
			return
		}
		var e error
		compiler, e = kirov.WorkflowEditorCompiler()
		if e != nil {
			respondError(w, 422, e)
			return
		}
	}
	baseCompiler := compiler
	var bundle textdsl.Bundle
	var entryPlan *al.Plan
	var span textdsl.BundleDeclaration
	if textdsl.IsBundle([]byte(source)) {
		var e error
		bundle, e = textdsl.ParseBundle([]byte(source))
		// Inspection of the live profile has already validated the entire
		// unchanged source above. Keep the independent full pass for edits
		// and for unprofiled bundles.
		if e == nil && !(hasKirovProfile && action == "visual_describe") {
			entryPlan, e = bundle.Compile(compiler)
		}
		if e != nil {
			respondSourceError(w, 422, e, source, "", "formula")
			return
		}
		compiler, e = bundle.Compiler(compiler)
		if e != nil {
			respondError(w, 422, e)
			return
		}
		sectionKeys = make([]string, 0, len(bundle.Declarations))
		found := false
		for _, d := range bundle.Declarations {
			sectionKeys = append(sectionKeys, d.Key)
			if d.Key == section {
				span = d
				found = true
			}
		}
		if !found {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		source = outerSource[span.Start:span.End]
	} else if hasSection && section != "" {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	reject := func(e error) { respondSourceError(w, 422, e, source, "", "formula") }
	doc, err := parseEditorFormula(source)
	if err != nil {
		reject(err)
		return
	}
	compile := func(f al.Formula) (*al.Plan, error) {
		if len(f.Steps) > maxSteps {
			return nil, al.Reject(al.Limit)
		}
		return compiler.Compile(f)
	}
	plan, err := compile(doc)
	if err != nil {
		reject(err)
		return
	}
	decl, err := textdsl.Declarations([]byte(source))
	if err != nil {
		reject(err)
		return
	}
	if action == "visual_describe" && len(m) == 2+extra {
		graph, err := compiledGraph(plan, plan.Canonical())
		if err != nil {
			reject(err)
			return
		}
		pureFlat := !hasKirovProfile && !textdsl.IsBundle([]byte(outerSource)) && plan.RequirePure() == nil
		if compactFlat && !pureFlat {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		scanNodes := map[string]al.Node{}
		if !hasKirovProfile {
			for _, n := range plan.Explain().Nodes {
				if n.Control != nil && n.Control.Op == "scan" {
					scanNodes[n.ID] = n
				}
			}
		}
		rows := make([]visualStatement, 0, len(decl))
		for _, d := range decl {
			row := visualStatement{Role: visualRole(d.Keyword), Name: d.Name, Syntax: source[d.Start:d.End]}
			if pureFlat && row.Role == "output" {
				ref := graph.OutputRefs[row.Name]
				if _, _, ok := directOutputSpan(row.Syntax, row.Name, ref); ok {
					row.OutputRef = "$" + ref
				}
			}
			if row.Role == "step" {
				for _, st := range doc.Steps {
					if st.ID != d.Name {
						continue
					}
					targets := []string{st.Use}
					if st.Control != nil {
						targets = append(targets, slices.Sorted(maps.Values(st.Control.Cases))...)
					}
					for _, target := range targets {
						if _, exists := bundle.Definitions[target]; exists && !slices.Contains(row.Sections, target) {
							row.Sections = append(row.Sections, target)
						}
					}
					if d.Keyword == "scan" {
						row.Scan = describeVisualScan(st, scanNodes[st.ID], doc.Inputs, row.Syntax)
						if row.Scan != nil {
							row.After = st.Depends
						}
					}
					if d.Keyword != "let" {
						break
					}
					row.Operation = st.Use
					row.After = st.Depends
					row.Args = map[string]string{}
					for port, expr := range st.With {
						raw, _ := json.Marshal(expr)
						var wire struct {
							Ref   string
							Value json.RawMessage
						}
						if json.Unmarshal(raw, &wire) != nil {
							reject(al.Reject(al.Failed))
							return
						}
						if wire.Ref != "" {
							row.Args[port] = "$" + wire.Ref
						} else {
							row.Args[port] = string(wire.Value)
						}
					}
					break
				}
			}
			rows = append(rows, row)
		}
		atoms := make([]visualAtom, 0)
		if compactNamed || compactFlat {
			seen := map[string]bool{}
			for _, row := range rows {
				if spec, ok := wb.snapshot.Lookup(row.Operation); ok && authorPure(spec) && !seen[row.Operation] && !slices.Contains(sectionKeys, row.Operation) {
					atoms = append(atoms, visualAtom{authorAtom{spec.Key(), spec.Inputs, spec.Output}, stockAtomContract(wb.snapshot, spec)})
					seen[row.Operation] = true
				}
			}
		} else {
			for _, s := range compiler.Atoms.Catalog() {
				if authorPure(s) || (hasKirovProfile && (s.Key() == "source.http_read_html@1.0.0" || s.Key() == "state.replace_bound_json@1.0.0" || s.Key() == "state.read_bound_json@1.0.0")) {
					atoms = append(atoms, visualAtom{authorAtom{s.Key(), s.Inputs, s.Output}, stockAtomContract(wb.snapshot, s)})
				}
			}
		}
		for _, key := range sectionKeys {
			if f, ok := bundle.Definitions[key]; ok {
				atoms = append(atoms, visualAtom{authorAtom: authorAtom{key, f.Inputs, al.Object}})
			}
		}
		reply := al.Inputs{"statements": rows, "atoms": atoms, "graph": graph, "sections": sectionKeys, "section": section, "hash": plan.Hash(), "rename_steps": pureFlat}
		if compactNamed {
			reply["compact_named"] = true
		}
		if compactFlat {
			reply["compact_flat"] = true
			reply["sections"] = []string{}
		}
		if !hasKirovProfile && section == "" && textdsl.IsBundle([]byte(outerSource)) &&
			slices.ContainsFunc(doc.Steps, isTransformStep) {
			if _, entry, e := pureRewireBundlePlans(bundle, baseCompiler, ""); e == nil && entry.Hash() == plan.Hash() {
				offers := false
				for i := range rows {
					if rows[i].Role == "step" {
						rows[i].TransformItems = transformItemsChoices(source, doc, entry, rows[i].Name)
						offers = offers || rows[i].TransformItems != nil
					}
				}
				if offers {
					reply["transform_source_sha256"] = visualBundleIdentity(outerSource)
					if body, e := json.Marshal(reply); e != nil || len(body) > maxResponse {
						delete(reply, "transform_source_sha256")
						for i := range rows {
							rows[i].TransformItems = nil
						}
					}
				}
			}
		}
		if !hasKirovProfile && len(sectionKeys) > 0 && slices.ContainsFunc(doc.Steps, isVisualIterate) {
			if _, selected, e := pureRewireBundlePlans(bundle, baseCompiler, section); e == nil && selected.Hash() == plan.Hash() {
				reply["iterate_source_sha256"] = visualBundleIdentity(outerSource)
				if body, e := json.Marshal(reply); e != nil || len(body) > maxResponse {
					delete(reply, "iterate_source_sha256")
				}
			}
		}
		if pureFlat && duplicateVisualProfile(decl, len(graph.Steps)) {
			reply["duplicate_steps"] = true
		}
		if eligibility, err := unusedVisualSteps(decl, graph); pureFlat && (err == nil || removeLast(err)) {
			if eligibility == nil {
				eligibility = []string{}
			}
			reply["remove_steps"] = eligibility
		}
		if !hasKirovProfile && section != "" && rewireLetsOnly(doc) {
			if _, selected, e := pureRewireBundlePlans(bundle, baseCompiler, section); e == nil && selected.Hash() == plan.Hash() {
				identity := visualBundleIdentity(outerSource)
				reply["rewire_bundle_sha256"] = identity
				if namedOutputHasAlternative(source, decl, graph) {
					for i := range rows {
						row := &rows[i]
						if row.Role != "output" {
							continue
						}
						ref := graph.OutputRefs[row.Name]
						if _, _, ok := directOutputSpan(row.Syntax, row.Name, ref); ok {
							row.OutputRef = "$" + ref
						}
					}
					reply["rewire_output_bundle_sha256"] = identity
					if raw, e := json.Marshal(reply); e != nil || len(raw) > maxResponse {
						delete(reply, "rewire_output_bundle_sha256")
						for i := range rows {
							rows[i].OutputRef = ""
						}
					}
				}
				offset, carriers, eligible := namedAtomInsertion(decl, graph)
				if _, layoutOK := namedAtomInsertionLayout(outerSource, span.Start+offset); eligible && layoutOK {
					reply["insert_bundle_sha256"] = identity
					reply["insert_carriers"] = carriers
					if len(carriers) > 0 && visualDefinitionUnused(bundle, section) {
						reply["unused_output_append_offset"] = span.Start + offset
					}
					if raw, e := json.Marshal(reply); e != nil || len(raw) > maxResponse {
						delete(reply, "insert_bundle_sha256")
						delete(reply, "insert_carriers")
						delete(reply, "unused_output_append_offset")
					}
				}
				if offset, eligible := unusedInputInsertAnchor(decl); eligible && visualDefinitionUnused(bundle, section) {
					if _, layoutOK := namedAtomInsertionLayout(outerSource, span.Start+offset); layoutOK {
						reply["unused_input_append_offset"] = span.Start + offset
						if raw, e := json.Marshal(reply); e != nil || len(raw) > maxResponse {
							delete(reply, "unused_input_append_offset")
						}
					}
				}
				if eligible, e := unusedVisualSteps(decl, graph); e == nil && len(eligible) > 0 {
					reply["remove_steps"] = eligible
					reply["remove_bundle_sha256"] = identity
					if body, e := json.Marshal(reply); e != nil || len(body) > maxResponse {
						delete(reply, "remove_steps")
						delete(reply, "remove_bundle_sha256")
					}
				}
				if duplicateVisualProfile(decl, len(graph.Steps)) {
					reply["duplicate_bundle_sha256"] = identity
				}
			}
		}
		if !hasKirovProfile && section != "" && entryPlan != nil &&
			definitionDraftBundleFits(bundle) && entryPlan.RequirePure() == nil && plan.RequirePure() == nil {
			reply["definition_draft"] = al.Inputs{
				"source_sha256": visualBundleIdentity(outerSource), "entry_plan_sha256": entryPlan.Hash(),
			}
			if body, e := json.Marshal(reply); e != nil || len(body) > maxResponse {
				delete(reply, "definition_draft")
			} else {
				attachNamedStepRename(reply, bundle, outerSource, span, baseCompiler)
				attachNamedScalarPorts(reply, bundle, outerSource, span, baseCompiler)
				attachUnusedDefinitionRemoval(reply, bundle, outerSource, section, baseCompiler)
				if _, eligible := reply["unused_definition_span"]; eligible {
					attachUnusedInputSpans(reply, outerSource, span)
					attachUncalledOutputSpans(reply, span, decl, plan.Outputs())
					attachUncalledOutputNameSpans(reply, outerSource, span)
				} else {
					attachCalledInputRename(reply, bundle, outerSource, section, baseCompiler)
				}
			}
		}
		if !hasKirovProfile && entryPlan != nil &&
			definitionDraftBundleFits(bundle) && entryPlan.RequirePure() == nil && plan.RequirePure() == nil {
			namedCalls := slices.ContainsFunc(rows, func(row visualStatement) bool {
				_, ok := bundle.Definitions[row.Operation]
				return ok
			})
			branchCalls := slices.ContainsFunc(graph.Steps, func(step stepView) bool {
				return step.Control == "if" || step.Control == "parallel"
			})
			_, canInsert := reply["insert_bundle_sha256"]
			canCreate := section == "" && len(bundle.Definitions) < 24
			wantCallDAG := visualPlanHasLocalEdges(plan)
			if namedCalls || branchCalls || canInsert || canCreate || wantCallDAG {
				if plans, e := visualLocalCallPlans(bundle, baseCompiler); e == nil {
					ordered := slices.Sorted(maps.Keys(plans))
					offers := false
					for i := range rows {
						for _, next := range ordered {
							if next != section && visualCanSwitchLocalCall(plans, rows[i].Operation, next) {
								rows[i].LocalVersions = append(rows[i].LocalVersions, next)
								offers = true
							}
						}
					}
					if offers {
						reply["switch_local_bundle_sha256"] = visualBundleIdentity(outerSource)
						if section != "" {
							reply["switch_local_entry_plan_sha256"] = entryPlan.Hash()
						}
						if body, e := json.Marshal(reply); e != nil || len(body) > maxResponse {
							delete(reply, "switch_local_bundle_sha256")
							delete(reply, "switch_local_entry_plan_sha256")
							for i := range rows {
								rows[i].LocalVersions = nil
							}
						}
					}
					if canCreate {
						reply["create_definition_bundle_sha256"] = visualBundleIdentity(outerSource)
						if body, e := json.Marshal(reply); e != nil || len(body) > maxResponse {
							delete(reply, "create_definition_bundle_sha256")
						}
					}
					if canInsert {
						attachVisualInsertLocalCalls(reply, bundle, section, entryPlan.Hash(), plans)
					}
					if branchCalls {
						attachVisualControlPortContracts(reply, plan, plans)
					}
					if wantCallDAG {
						attachVisualCallDAG(reply, outerSource, section, entryPlan.Hash(), plan, plans)
					}
				}
			}
		}
		respondJSON(w, reply)
		return
	}
	mode, mok := m["mode"].(string)
	role, rok := m["role"].(string)
	name, nok := m["name"].(string)
	statement, sok := m["statement"].(string)
	if action != "visual_edit" || len(m) != 6+extra || !mok || !rok || !nok || !sok ||
		(role != "step" && role != "input" && role != "output") ||
		(mode != "replace" && mode != "append" && mode != "remove") ||
		(mode == "append" && name != "") ||
		(mode != "append" && !authorID.MatchString(name)) ||
		(mode == "remove" && statement != "") || len(statement) > maxFormula {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	start, end := len(source), len(source)
	if mode != "append" {
		found := false
		for _, d := range decl {
			if visualRole(d.Keyword) == role && d.Name == name {
				start, end = d.Start, d.End
				found = true
				break
			}
		}
		if !found {
			reject(al.Reject(al.Invalid))
			return
		}
	}
	if mode == "append" {
		statement = "\n" + strings.TrimSpace(statement) + "\n"
	}
	next := source[:start] + statement + source[end:]
	if len(next) > maxFormula {
		reject(al.Reject(al.Limit))
		return
	}
	candidate, err := parseEditorFormula(next)
	if err != nil {
		respondSourceError(w, 422, err, next, "", "formula")
		return
	}
	nextDecl, err := textdsl.Declarations([]byte(next))
	if err != nil {
		reject(err)
		return
	}
	// Guard the operation's scope: exactly one declaration changes. Nothing
	// outside it can be reinterpreted by a comment, extra statement or delimiter.
	oldKey, newKey := name, name
	if mode != "remove" {
		keys := make([]string, 0, 1)
		for _, d := range nextDecl {
			if visualRole(d.Keyword) == role && d.Start >= start && d.End <= start+len(statement) {
				keys = append(keys, d.Name)
			}
		}
		if len(keys) != 1 || (mode == "replace" && keys[0] != name) {
			reject(al.Reject(al.Invalid))
			return
		}
		newKey = keys[0]
	}
	if mode == "append" {
		oldKey = ""
	}
	if mode == "remove" {
		newKey = ""
	}
	strip := func(f al.Formula, k string) al.Formula {
		if k == "" {
			return f
		}
		switch role {
		case "input":
			f.Inputs = maps.Clone(f.Inputs)
			delete(f.Inputs, k)
		case "output":
			f.Outputs = maps.Clone(f.Outputs)
			delete(f.Outputs, k)
		case "step":
			f.Steps = slices.DeleteFunc(slices.Clone(f.Steps), func(s al.Step) bool { return s.ID == k })
		}
		return f
	}
	delta := 0
	if mode == "append" {
		delta = 1
	}
	if mode == "remove" {
		delta = -1
	}
	if len(nextDecl) != len(decl)+delta || !reflect.DeepEqual(strip(doc, oldKey), strip(candidate, newKey)) {
		reject(al.Reject(al.Invalid))
		return
	}

	if sectionKeys != nil {
		next = outerSource[:span.Start] + next + outerSource[span.End:]
		if len(next) > maxFormula {
			reject(al.Reject(al.Limit))
			return
		}
		all, e := textdsl.ParseBundle([]byte(next))
		if e != nil {
			reject(e)
			return
		}
		if hasKirovProfile {
			if _, e = kirov.InspectFormula(next); e != nil {
				reject(e)
				return
			}
		}
		plan, e := all.Compile(baseCompiler)
		if e != nil {
			reject(e)
			return
		}
		respondJSON(w, al.Inputs{"formula": next, "hash": plan.Hash()})
		return
	}
	if hasKirovProfile {
		if _, e := kirov.InspectFormula(next); e != nil {
			reject(e)
			return
		}
	}
	nextPlan, err := compile(candidate)
	if err != nil {
		respondSourceError(w, 422, err, next, "", "formula")
		return
	}
	respondJSON(w, al.Inputs{"formula": next, "hash": nextPlan.Hash()})
}

// visualConvert only compiles against the normal pure catalog. It never uses
// the Kirov live profile, executes an atom, or installs a pack.
func (wb *local) visualConvert(w http.ResponseWriter, m al.Inputs) {
	source, ok := m["formula"].(string)
	if len(m) != 2 || !ok || isTextFormula(source) {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	if len(source) > maxFormula {
		respondError(w, 413, al.Reject(al.Limit))
		return
	}
	reject := func(e error) { respondSourceError(w, 422, e, source, "", "formula") }
	before, _, e := wb.compilePreviewDocument(source)
	if e != nil {
		reject(e)
		return
	}
	converted, e := textdsl.RenderDocumentJSON([]byte(source))
	if e != nil {
		reject(e)
		return
	}
	if len(converted) > maxFormula {
		reject(al.Reject(al.Limit))
		return
	}
	after, _, e := wb.compilePreviewDocument(string(converted))
	if e != nil {
		reject(e)
		return
	}
	if before.Hash() != after.Hash() {
		reject(al.Reject(al.Conflict))
		return
	}
	respondJSON(w, al.Inputs{"formula": string(converted), "plan_hash": after.Hash()})
}
