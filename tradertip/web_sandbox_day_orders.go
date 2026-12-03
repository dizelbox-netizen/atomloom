package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Explicit operator read. Ordinary dashboard polling does not request the
// broker's day order history, and this handler has no execution controls.
func (d *dashboard) apiSandboxDayOrders(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeInspectionUnavailable(w, http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" {
		writeInspectionUnavailable(w, http.StatusBadRequest)
		return
	}
	if d.eng == nil {
		writeInspectionUnavailable(w, http.StatusServiceUnavailable)
		return
	}
	if !d.submissionInspectionMu.TryLock() {
		writeInspectionUnavailable(w, http.StatusConflict)
		return
	}
	defer d.submissionInspectionMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	report, err := d.eng.inspectSandboxDayOrders(ctx)
	if err != nil {
		writeInspectionUnavailable(w, http.StatusServiceUnavailable)
		return
	}
	_ = json.NewEncoder(w).Encode(report)
}
