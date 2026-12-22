package studio

import (
	"maps"
	"net/http"
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func isVisualIterate(s al.Step) bool { return s.Control != nil && s.Control.Op == "iterate" }

func (wb *local) visualSetIterateLimit(w http.ResponseWriter, r *http.Request, m al.Inputs) {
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
	limit, limitOK := m["limit"].(int64)
	section := ""
	count := 6
	if v, ok := m["section"]; ok {
		count++
		if section, ok = v.(string); !ok || !al.ValidOperationKey(section) {
			deny(http.StatusBadRequest, al.Invalid)
			return
		}
	}
	if len(m) != count || m["action"] != "visual_set_iterate_limit" || !sourceOK || !sourcePinOK ||
		!planPinOK || !stepOK || !limitOK || !labSplitPin(sourcePin) || !labSplitPin(planPin) ||
		!authorID.MatchString(step) || limit < 1 || limit > al.MaxIterations {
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
	_, plan, err := pureRewireBundlePlans(bundle, base, section)
	if err != nil {
		reject(err)
		return
	}
	if plan.Hash() != planPin {
		reject(al.Reject(al.Conflict))
		return
	}
	i := slices.IndexFunc(bundle.Declarations, func(d textdsl.BundleDeclaration) bool { return d.Key == section })
	if i < 0 {
		reject(al.Reject(al.Invalid))
		return
	}
	span := bundle.Declarations[i]
	doc := bundle.Entry
	if section != "" {
		doc = bundle.Definitions[section]
	}
	j := slices.IndexFunc(doc.Steps, func(s al.Step) bool { return s.ID == step && isVisualIterate(s) })
	if j < 0 {
		reject(al.Reject(al.Invalid))
		return
	}
	next, err := textdsl.RewriteIterateLimit([]byte(source[span.Start:span.End]), step, doc.Steps[j].Control.Iterations, int(limit))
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
	// Prove exact AST equality except for this count in this one section.
	doc.Steps = slices.Clone(doc.Steps)
	changed := *doc.Steps[j].Control
	changed.Iterations = int(limit)
	doc.Steps[j].Control = &changed
	if section == "" {
		bundle.Entry = doc
	} else {
		bundle.Definitions = maps.Clone(bundle.Definitions)
		bundle.Definitions[section] = doc
	}
	if !reflect.DeepEqual(bundle.Entry, candidate.Entry) || !reflect.DeepEqual(bundle.Definitions, candidate.Definitions) {
		reject(al.Reject(al.Invalid))
		return
	}
	_, updated, err := pureRewireBundlePlans(candidate, base, section)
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
