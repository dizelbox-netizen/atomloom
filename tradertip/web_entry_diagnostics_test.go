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

func entryDiagnosticsRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv("ED3_ACTIVITY_ROOT")
	if root == "" {
		t.Skip("pinned ED2/ED3 fixtures require isolated runner")
	}
	for _, name := range []string{"ed2", "ed3"} {
		raw, e := os.ReadFile(filepath.Join(root, "research/imports", name+".json"))
		if e != nil {
			t.Fatal(e)
		}
		in, e := researchactivity.ParseInput(raw)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = researchactivity.Publish(root, in, time.Now().UTC()); e != nil {
			t.Fatal(name, e)
		}
	}
	return root
}

func TestEntryDiagnosticsActualAPI(t *testing.T) {
	root := entryDiagnosticsRoot(t)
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
	if data.State != "RECORDED" || data.Records != 2 || data.ValidatedOOS || data.ExecutionAuthorized || data.LiveApproved || data.Archive.Added != 0 || data.Archive.ObservedActivityRuns != 0 || data.Archive.KnownUniqueRuns != 600 {
		t.Fatal(data)
	}
	for _, entry := range data.Items {
		if entry.Facts.Scope != "SAVED_ENTRY_PRICE_DIAGNOSTICS" || entry.Facts.PriceStudy.Cycles != 715 || len(entry.Facts.Runs) != 0 {
			t.Fatal(entry)
		}
	}
	if folder := os.Getenv("ED3_ACTIVITY_EXPORT"); folder != "" {
		if e := os.MkdirAll(folder, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(folder, "api.json"), w.Body.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/research/activity", nil))
		if w.Code != 405 {
			t.Fatal("diagnostics endpoint is writable", method, w.Code)
		}
	}
}

func TestEntryDiagnosticsActualBrowser(t *testing.T) {
	script := os.Getenv("ED3_BROWSER_SCRIPT")
	if script == "" {
		t.Skip("Chromium runner not configured")
	}
	root := entryDiagnosticsRoot(t)
	server := httptest.NewServer(researchConsoleHandler(researchConsoleDashboard(root)))
	defer server.Close()
	command := exec.Command(os.Getenv("ED3_BROWSER_NODE"), script, server.URL, os.Getenv("ED3_BROWSER_OUTPUT"))
	output, e := command.CombinedOutput()
	t.Log(string(output))
	if e != nil {
		t.Fatal("entry diagnostic browser checks", e)
	}
}
