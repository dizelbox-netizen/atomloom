package studio

import (
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// Studio leaves room for escaping and framing within its shared 1 MiB body.
// The separately pinned native/CLI documents can use larger limits.
const maxStudioMaterializationFile = 256 << 10

func (wb *local) labVerifyCaseMaterialization(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(al.Inputs{"error": al.Inputs{"code": code}})
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" ||
		r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != "http://"+r.Host {
		deny(http.StatusForbidden, al.Denied)
		return
	}
	source, sourceOK := m["formula"].(string)
	inputs, inputsOK := m["inputs"].(string)
	cases, casesOK := m["cases"].(string)
	planPin, planOK := m["expected_plan"].(string)
	inputPin, inputOK := m["expected_inputs"].(string)
	casePin, caseOK := m["expected_cases"].(string)
	if len(m) != 7 || m["action"] != "lab_verify_case_materialization" || !sourceOK || !inputsOK || !casesOK ||
		!planOK || !inputOK || !caseOK || source == "" || inputs == "" || cases == "" ||
		!labSplitPin(planPin) || !labSplitPin(inputPin) || !labSplitPin(casePin) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(inputs) > maxStudioMaterializationFile || len(cases) > maxStudioMaterializationFile {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	ctx := r.Context()
	report, err := lab.VerifyCaseMaterialization(ctx, wb.snapshot, []byte(source), []byte(inputs), []byte(cases),
		lab.MaterializationPins{PlanSHA256: planPin, InputsSHA256: inputPin, CasesSHA256: casePin})
	if err != nil {
		code := al.CodeOf(err)
		status := http.StatusUnprocessableEntity
		switch code {
		case al.Conflict:
			status = http.StatusConflict
		case al.Limit:
			status = http.StatusRequestEntityTooLarge
		}
		deny(status, code)
		return
	}
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	raw, err := json.Marshal(report)
	if err != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
