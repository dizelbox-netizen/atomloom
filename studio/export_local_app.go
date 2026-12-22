package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/appartifact"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func (wb *local) exportLocalApp(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origin := r.Header.Get("Origin"); len(r.Header.Values("Origin")) > 1 ||
		(len(r.Header.Values("Origin")) == 1 && origin != "http://"+r.Host) {
		deny(403, al.Denied)
		return
	}
	formula, fok := m["formula"].(string)
	pin, pok := m["expected_plan"].(string)
	output, ook := m["output"].(string)
	if len(m) != 4 || !fok || !pok || !ook || !labSplitPin(pin) || !authorID.MatchString(output) {
		deny(400, al.Invalid)
		return
	}
	if len(formula) > maxFormula {
		deny(413, al.Limit)
		return
	}
	if m["action"] == "export_local_bundle_app" {
		manifest, e := appartifact.BuildBundle(r.Context(), wb.snapshot, []byte(formula), pin, output)
		if e != nil {
			deny(422, al.CodeOf(e))
			return
		}
		respondJSON(w, al.Inputs{"manifest": string(manifest), "hash": pin, "output": output})
		return
	}
	// Reject both bundle representations before plan compilation.
	if textdsl.IsBundle([]byte(formula)) {
		deny(422, al.Denied)
		return
	}
	if !isTextFormula(formula) {
		if _, bundle, _ := textdsl.ParseBundleDocumentJSON([]byte(formula)); bundle {
			deny(422, al.Denied)
			return
		}
	}
	plan, bundle, e := wb.compilePreviewDocument(formula)
	if bundle {
		deny(422, al.Denied)
		return
	}
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	manifest, e := appartifact.Build(r.Context(), wb.snapshot, plan, pin, output)
	if e != nil {
		deny(422, al.CodeOf(e))
		return
	}
	respondJSON(w, al.Inputs{"manifest": string(manifest), "hash": pin, "output": output})
}
