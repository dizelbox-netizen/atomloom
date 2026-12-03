package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestResearchChoicePublishedContextAndBrowser(t *testing.T) {
	root := os.Getenv("RSM2_WORKSPACE")
	if root == "" {
		t.Skip("explicit isolated choice publication required")
	}
	raw, err := readResearchLocal(filepath.Join(root, "research/platform-status.json"), 2<<20)
	if err != nil || qualityHash(raw) != os.Getenv("RSM2_SNAPSHOT_SHA256") {
		t.Fatal("choice publication differs", err)
	}
	path := filepath.Join(t.TempDir(), "snapshot.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	engine, broker := inspectionEngine(t)
	d := &dashboard{researchRoot: root, researchReportPath: path, eng: engine, br: broker}
	response := httptest.NewRecorder()
	d.apiResearchHandler(response, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var result struct {
		Report  researchDashboardReport `json:"report"`
		Quality researchQualityView     `json:"dailyQuality"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Report.ExperimentCount != 523 || !result.Quality.Available {
		t.Fatal("v8 publication unavailable", response.Code, response.Body.String())
	}
	found := 0
	for _, check := range result.Report.Checks {
		if check.ID == "RSM1-2026-11-11" {
			found++
			if check.Scope != "SIGNALS" || check.Status != "FAIL" || !strings.Contains(check.Summary, "223") || !strings.Contains(check.Summary, "+0.28") || !strings.Contains(check.Summary, "-0.78") {
				t.Fatal("choice facts changed", check)
			}
		}
	}
	if found != 1 || broker.reads != 0 || len(broker.requests) != 0 {
		t.Fatal("choice visibility or broker isolation failed")
	}
	node, script, output := os.Getenv("RSM2_BROWSER_NODE"), os.Getenv("RSM2_BROWSER_SCRIPT"), os.Getenv("RSM2_BROWSER_OUTPUT")
	if node == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/__fixture/snapshot", func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		value := raw
		if request.URL.Query().Get("state") == "corrupt" {
			value = []byte("{}")
		}
		if err := os.WriteFile(path, value, 0600); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", d.handler())
	server := httptest.NewServer(mux)
	defer server.Close()
	command := exec.Command(node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	log, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("choice browser %v\n%s", err, log)
	}
	t.Log(string(log))
}
