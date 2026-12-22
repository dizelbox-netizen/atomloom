package studio

import (
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

type visualTransformItems struct {
	Current string   `json:"current"`
	Refs    []string `json:"refs"`
}

func isTransformStep(s al.Step) bool { return s.Control != nil && s.Control.Op == "transform" }

func transformItemsChoices(body string, doc al.Formula, p *al.Plan, step string) *visualTransformItems {
	i := slices.IndexFunc(doc.Steps, func(s al.Step) bool { return s.ID == step && isTransformStep(s) })
	if i < 0 {
		return nil
	}
	st := doc.Steps[i]
	raw, err := json.Marshal(st.With["items"])
	var expr struct{ Ref string }
	if err != nil || json.Unmarshal(raw, &expr) != nil || !directOutputReference.MatchString("$"+expr.Ref) {
		return nil
	}
	refs := make([]string, 0)
	for name, kind := range p.Inputs() {
		if ref := "inputs." + name; kind == al.Records && ref != expr.Ref {
			refs = append(refs, ref)
		}
	}
	nodes := map[string]al.Node{}
	for _, n := range p.Explain().Nodes {
		nodes[n.ID] = n
	}
	// Exclude even an earlier textual declaration that transitively consumes
	// the selected step through a reference or explicit after dependency.
	unsafe := map[string]bool{step: true}
	var dependent func(string) bool
	dependent = func(id string) bool {
		if result, seen := unsafe[id]; seen {
			return result
		}
		result := slices.ContainsFunc(nodes[id].Dependencies, dependent)
		unsafe[id] = result
		return result
	}
	for _, previous := range doc.Steps[:i] {
		if ref := "steps." + previous.ID; nodes[previous.ID].Atom.Output == al.Records && ref != expr.Ref && !dependent(previous.ID) {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	slices.Sort(refs)
	// Also prove that the original direct token is present in this statement.
	// A successful parser-span splice does not run or compile a candidate.
	if _, err := textdsl.RewireTransformItemsReference([]byte(body), step, "$"+expr.Ref, "$"+refs[0]); err != nil {
		return nil
	}
	return &visualTransformItems{Current: expr.Ref, Refs: refs}
}

func (wb *local) visualRewireTransformItems(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && origins[0] != "http://"+r.Host {
		deny(http.StatusForbidden, al.Denied)
		return
	}
	source, sourceOK := m["formula"].(string)
	sourcePin, sourcePinOK := m["expected_source"].(string)
	planPin, planPinOK := m["expected_plan"].(string)
	step, stepOK := m["step"].(string)
	ref, refOK := m["ref"].(string)
	if len(m) != 6 || m["action"] != "visual_rewire_transform_items" ||
		!sourceOK || !sourcePinOK || !planPinOK || !stepOK || !refOK ||
		!labSplitPin(sourcePin) || !labSplitPin(planPin) || !authorID.MatchString(step) ||
		!directOutputReference.MatchString("$"+ref) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if len(source) > maxFormula {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	if !textdsl.IsBundle([]byte(source)) || !isTextFormula(source) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	reject := func(e error) { deny(http.StatusUnprocessableEntity, al.CodeOf(e)) }
	if visualBundleIdentity(source) != sourcePin {
		reject(al.Reject(al.Conflict))
		return
	}
	base := al.Compiler{Atoms: wb.snapshot}
	bundle, err := textdsl.ParseBundle([]byte(source))
	if err != nil {
		reject(err)
		return
	}
	_, plan, err := pureRewireBundlePlans(bundle, base, "")
	if err != nil {
		reject(err)
		return
	}
	if plan.Hash() != planPin {
		reject(al.Reject(al.Conflict))
		return
	}
	i := slices.IndexFunc(bundle.Declarations, func(d textdsl.BundleDeclaration) bool { return d.Key == "" })
	if i < 0 {
		reject(al.Reject(al.Invalid))
		return
	}
	span := bundle.Declarations[i]
	body := source[span.Start:span.End]
	offer := transformItemsChoices(body, bundle.Entry, plan, step)
	if offer == nil || !slices.Contains(offer.Refs, ref) {
		reject(al.Reject(al.Invalid))
		return
	}
	next, err := textdsl.RewireTransformItemsReference([]byte(body), step, "$"+offer.Current, "$"+ref)
	if err != nil {
		reject(err)
		return
	}
	finished := source[:span.Start] + string(next) + source[span.End:]
	if len(finished) > maxFormula {
		reject(al.Reject(al.Limit))
		return
	}
	candidate, err := textdsl.ParseBundle([]byte(finished))
	if err != nil {
		reject(err)
		return
	}
	j := slices.IndexFunc(bundle.Entry.Steps, func(s al.Step) bool { return s.ID == step })
	bundle.Entry.Steps[j].With = maps.Clone(bundle.Entry.Steps[j].With)
	bundle.Entry.Steps[j].With["items"] = al.Ref(ref)
	if !reflect.DeepEqual(bundle.Entry, candidate.Entry) || !reflect.DeepEqual(bundle.Definitions, candidate.Definitions) {
		reject(al.Reject(al.Invalid))
		return
	}
	_, updated, err := pureRewireBundlePlans(candidate, base, "")
	if err != nil {
		reject(err)
		return
	}
	if !maps.Equal(plan.Inputs(), updated.Inputs()) || !maps.Equal(plan.Outputs(), updated.Outputs()) {
		reject(al.Reject(al.Invalid))
		return
	}
	respondJSON(w, al.Inputs{"formula": finished, "hash": updated.Hash()})
}
