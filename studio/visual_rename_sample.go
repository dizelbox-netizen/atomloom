package studio

import (
	"encoding/json"
	"net/http"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) visualRenameSampleKey(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, e error) { respondError(w, status, al.Reject(al.CodeOf(e))) }
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		fail(403, al.Reject(al.Denied))
		return
	}
	source, srcOK := m["formula"].(string)
	sample, sampleOK := m["sample"].(string)
	pin, pinOK := m["expected_plan"].(string)
	old, oldOK := m["old"].(string)
	next, nextOK := m["new"].(string)
	if len(m) != 6 || !srcOK || !sampleOK || !pinOK || !oldOK || !nextOK || !labSplitPin(pin) ||
		old == next || !authorID.MatchString(old) || !authorID.MatchString(next) || !isTextFormula(source) || textdsl.IsBundle([]byte(source)) {
		fail(400, al.Reject(al.Invalid))
		return
	}
	if len(source) > maxFormula || len(sample) > maxInputs {
		fail(413, al.Reject(al.Limit))
		return
	}
	p, e := wb.compileVisualFlat([]byte(source))
	if e != nil {
		fail(422, e)
		return
	}
	if p.Hash() != pin {
		fail(422, al.Reject(al.Conflict))
		return
	}
	ports := p.Inputs()
	if _, exists := ports[old]; exists {
		fail(422, al.Reject(al.Conflict))
		return
	}
	if _, exists := ports[next]; !exists {
		fail(422, al.Reject(al.Conflict))
		return
	}
	raw := []byte(sample)
	v, e := al.Decode(raw)
	if e != nil {
		fail(422, e)
		return
	}
	bindings, ok := v.(al.Inputs)
	if !ok {
		fail(422, al.Reject(al.Invalid))
		return
	}
	value, exists := bindings[old]
	if !exists {
		fail(422, al.Reject(al.Invalid))
		return
	}
	if _, exists = bindings[next]; exists {
		fail(422, al.Reject(al.Conflict))
		return
	}
	delete(bindings, old)
	bindings[next] = value
	if e = p.ValidateInputs(bindings); e != nil {
		fail(422, e)
		return
	}
	span, ok := sourceField(raw, old)
	if !ok {
		fail(422, al.Reject(al.Invalid))
		return
	}
	encoded, e := json.Marshal(next)
	if e != nil {
		fail(422, al.Reject(al.Invalid))
		return
	}
	if len(raw)+len(encoded)-(span.keyEnd-span.keyStart) > maxInputs {
		fail(413, al.Reject(al.Limit))
		return
	}
	// Replace only the parser-located top-level key string, not a value or nested key.
	changed := slices.Replace(raw, span.keyStart, span.keyEnd, encoded...)
	respondJSON(w, al.Inputs{"sample": string(changed), "plan_hash": p.Hash()})
}
