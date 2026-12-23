package studio

import (
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const visualScalarMaxBytes = 8 << 10
const visualScalarMaxOffers = 128

type visualScalarSite struct {
	Kind al.Kind `json:"kind"`
	Span [2]int  `json:"span"`
}

func visualScalar(raw string, kind al.Kind) (any, bool) {
	if len(raw) == 0 || len(raw) > visualScalarMaxBytes || strings.TrimSpace(raw) != raw ||
		(kind != al.Int && kind != al.Bool && kind != al.String) {
		return nil, false
	}
	v, e := al.Decode([]byte(raw))
	if e != nil || !al.Matches(kind, v) {
		return nil, false
	}
	if n, ok := v.(int64); ok && strconv.FormatInt(n, 10) != raw {
		return nil, false
	}
	return v, true
}

func visualScalarOffers(raw string, span textdsl.BundleDeclaration, doc al.Formula, snapshot al.Snapshot) (map[string]map[string]visualScalarSite, error) {
	if span.Start < 0 || span.Start >= span.End || span.End >= len(raw) {
		return nil, al.Reject(al.Invalid)
	}
	ranges, e := textdsl.LetArgumentRanges([]byte(raw[span.Start:span.End]))
	if e != nil {
		return nil, e
	}
	offers := map[string]map[string]visualScalarSite{}
	count := 0
	for _, step := range doc.Steps {
		spec, ok := snapshot.Lookup(step.Use)
		if !ok || step.Control != nil || !stockAtomContract(snapshot, spec) {
			continue
		}
		for port, local := range ranges[step.ID] {
			kind := spec.Inputs[port]
			start, end := span.Start+local[0], span.Start+local[1]
			if _, ok := visualScalar(raw[start:end], kind); !ok {
				continue
			}
			count++
			if count > visualScalarMaxOffers {
				return nil, al.Reject(al.Limit)
			}
			if offers[step.ID] == nil {
				offers[step.ID] = map[string]visualScalarSite{}
			}
			offers[step.ID][port] = visualScalarSite{Kind: kind, Span: [2]int{start, end}}
		}
	}
	return offers, nil
}

func attachNamedScalarPorts(reply al.Inputs, b textdsl.Bundle, raw string, span textdsl.BundleDeclaration, base al.Compiler) {
	doc, ok := b.Definitions[span.Key]
	if !ok {
		return
	}
	offers, e := visualScalarOffers(raw, span, doc, base.Atoms)
	if e != nil || len(offers) == 0 {
		return
	}
	if _, e = visualLocalCallPlans(b, base); e != nil {
		return
	}
	reply["named_scalar_ports"] = offers
	if wire, e := json.Marshal(reply); e != nil || len(wire) > maxResponse {
		delete(reply, "named_scalar_ports")
	}
}

func (wb *local) visualEditNamedScalar(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if !definitionImportOrigin(r, fail) {
		return
	}
	raw, rok := m["formula"].(string)
	section, sok := m["section"].(string)
	step, tok := m["step"].(string)
	port, pok := m["port"].(string)
	literal, lok := m["literal"].(string)
	rawPin, bok := m["expected_bundle"].(string)
	entryPin, eok := m["expected_entry_plan"].(string)
	childPin, cok := m["expected_definition_plan"].(string)
	if len(m) != 9 || !rok || !sok || !tok || !pok || !lok || !bok || !eok || !cok ||
		!al.ValidOperationKey(section) || !authorID.MatchString(step) || !authorID.MatchString(port) ||
		!labSplitPin(rawPin) || !labSplitPin(entryPin) || !labSplitPin(childPin) {
		fail(400, al.Invalid)
		return
	}
	if len(raw) > maxFormula || len(literal) > visualScalarMaxBytes {
		fail(413, al.Limit)
		return
	}
	deny := func(code al.Code) { fail(422, code) }
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	if visualBundleIdentity(raw) != rawPin {
		deny(al.Conflict)
		return
	}
	b, e := textdsl.ParseBundle([]byte(raw))
	if e != nil || !definitionDraftBundleFits(b) {
		deny(al.Invalid)
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	root, e := b.Compile(base)
	if e != nil || root.RequirePure() != nil || root.Hash() != entryPin {
		deny(al.Conflict)
		return
	}
	prior, e := visualLocalCallPlans(b, base)
	selected := prior[section]
	if e != nil || selected == nil || selected.Hash() != childPin {
		deny(al.Conflict)
		return
	}
	doc := b.Definitions[section]
	var decl textdsl.BundleDeclaration
	for _, d := range b.Declarations {
		if d.Key == section {
			decl = d
			break
		}
	}
	offers, e := visualScalarOffers(raw, decl, doc, base.Atoms)
	site, ok := offers[step][port]
	if e != nil || !ok {
		deny(al.Denied)
		return
	}
	start, end := site.Span[0], site.Span[1]
	old, _ := visualScalar(raw[start:end], site.Kind)
	value, ok := visualScalar(literal, site.Kind)
	if !ok || reflect.DeepEqual(old, value) {
		deny(al.Invalid)
		return
	}
	if len(raw)-(end-start)+len(literal) > maxFormula {
		fail(413, al.Limit)
		return
	}
	proposal := raw[:start] + literal + raw[end:]
	next, e := textdsl.ParseBundle([]byte(proposal))
	if e != nil || !definitionDraftBundleFits(next) {
		deny(al.Invalid)
		return
	}
	// Check the independent compiled AST intent, not just scalar spelling.
	i := slices.IndexFunc(doc.Steps, func(s al.Step) bool { return s.ID == step })
	if i < 0 {
		deny(al.Invalid)
		return
	}
	doc.Steps = slices.Clone(doc.Steps)
	doc.Steps[i].With = maps.Clone(doc.Steps[i].With)
	doc.Steps[i].With[port] = al.Value(value)
	if !reflect.DeepEqual(doc, next.Definitions[section]) {
		deny(al.Invalid)
		return
	}
	newRoot, e := next.Compile(base)
	if e != nil || newRoot.RequirePure() != nil || !maps.Equal(root.Inputs(), newRoot.Inputs()) || !maps.Equal(root.Outputs(), newRoot.Outputs()) {
		deny(al.Conflict)
		return
	}
	after, e := visualLocalCallPlans(next, base)
	if e != nil || len(after) != len(prior) {
		deny(al.Conflict)
		return
	}
	for k, before := range prior {
		current := after[k]
		if current == nil || !maps.Equal(before.Inputs(), current.Inputs()) || !maps.Equal(before.Outputs(), current.Outputs()) {
			deny(al.Conflict)
			return
		}
	}
	if r.Context().Err() != nil {
		deny(al.Canceled)
		return
	}
	respondJSON(w, al.Inputs{"span": site.Span, "entry_plan_sha256": newRoot.Hash(), "hash": after[section].Hash()})
}
