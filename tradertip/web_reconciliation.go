package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

// Diagnostic GET only. The response cannot authorise resuming execution.
func (d *dashboard) apiSubmissionInspectionHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	if d.eng == nil {
		writeInspectionUnavailable(w, http.StatusServiceUnavailable)
		return
	}
	offset := 0
	if value := r.URL.Query().Get("offset"); value != "" {
		var err error
		offset, err = strconv.Atoi(value)
		if err != nil || offset < 0 {
			writeInspectionUnavailable(w, http.StatusBadRequest)
			return
		}
	}
	if !d.submissionInspectionMu.TryLock() {
		writeInspectionUnavailable(w, http.StatusConflict)
		return
	}
	defer d.submissionInspectionMu.Unlock()
	report, err := d.eng.InspectSubmissionHistory(r.Context(), offset, r.URL.Query().Get("scope"))
	if err != nil {
		code := http.StatusServiceUnavailable
		if errors.Is(err, errSubmissionInspectionBusy) {
			code = http.StatusConflict
		}
		if errors.Is(err, errSubmissionInspectionOffset) || errors.Is(err, errSubmissionInspectionScope) {
			code = http.StatusBadRequest
		}
		writeInspectionUnavailable(w, code)
		return
	}
	// Keep broker identity in the engine's validated evidence only.
	for i := range report.Items {
		if observation := report.Items[i].Observation; observation != nil {
			public := *observation
			public.AccountID = ""
			report.Items[i].Observation = &public
		}
	}
	_ = json.NewEncoder(w).Encode(report)
}

func writeInspectionUnavailable(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"readOnly": true, "requiresReconciliation": true, "error": "submission inspection unavailable"})
}
