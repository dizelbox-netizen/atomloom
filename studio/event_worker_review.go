package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

// Review only: explicit raw + semantic document pins and a separate trigger
// declaration. No path, sample, store, worker executor or clock is supplied.
func (wb *local) eventWorkerReview(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { definitionImportError(w, status, code) }
	if !definitionImportOrigin(r, deny) {
		return
	}
	fail := func(e error) {
		code := al.CodeOf(e)
		status := http.StatusUnprocessableEntity
		switch code {
		case al.Conflict, al.Version:
			status = http.StatusConflict
		case al.Limit:
			status = http.StatusRequestEntityTooLarge
		}
		deny(status, code)
	}
	event, eo := m["event_document"].(al.Inputs)
	worker, wo := m["worker_document"].(al.Inputs)
	attempts, ao := m["attempts"].(int64)
	trigger, to := m["trigger"].(al.Inputs)
	if len(m) != 5 || m["action"] != "event_worker_review" || !eo || !wo || !ao || attempts < 1 || attempts > 16 || !to || len(trigger) != 4 {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	source, so := trigger["source"].(string)
	kind, ko := trigger["type"].(string)
	due, du := trigger["not_before"].(string)
	deadline, de := trigger["deadline"].(string)
	if !so || !ko || !du || !de {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	docMeta := func(m al.Inputs) (process.EventWorkerReviewDocument, bool) {
		raw, ro := m["document_base64"].(string)
		doc, do := m["expected_document"].(string)
		plan, po := m["expected_plan"].(string)
		return process.EventWorkerReviewDocument{DocumentSHA256: doc, PlanSHA256: plan}, len(m) == 3 && ro && raw != "" && do && labSplitPin(doc) && po && labSplitPin(plan)
	}
	ed, eo := docMeta(event)
	wd, wo := docMeta(worker)
	if !eo || !wo {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		fail(al.Reject(al.Canceled))
		return
	}
	var e error
	ed.Document, e = studioExperimentBytes(event, "document_base64", maxFormula, ed.DocumentSHA256)
	if e != nil {
		fail(e)
		return
	}
	wd.Document, e = studioExperimentBytes(worker, "document_base64", maxFormula, wd.DocumentSHA256)
	if e != nil {
		fail(e)
		return
	}
	review, e := process.ReviewEventWorkerRoute(ctx, wb.snapshot, ed, wd, int(attempts), process.EventWorkerReviewTrigger{Source: source, Type: kind, NotBefore: due, Deadline: deadline})
	if e != nil {
		fail(e)
		return
	}
	wire, e := json.Marshal(review)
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
