package studio

import (
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) previewNestedStep(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/preview" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origin := r.Header.Values("Origin"); len(origin) != 1 || origin[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	formula, fok := m["formula"].(string)
	inputs, iok := m["inputs"].(string)
	cfg, cok := m["nested_step_detail"].(al.Inputs)
	callID, cid := cfg["call_id"].(string)
	id, iid := cfg["id"].(string)
	section, sid := cfg["section"].(string)
	planPin, pp := cfg["expected_plan"].(string)
	bundlePin, bp := cfg["expected_bundle"].(string)
	roleValue, hasRole := cfg["role"]
	role, roleOK := roleValue.(string)
	shape := !hasRole && len(cfg) == 5 || hasRole && len(cfg) == 6 && roleOK && authorID.MatchString(role) && role != "call"
	if len(m) != 4 || !fok || !iok || m["execute"] != true || !cok || !shape ||
		!cid || !iid || !sid || !pp || !bp || !authorID.MatchString(callID) || !authorID.MatchString(id) ||
		!al.ValidOperationKey(section) || !labSplitPin(planPin) || !labSplitPin(bundlePin) {
		deny(400, al.Invalid)
		return
	}
	if len(formula) > maxFormula || len(inputs) > maxInputs {
		deny(413, al.Limit)
		return
	}
	if !textdsl.IsBundle([]byte(formula)) {
		deny(422, al.Denied)
		return
	}
	if visualBundleIdentity(formula) != bundlePin {
		deny(422, al.Conflict)
		return
	}
	plan, e := wb.compileOneStepEntryBundle(formula)
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if plan.Hash() != planPin {
		deny(422, al.Conflict)
		return
	}
	v, e := al.Decode([]byte(inputs))
	in, ok := v.(al.Inputs)
	if e != nil || !ok {
		deny(422, al.Invalid)
		return
	}
	limits := al.Limits{Timeout: 2 * time.Second, Steps: 2048, Bytes: maxInputs, Workers: 1}
	var detail al.PreviewNestedStepDetail
	if hasRole {
		detail, e = plan.ExecutePreviewParallelStepDetail(r.Context(), in, limits, callID, section, id, planPin, role)
	} else {
		detail, e = plan.ExecutePreviewNestedStepDetail(r.Context(), in, limits, callID, section, id, planPin)
	}
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	respondJSON(w, al.Inputs{"nested_step_detail": detail})
}
