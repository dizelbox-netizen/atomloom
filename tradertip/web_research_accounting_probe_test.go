package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestResearchAccountingUnknownWithoutEngine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	raw, err := json.Marshal(testResearchReport())
	if err != nil || os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("fixture report")
	}
	d := &dashboard{researchReportPath: path, researchRoot: t.TempDir()}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var response map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil {
		t.Fatal("research response", w.Code)
	}
	available, present := response["accountingAvailable"].(bool)
	if !present || available {
		t.Fatal("absent engine must explicitly report unknown accounting availability")
	}
}
