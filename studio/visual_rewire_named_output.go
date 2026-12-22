package studio

import (
	"maps"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func namedOutputCarriers(graph graphView) map[string]al.Kind {
	result := map[string]al.Kind{}
	for name, kind := range graph.Inputs {
		if authorID.MatchString(name) {
			result["$inputs."+name] = kind
		}
	}
	for _, step := range graph.Steps {
		if authorID.MatchString(step.ID) && step.Control == "" && step.Effect == al.Pure {
			result["$steps."+step.ID] = step.Output
		}
	}
	return result
}

func namedOutputHasAlternative(source string, decl []textdsl.Declaration, graph graphView) bool {
	for _, d := range decl {
		if d.Keyword != "input" && d.Keyword != "let" && d.Keyword != "output" {
			return false
		}
	}
	carriers := namedOutputCarriers(graph)
	for _, d := range decl {
		if d.Keyword != "output" || d.Start < 0 || d.Start >= d.End || d.End > len(source) {
			continue
		}
		old, kind := graph.OutputRefs[d.Name], graph.Outputs[d.Name]
		if _, _, ok := directOutputSpan(source[d.Start:d.End], d.Name, old); !ok || kind == "" {
			continue
		}
		for ref, k := range carriers {
			if ref[1:] != old && k == kind {
				return true
			}
		}
	}
	return false
}

func (wb *local) visualRewireNamedOutput(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		fail(400, al.Invalid)
		return
	}
	if origin := r.Header.Values("Origin"); len(origin) != 1 || origin[0] != "http://"+r.Host {
		fail(403, al.Denied)
		return
	}
	source := m["formula"].(string)
	section, cok := m["section"].(string)
	rawPin, rok := m["expected_bundle"].(string)
	planPin, pok := m["expected_plan"].(string)
	output, ook := m["output"].(string)
	ref, fok := m["ref"].(string)
	if len(m) != 7 || !cok || !rok || !pok || !ook || !fok || !al.ValidOperationKey(section) ||
		!labSplitPin(rawPin) || !labSplitPin(planPin) || !authorID.MatchString(output) || !directOutputReference.MatchString(ref) {
		fail(400, al.Invalid)
		return
	}
	if len(source) > maxFormula {
		fail(413, al.Limit)
		return
	}
	if visualBundleIdentity(source) != rawPin {
		fail(422, al.Conflict)
		return
	}
	bundle, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		fail(422, al.CodeOf(e))
		return
	}
	var span textdsl.BundleDeclaration
	for _, d := range bundle.Declarations {
		if d.Key == section {
			span = d
			break
		}
	}
	if span.Start < 0 || span.Start >= span.End || span.End >= len(source) || source[span.End] != '}' {
		fail(422, al.Invalid)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	lib, plan, e := pureRewireBundlePlans(bundle, base, section)
	if e != nil {
		fail(422, al.CodeOf(e))
		return
	}
	if plan.Hash() != planPin {
		fail(422, al.Conflict)
		return
	}
	if !rewireLetsOnly(bundle.Definitions[section]) {
		fail(422, al.Denied)
		return
	}
	body := source[span.Start:span.End]
	decl, e := textdsl.Declarations([]byte(body))
	if e != nil {
		fail(422, al.CodeOf(e))
		return
	}
	graph, e := compiledGraph(plan, plan.Canonical())
	if e != nil {
		fail(422, al.CodeOf(e))
		return
	}
	current, kind := graph.OutputRefs[output], graph.Outputs[output]
	if kind == "" || current == ref[1:] || namedOutputCarriers(graph)[ref] != kind || !namedOutputHasAlternative(body, decl, graph) {
		fail(422, al.Invalid)
		return
	}
	for _, d := range decl {
		if d.Keyword != "output" || d.Name != output || d.Start < 0 || d.Start >= d.End || d.End > len(body) {
			continue
		}
		a, b, ok := directOutputSpan(body[d.Start:d.End], output, current)
		if !ok {
			break
		}
		at := span.Start + d.Start
		next := source[:at+a] + ref + source[at+b:]
		if len(next) > maxFormula {
			fail(413, al.Limit)
			return
		}
		changed, e := textdsl.ParseBundle([]byte(next))
		if e != nil {
			fail(422, al.CodeOf(e))
			return
		}
		newLib, updated, e := pureRewireBundlePlans(changed, base, section)
		if e != nil {
			fail(422, al.CodeOf(e))
			return
		}
		before, e := lib.Compile(bundle.Entry)
		if e != nil {
			fail(422, al.CodeOf(e))
			return
		}
		after, e := newLib.Compile(changed.Entry)
		if e != nil {
			fail(422, al.CodeOf(e))
			return
		}
		nextGraph, e := compiledGraph(updated, updated.Canonical())
		if e != nil {
			fail(422, al.CodeOf(e))
			return
		}
		want := maps.Clone(graph.OutputRefs)
		want[output] = ref[1:]
		if !samePlanPorts(plan, updated) || !samePlanPorts(before, after) || !maps.Equal(want, nextGraph.OutputRefs) {
			fail(422, al.Conflict)
			return
		}
		if r.Context().Err() != nil {
			fail(422, al.Canceled)
			return
		}
		respondJSON(w, al.Inputs{"formula": next, "hash": updated.Hash()})
		return
	}
	fail(422, al.Invalid)
}
