package studio

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// This matches the CLI reference-procedure-workspace admission limit. No
// Workspace is created by inspection, and no sample or fresh evidence is read.
const studioReferenceProcedureNodes = 128

// Inspect the explicitly pinned local capsule with the current snapshot. Like
// the CLI open path, this is a compile-only operation: never call handlers.
func (wb *local) inspectReferenceProcedure(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { definitionImportError(w, status, code) }
	if !definitionImportOrigin(r, deny) {
		return
	}
	pin, pinOK := m["expected_procedure"].(string)
	planPin, planOK := m["expected_plan"].(string)
	encoded, encodedOK := m["capsule_base64"].(string)
	if len(m) != 4 || m["action"] != "reference_procedure_inspect" ||
		!pinOK || !planOK || !encodedOK || encoded == "" ||
		!labSplitPin(pin) || !labSplitPin(planPin) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	fail := func(e error) {
		code := al.CodeOf(e)
		status := http.StatusUnprocessableEntity
		switch code {
		case al.Conflict:
			status = http.StatusConflict
		case al.Limit:
			status = http.StatusRequestEntityTooLarge
		}
		deny(status, code)
	}
	if ctx.Err() != nil {
		fail(al.Reject(al.Canceled))
		return
	}
	raw, e := studioExperimentBytes(m, "capsule_base64", lab.MaxReferenceProcedureBytes, pin)
	if e != nil {
		fail(e)
		return
	}
	procedure, e := lab.OpenReferenceProcedure(ctx, wb.snapshot, raw, pin, planPin)
	if e != nil {
		fail(e)
		return
	}
	id, e := procedure.Identity()
	if e != nil {
		fail(e)
		return
	}
	if len(id.Document) > maxFormula {
		fail(al.Reject(al.Limit))
		return
	}
	plan, e := (al.Compiler{Atoms: wb.snapshot}).CompileJSON(id.Document)
	if e != nil {
		fail(e)
		return
	}
	if e = plan.RequirePure(); e != nil {
		fail(e)
		return
	}
	if plan.Hash() != planPin || !bytes.Equal(plan.Canonical(), id.Document) ||
		!maps.Equal(plan.Inputs(), id.Inputs) || !maps.Equal(plan.Outputs(), id.Outputs) {
		fail(al.Reject(al.Conflict))
		return
	}
	if len(plan.Explain().Nodes) > studioReferenceProcedureNodes {
		fail(al.Reject(al.Limit))
		return
	}
	if ctx.Err() != nil {
		fail(al.Reject(al.Canceled))
		return
	}
	// The exact canonical formula is opaque bytes on the wire. Never send
	// a parsed JS document, source traces, excluded fingerprints or case
	// values. FreshSHA256 and FreshCases are caller-recorded metadata,
	// not independently verified evidence or a signature.
	reply := al.Inputs{
		"schema": id.Schema, "status": id.Status, "id": id.ID, "version": id.Version,
		"procedure_sha256": id.ProcedureSHA256, "reference_sha256": id.ReferenceSHA256,
		"plan_sha256": id.PlanSHA256, "catalog_sha256": id.CatalogSHA256,
		"fresh_sha256": id.FreshSHA256, "fresh_cases": id.FreshCases,
		"inputs": id.Inputs, "outputs": id.Outputs,
		"document_base64": base64.StdEncoding.EncodeToString(id.Document),
		"document_sha256": studioExperimentDigest(id.Document),
	}
	wire, e := json.Marshal(reply)
	if e != nil {
		deny(http.StatusInternalServerError, al.Failed)
		return
	}
	if len(wire) > maxResponse {
		fail(al.Reject(al.Limit))
		return
	}
	if ctx.Err() != nil {
		fail(al.Reject(al.Canceled))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(wire)
}
