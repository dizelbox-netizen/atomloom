package main

import (
	"encoding/json"
	"net/http"
)

// Read-only diagnostics. Raw parameters, paths, model artifacts and services
// are deliberately absent; no operation here issues a release or an order.
func (d *dashboard) apiExecutionConfigurationHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "используйте GET", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	info := d.eng.configurationStatus()
	if !info.Available {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(info)
}
