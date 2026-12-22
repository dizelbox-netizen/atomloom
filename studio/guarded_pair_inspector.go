package studio

import (
	"encoding/base64"
	"net/http"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func draftInspectorPin(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Byte transport deliberately does not decode the artifact as text. The
// supplied pins bind its original UTF-8 bytes, including formatting.
func decodeDraftInspectorBytes(v any, limit int) ([]byte, error) {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(limit) {
		return nil, al.Reject(al.Limit)
	}
	if len(s)%4 != 0 || strings.ContainsAny(s, "\r\n") {
		return nil, al.Reject(al.Invalid)
	}
	size := base64.StdEncoding.DecodedLen(len(s))
	if strings.HasSuffix(s, "==") {
		size -= 2
	} else if strings.HasSuffix(s, "=") {
		size--
	}
	if size > limit {
		return nil, al.Reject(al.Limit)
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	return raw, nil
}

func (wb *local) inspectDraftReceipt(w http.ResponseWriter, m al.Inputs, profile string) {
	artifactPin, aOK := m["artifact_sha256"].(string)
	receiptPin, rOK := m["receipt_sha256"].(string)
	if len(m) != 5 || !aOK || !rOK || !draftInspectorPin(artifactPin) || !draftInspectorPin(receiptPin) {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	artifactLimit, receiptLimit := lab.MaxGuardedPairArtifactBytes, lab.MaxGuardedPairReceiptBytes
	switch profile {
	case "inspect_guarded_pair":
	case "inspect_fanout":
		artifactLimit, receiptLimit = lab.MaxFanoutArtifactBytes, lab.MaxFanoutReceiptBytes
	case "inspect_expression":
		artifactLimit, receiptLimit = lab.MaxExpressionArtifactBytes, lab.MaxExpressionReceiptBytes
	default:
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	artifact, e := decodeDraftInspectorBytes(m["artifact"], artifactLimit)
	if e != nil {
		draftInspectorError(w, e)
		return
	}
	receipt, e := decodeDraftInspectorBytes(m["receipt"], receiptLimit)
	if e != nil {
		draftInspectorError(w, e)
		return
	}
	switch profile {
	case "inspect_fanout":
		view, e := lab.InspectFanoutReceipt(wb.snapshot, artifact, artifactPin, receipt, receiptPin)
		if e != nil {
			draftInspectorError(w, e)
			return
		}
		respondDraftReceiptView(w, view.Canonical, view.Receipt.ArtifactSHA256, view.ReceiptSHA256,
			view.Receipt.PlanSHA256, view.Receipt.Cases, view.Receipt.Correct)
		return
	case "inspect_expression":
		view, e := lab.InspectExpressionReceipt(wb.snapshot, artifact, artifactPin, receipt, receiptPin)
		if e != nil {
			draftInspectorError(w, e)
			return
		}
		respondDraftReceiptView(w, view.Canonical, view.Receipt.ArtifactSHA256, view.ReceiptSHA256,
			view.Receipt.PlanSHA256, view.Receipt.Cases, view.Receipt.Correct)
		return
	}
	view, e := lab.InspectGuardedPairReceipt(wb.snapshot, artifact, artifactPin, receipt, receiptPin)
	if e != nil {
		draftInspectorError(w, e)
		return
	}
	respondDraftReceiptView(w, view.Canonical, view.Receipt.ArtifactSHA256, view.ReceiptSHA256,
		view.Receipt.PlanSHA256, view.Receipt.Cases, view.Receipt.Correct)
}

func respondDraftReceiptView(w http.ResponseWriter, canonical, artifactPin, receiptPin, planPin string, cases, correct int) {
	if len(canonical) > maxFormula {
		draftInspectorError(w, al.Reject(al.Limit))
		return
	}
	respondJSON(w, al.Inputs{"canonical": canonical, "evidence": al.Inputs{
		"artifact_sha256": artifactPin, "receipt_sha256": receiptPin,
		"plan_sha256": planPin, "cases": cases, "correct": correct,
	}})
}

func draftInspectorError(w http.ResponseWriter, e error) {
	code := al.CodeOf(e)
	status := http.StatusUnprocessableEntity
	if code == al.Limit {
		status = http.StatusRequestEntityTooLarge
	}
	// The inspector keeps Lab artifacts out of diagnostic text and reports
	// only a stable error code for the local validation.
	respondError(w, status, al.Reject(code))
}
