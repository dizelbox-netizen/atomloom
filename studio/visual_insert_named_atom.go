package studio

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type namedInsertCarrier struct {
	Ref  string  `json:"ref"`
	Kind al.Kind `json:"kind"`
}

func namedAtomInsertion(decl []textdsl.Declaration, graph graphView) (int, []namedInsertCarrier, bool) {
	if len(graph.Steps) >= maxSteps {
		return 0, nil, false
	}
	offset := -1
	carriers := []namedInsertCarrier{}
	for _, d := range decl {
		switch d.Keyword {
		case "output":
			if offset < 0 {
				offset = d.Start
			}
		case "input", "let":
			if offset >= 0 || !authorID.MatchString(d.Name) {
				return 0, nil, false
			}
			if d.Keyword == "input" {
				if kind := graph.Inputs[d.Name]; kind != "" {
					carriers = append(carriers, namedInsertCarrier{"inputs." + d.Name, kind})
				}
			} else {
				for _, step := range graph.Steps {
					if step.ID == d.Name && step.Control == "" && step.Effect == al.Pure && step.Output != "" {
						carriers = append(carriers, namedInsertCarrier{"steps." + d.Name, step.Output})
						break
					}
				}
			}
		default:
			return 0, nil, false
		}
	}
	return offset, carriers, offset >= 0
}

// Reuse the output line's local ending and whitespace, leaving all source
// bytes outside the insertion intact. Inline or unusual anchors stay read-only.
func namedAtomInsertionLayout(source string, at int) (string, bool) {
	if at < 1 || at >= len(source) {
		return "", false
	}
	newline := strings.LastIndexByte(source[:at], '\n')
	if newline < 0 {
		return "", false
	}
	indent := source[newline+1 : at]
	if strings.Trim(indent, " \t") != "" {
		return "", false
	}
	eol := "\n"
	if newline > 0 && source[newline-1] == '\r' {
		eol = "\r\n"
	}
	return eol + indent, true
}

func (wb *local) visualInsertNamedAtom(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origin := r.Header.Values("Origin"); len(origin) != 1 || origin[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	source, sok := m["formula"].(string)
	section, cok := m["section"].(string)
	rawPin, rok := m["expected_bundle"].(string)
	planPin, pok := m["expected_plan"].(string)
	id, iok := m["id"].(string)
	op, ook := m["operation"].(string)
	bindings, bok := m["bindings"].(al.Inputs)
	localCall := m["action"] == "visual_insert_local_call"
	entryPin, entryOK := m["expected_entry_plan"].(string)
	targetPin, targetOK := m["expected_target_plan"].(string)
	fields := 8
	if localCall {
		fields += 2
		if !entryOK || !targetOK || !labSplitPin(entryPin) || !labSplitPin(targetPin) {
			deny(400, al.Invalid)
			return
		}
	}
	if len(m) != fields || !sok || !cok || !rok || !pok || !iok || !ook || !bok || !al.ValidOperationKey(section) ||
		!al.ValidOperationKey(op) || !labSplitPin(rawPin) || !labSplitPin(planPin) || !authorID.MatchString(id) {
		deny(400, al.Invalid)
		return
	}
	if len(source) > maxFormula {
		deny(413, al.Limit)
		return
	}
	if visualBundleIdentity(source) != rawPin {
		deny(422, al.Conflict)
		return
	}
	bundle, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		deny(422, al.CodeOf(e))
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
		deny(422, al.Invalid)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	lib, plan, e := pureRewireBundlePlans(bundle, base, section)
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if plan.Hash() != planPin {
		deny(422, al.Conflict)
		return
	}
	var before *al.Plan
	if localCall {
		before, e = lib.Compile(bundle.Entry)
		if e != nil {
			deny(422, al.CodeOf(e))
			return
		}
		if before.Hash() != entryPin {
			deny(422, al.Conflict)
			return
		}
	}
	if !rewireLetsOnly(bundle.Definitions[section]) {
		deny(422, al.Denied)
		return
	}
	body := source[span.Start:span.End]
	decl, e := textdsl.Declarations([]byte(body))
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	graph, e := compiledGraph(plan, plan.Canonical())
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	offset, carriers, ok := namedAtomInsertion(decl, graph)
	if !ok || offset >= len(body) {
		deny(422, al.Denied)
		return
	}
	for _, statement := range decl {
		if statement.Keyword == "let" && statement.Name == id {
			deny(422, al.Conflict)
			return
		}
	}
	var targetInputs al.Ports
	if localCall {
		targetDoc, exists := bundle.Definitions[op]
		if !exists || visualInsertLocalCycle(bundle, section, op) {
			deny(422, al.Denied)
			return
		}
		target, e := lib.Compile(targetDoc)
		if e != nil {
			deny(422, al.CodeOf(e))
			return
		}
		if target.Hash() != targetPin {
			deny(422, al.Conflict)
			return
		}
		targetInputs = target.Inputs()
		if len(targetInputs) > 16 {
			deny(422, al.Limit)
			return
		}
	} else {
		spec, ok := wb.snapshot.Lookup(op)
		if !ok || !stockAtomContract(wb.snapshot, spec) {
			deny(422, al.Denied)
			return
		}
		targetInputs = spec.Inputs
	}
	if len(targetInputs) != len(bindings) {
		deny(422, al.Invalid)
		return
	}
	types := map[string]al.Kind{}
	for _, choice := range carriers {
		types[choice.Ref] = choice.Kind
	}
	args := []string{}
	for _, port := range slices.Sorted(maps.Keys(targetInputs)) {
		ref, ok := bindings[port].(string)
		if !ok || !authorID.MatchString(port) || types[ref] != targetInputs[port] {
			deny(422, al.Invalid)
			return
		}
		args = append(args, port+" = $"+ref)
	}
	at := span.Start + offset
	suffix, ok := namedAtomInsertionLayout(source, at)
	if !ok {
		deny(422, al.Denied)
		return
	}
	statement := fmt.Sprintf("let %s = %s(%s);%s", id, op, strings.Join(args, ", "), suffix)
	if len(source)+len(statement) > maxFormula {
		deny(413, al.Limit)
		return
	}
	result := source[:at] + statement + source[at:]
	changed, e := textdsl.ParseBundle([]byte(result))
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	nextLib, next, e := pureRewireBundlePlans(changed, base, section)
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if before == nil {
		before, e = lib.Compile(bundle.Entry)
		if e != nil {
			deny(422, al.CodeOf(e))
			return
		}
	}
	if localCall {
		target, e := nextLib.Compile(changed.Definitions[op])
		if e != nil {
			deny(422, al.CodeOf(e))
			return
		}
		if target.Hash() != targetPin {
			deny(422, al.Conflict)
			return
		}
	}
	after, e := nextLib.Compile(changed.Entry)
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if !samePlanPorts(plan, next) || !samePlanPorts(before, after) {
		deny(422, al.Conflict)
		return
	}
	if r.Context().Err() != nil {
		deny(422, al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"formula": result, "hash": next.Hash()})
}
