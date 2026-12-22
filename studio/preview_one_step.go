package studio

import (
	"maps"
	"net/http"
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) previewOneStep(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/preview" || r.URL.EscapedPath() != "/api/preview" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origin := r.Header.Get("Origin"); len(r.Header.Values("Origin")) > 1 ||
		(len(r.Header.Values("Origin")) == 1 && origin != "http://"+r.Host) {
		deny(403, al.Denied)
		return
	}
	formula, fok := m["formula"].(string)
	inputs, iok := m["inputs"].(string)
	execute, xok := m["execute"].(bool)
	cfg, cok := m["step_detail"].(al.Inputs)
	id, idOK := cfg["id"].(string)
	pin, pinOK := cfg["expected_plan"].(string)
	bundlePin, bpOK := cfg["expected_bundle"].(string)
	textBundle := textdsl.IsBundle([]byte(formula))
	shape := len(cfg) == 2 || textBundle && len(cfg) == 3 && bpOK && labSplitPin(bundlePin)
	if len(m) != 4 || !fok || !iok || !xok || !execute || !cok || !shape ||
		!idOK || !authorID.MatchString(id) || !pinOK || !labSplitPin(pin) {
		deny(400, al.Invalid)
		return
	}
	if len(formula) > maxFormula || len(inputs) > maxInputs {
		deny(413, al.Limit)
		return
	}
	var plan *al.Plan
	var e error
	if textBundle {
		if !bpOK {
			deny(422, al.Denied)
			return
		}
		if visualBundleIdentity(formula) != bundlePin {
			deny(422, al.Conflict)
			return
		}
		plan, e = wb.compileOneStepEntryBundle(formula)
	} else {
		var bundle bool
		plan, bundle, e = wb.compilePreviewDocument(formula)
		if bundle {
			deny(422, al.Denied)
			return
		}
	}
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	if plan.Hash() != pin {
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
	var detail al.PreviewStepDetail
	if textBundle {
		detail, e = plan.ExecutePreviewEntryStepDetail(r.Context(), in, limits, id, pin)
	} else {
		detail, e = plan.ExecutePreviewStepDetail(r.Context(), in, limits, id, pin)
	}
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	respondJSON(w, al.Inputs{"step_detail": detail})
}

// Unlike the entry Plan, the source bundle owns unused definitions. Verify
// compiled purity of each under the same no-capability compiler before running.
func (wb *local) compileOneStepEntryBundle(source string) (*al.Plan, error) {
	bundle, e := textdsl.ParseBundle([]byte(source))
	if e != nil {
		return nil, e
	}
	c, e := bundle.Compiler(al.Compiler{Atoms: wb.snapshot})
	if e != nil {
		return nil, e
	}
	compile := func(f al.Formula) (*al.Plan, error) {
		if len(f.Steps) > maxSteps {
			return nil, al.Reject(al.Limit)
		}
		p, e := c.Compile(f)
		if e != nil {
			return nil, e
		}
		if e = p.RequirePure(); e != nil {
			return nil, e
		}
		return p, nil
	}
	for _, name := range slices.Sorted(maps.Keys(bundle.Definitions)) {
		if _, e := compile(bundle.Definitions[name]); e != nil {
			return nil, e
		}
	}
	return compile(bundle.Entry)
}
