package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/researchactivity"
)

func signalDiagnosticsRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv("ED4_ACTIVITY_ROOT")
	if root == "" {
		t.Skip("pinned signal-cohort fixture requires isolated runner")
	}
	raw, e := os.ReadFile(filepath.Join(root, "research/imports/ed4.json"))
	if e != nil {
		t.Fatal(e)
	}
	in, e := researchactivity.ParseInput(raw)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = researchactivity.Publish(root, in, time.Now().UTC()); e != nil {
		t.Fatal(e)
	}
	return root
}

func TestSignalDiagnosticsActualAPI(t *testing.T) {
	root := signalDiagnosticsRoot(t)
	h := researchConsoleHandler(researchConsoleDashboard(root))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/research/activity", nil))
	var data struct {
		researchactivity.View
		Archive activityArchiveJoin `json:"archive"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if data.State != "RECORDED" || data.Records != 1 || data.ValidatedOOS || data.ExecutionAuthorized || data.LiveApproved || data.Archive.Added != 0 || data.Archive.ObservedActivityRuns != 0 || data.Archive.KnownUniqueRuns != 600 {
		t.Fatal(data)
	}
	d := data.Items[0].Facts.PriceStudy
	if d.Signals != 22502 || d.Cycles != 715 || len(d.SignalWindows) != 2 || len(data.Items[0].Facts.Runs) != 0 {
		t.Fatal(d)
	}
	if path := os.Getenv("ED4_VIEW_EXPORT"); path != "" {
		if e := os.WriteFile(path, w.Body.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/research/activity", nil))
		if w.Code != 405 {
			t.Fatal("diagnostic view accepted mutation", method, w.Code)
		}
	}
}

func TestSignalDiagnosticsActualBrowser(t *testing.T) {
	script := os.Getenv("ED4_BROWSER_SCRIPT")
	if script == "" {
		t.Skip("Chromium signal-cohort runner not configured")
	}
	root := signalDiagnosticsRoot(t)
	server := httptest.NewServer(researchConsoleHandler(researchConsoleDashboard(root)))
	defer server.Close()
	command := exec.Command(os.Getenv("ED4_BROWSER_NODE"), script, server.URL, os.Getenv("ED4_BROWSER_OUTPUT"))
	output, e := command.CombinedOutput()
	t.Log(string(output))
	if e != nil {
		t.Fatal("signal-cohort browser checks", e)
	}
}
