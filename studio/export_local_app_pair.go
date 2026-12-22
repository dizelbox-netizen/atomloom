package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/appartifact"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// exportLocalAppPair accepts exact formula strings, not workspace or sample
// bytes. The browser verifies original workspace-file pins locally; this
// boundary independently recompiles and verifies both selected plan pins.
func (wb *local) exportLocalAppPair(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && origins[0] != "http://"+r.Host {
		deny(http.StatusForbidden, al.Denied)
		return
	}
	name, ok := m["name"].(string)
	raw, methodsOK := m["methods"].([]any)
	_, includeContract := m["include_contract"]
	fields := 3
	if includeContract {
		flag, ok := m["include_contract"].(bool)
		if !ok || !flag {
			deny(http.StatusBadRequest, al.Invalid)
			return
		}
		fields++
	}
	if len(m) != fields || m["action"] != "export_local_app_pair" || !ok || !appartifact.ValidPairName(name) || !methodsOK || len(raw) != 2 {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	var methods [2]appartifact.PairMethod
	var source [2]string
	for i, row := range raw {
		item, ok := row.(al.Inputs)
		method, nOK := item["name"].(string)
		formula, fOK := item["formula"].(string)
		pin, pOK := item["expected_plan"].(string)
		output, oOK := item["output"].(string)
		if !ok || len(item) != 4 || !nOK || !appartifact.ValidPairName(method) || !fOK || !pOK || !labSplitPin(pin) || !oOK || !authorID.MatchString(output) {
			deny(http.StatusBadRequest, al.Invalid)
			return
		}
		if len(formula) > maxFormula {
			deny(http.StatusRequestEntityTooLarge, al.Limit)
			return
		}
		source[i] = formula
		methods[i] = appartifact.PairMethod{Name: method, ExpectedPlan: pin, Output: output}
	}
	if methods[0].Name == methods[1].Name {
		deny(http.StatusUnprocessableEntity, al.Conflict)
		return
	}
	for i, formula := range source {
		if r.Context().Err() != nil {
			deny(http.StatusUnprocessableEntity, al.Canceled)
			return
		}
		encoded := []byte(formula)
		// Both admitted flat shapes use the stock Studio compiler. A bundled
		// entry is denied even when all of its definitions would be unused.
		if textdsl.IsBundle(encoded) {
			deny(http.StatusUnprocessableEntity, al.Denied)
			return
		}
		if !isTextFormula(formula) {
			if _, bundle, _ := textdsl.ParseBundleDocumentJSON(encoded); bundle {
				deny(http.StatusUnprocessableEntity, al.Denied)
				return
			}
		}
		plan, bundle, e := wb.compilePreviewDocument(formula)
		if bundle {
			deny(http.StatusUnprocessableEntity, al.Denied)
			return
		}
		if e != nil {
			deny(http.StatusUnprocessableEntity, al.CodeOf(e))
			return
		}
		methods[i].Plan = plan
	}
	manifest, e := appartifact.BuildPair(r.Context(), wb.snapshot, name, methods)
	if e != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(e))
		return
	}
	reply := al.Inputs{"manifest": string(manifest)}
	if includeContract {
		// BuildPair has already checked that these exact signatures match the
		// recompiled AppHost routes. Reflect only the selected response kind.
		if methods[0].Name > methods[1].Name {
			methods[0], methods[1] = methods[1], methods[0]
		}
		contracts := make([]al.Inputs, 0, len(methods))
		for _, method := range methods {
			contracts = append(contracts, al.Inputs{
				"method": "POST", "path": "/api/v1/" + method.Name, "plan_sha256": method.ExpectedPlan,
				"inputs": method.Plan.Inputs(), "output": method.Output, "output_kind": method.Plan.Outputs()[method.Output],
			})
		}
		reply["contracts"] = contracts
	}
	respondJSON(w, reply)
}
