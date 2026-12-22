package studio

import (
	"maps"
	"net/http"
	"regexp"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const outputRewireTrivia = `(?:[ \t\r\n]|#[^\n]*\n)*`

var directOutputDeclaration = regexp.MustCompile(`^output[ \t\r\n#]` + outputRewireTrivia +
	`([A-Za-z][A-Za-z0-9_-]{0,63})` + outputRewireTrivia + `=` + outputRewireTrivia +
	`(\$(?:inputs|steps)\.[A-Za-z][A-Za-z0-9_-]{0,63})` + outputRewireTrivia + `;$`)

var directOutputReference = regexp.MustCompile(`^\$(?:inputs|steps)\.[A-Za-z][A-Za-z0-9_-]{0,63}$`)

// directOutputSpan accepts only a compiler-recognized declaration whose value
// is one direct reference, preserving surrounding whitespace and comments.
func directOutputSpan(s, name, compiledRef string) (int, int, bool) {
	idx := directOutputDeclaration.FindStringSubmatchIndex(s)
	if idx == nil || s[idx[2]:idx[3]] != name || s[idx[4]+1:idx[5]] != compiledRef {
		return 0, 0, false
	}
	return idx[4], idx[5], true
}

func (wb *local) visualRewireOutput(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if source, ok := m["formula"].(string); ok && textdsl.IsBundle([]byte(source)) {
		wb.visualRewireNamedOutput(w, r, m)
		return
	}
	source, srcOK := m["formula"].(string)
	pin, pinOK := m["expected_plan"].(string)
	name, nameOK := m["output"].(string)
	ref, refOK := m["ref"].(string)
	if len(m) != 5 || !srcOK || !pinOK || !nameOK || !refOK || !authorID.MatchString(name) ||
		!labSplitPin(pin) || !directOutputReference.MatchString(ref) || !isTextFormula(source) || textdsl.IsBundle([]byte(source)) {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	if len(source) > maxFormula {
		respondError(w, 413, al.Reject(al.Limit))
		return
	}
	reject := func(e error) { respondError(w, 422, al.Reject(al.CodeOf(e))) }
	plan, _, err := wb.compilePreviewDocument(source)
	if err != nil {
		reject(err)
		return
	}
	if err = plan.RequirePure(); err != nil {
		reject(err)
		return
	}
	if plan.Hash() != pin {
		reject(al.Reject(al.Conflict))
		return
	}
	graph, err := compiledGraph(plan, plan.Canonical())
	if err != nil {
		reject(err)
		return
	}
	kind, current := graph.Outputs[name], graph.OutputRefs[name]
	if kind == "" || current == "" || current == ref[1:] {
		reject(al.Reject(al.Invalid))
		return
	}
	var candidateKind al.Kind
	if strings.HasPrefix(ref, "$inputs.") {
		candidateKind = graph.Inputs[ref[8:]]
	} else {
		for _, step := range graph.Steps {
			if step.ID == ref[7:] {
				candidateKind = step.Output
				break
			}
		}
	}
	if candidateKind != kind {
		reject(al.Reject(al.Invalid))
		return
	}
	declarations, err := textdsl.Declarations([]byte(source))
	if err != nil {
		reject(err)
		return
	}
	for _, declaration := range declarations {
		if declaration.Keyword != "output" || declaration.Name != name {
			continue
		}
		start, end, ok := directOutputSpan(source[declaration.Start:declaration.End], name, current)
		if !ok {
			break
		}
		next := source[:declaration.Start+start] + ref + source[declaration.Start+end:]
		if len(next) > maxFormula {
			reject(al.Reject(al.Limit))
			return
		}
		updated, _, err := wb.compilePreviewDocument(next)
		if err != nil {
			reject(err)
			return
		}
		if err = updated.RequirePure(); err != nil {
			reject(err)
			return
		}
		if !maps.Equal(plan.Inputs(), updated.Inputs()) || !maps.Equal(plan.Outputs(), updated.Outputs()) {
			reject(al.Reject(al.Invalid))
			return
		}
		nextGraph, err := compiledGraph(updated, updated.Canonical())
		if err != nil {
			reject(err)
			return
		}
		wantRefs := maps.Clone(graph.OutputRefs)
		wantRefs[name] = ref[1:]
		if !maps.Equal(wantRefs, nextGraph.OutputRefs) {
			reject(al.Reject(al.Invalid))
			return
		}
		respondJSON(w, al.Inputs{"formula": next, "hash": updated.Hash()})
		return
	}
	reject(al.Reject(al.Invalid))
}
