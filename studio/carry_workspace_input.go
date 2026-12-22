package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/workspacecarry"
)

func carryPin(raw, expected string) bool {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:]) == expected
}

// carryWorkspaceInput accepts only inline reviewed bytes and never dispatches
// or touches storage. The pins are byte/plan identity, not provenance.
func (wb *local) carryWorkspaceInput(w http.ResponseWriter, r *http.Request, m al.Inputs) {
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
	if len(m) != 10 || m["action"] != "carry_workspace_input" {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	source, sourceOK := m["formula"].(string)
	inputs, inputsOK := m["inputs"].(string)
	result, resultOK := m["result"].(string)
	sourcePin, sourcePinOK := m["expected_source"].(string)
	planPin, planPinOK := m["expected_plan"].(string)
	inputsPin, inputsPinOK := m["expected_inputs"].(string)
	resultPin, resultPinOK := m["expected_result"].(string)
	output, outputOK := m["output"].(string)
	input, inputOK := m["input"].(string)
	if !sourceOK || !inputsOK || !resultOK || !sourcePinOK || !planPinOK ||
		!inputsPinOK || !resultPinOK || !outputOK || !inputOK ||
		!labSplitPin(sourcePin) || !labSplitPin(planPin) || !labSplitPin(inputsPin) || !labSplitPin(resultPin) ||
		!authorID.MatchString(output) || !authorID.MatchString(input) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(inputs) > maxInputs || len(result) > maxInputs {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	if r.Context().Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	if !carryPin(source, sourcePin) || !carryPin(inputs, inputsPin) || !carryPin(result, resultPin) {
		deny(http.StatusUnprocessableEntity, al.Conflict)
		return
	}
	plan, _, err := wb.compilePreviewDocument(source)
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	if plan.Hash() != planPin {
		deny(http.StatusUnprocessableEntity, al.Conflict)
		return
	}
	prepared, err := workspacecarry.Prepare(plan, inputs, output, input)
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	carried, err := prepared.Carry([]byte(result))
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	wire, err := json.Marshal(al.Inputs{"inputs": carried, "hash": plan.Hash()})
	if err != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	if len(wire) > maxResponse {
		deny(http.StatusUnprocessableEntity, al.Limit)
		return
	}
	if r.Context().Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(wire)
}
