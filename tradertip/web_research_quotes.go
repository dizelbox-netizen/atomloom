package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"time"

	"tradertip/internal/publicquotes"
)

func (d *dashboard) apiResearchQuotesHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "quote observation endpoint accepts no parameters", http.StatusBadRequest)
		return
	}
	root := d.researchRoot
	if root == "" && d.researchReportPath != "" {
		root = filepath.Dir(filepath.Dir(d.researchReportPath))
	}
	view, err := publicquotes.Load(root, time.Now().UTC())
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(view)
}
