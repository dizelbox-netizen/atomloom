package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// The browser uses real production routes and a temporary synthetic snapshot.
// No broker or running service is needed, even when the HTTP response stalls.
func TestResearchRefreshActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_LAB_BROWSER_NODE"), os.Getenv("TRADERTIP_LAB_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_LAB_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated research refresh browser required")
	}
	root := t.TempDir()
	path := filepath.Join(root, "snapshot.json")
	report := testResearchReport()
	report.Experiments[0].Cycle = "refresh-fixture"
	report.Experiments[0].Phase = "development"
	report.Experiments[0].Scenario = "base"
	other := report.Experiments[0]
	other.ID, other.Candidate, other.Cycle, other.Phase = "other", "Other", "other-cycle", "walk_1"
	report.Experiments = append(report.Experiments, other)
	report.ExperimentCount = len(report.Experiments)
	report.DataCapture.Statuses = map[string]int{"CAPTURED": 0}
	// JSON [] is required for the snapshot's role list, rather than null.
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]any
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot["dataCapture"].(map[string]any)["agents"] = []any{}
	raw, err = json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchRoot: root, researchReportPath: path}
	handler := researchConsoleHandler(d)
	var mode atomic.Int32
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/mode" {
			values := map[string]int32{"ok": 0, "hang": 1, "offline": 2, "malformed": 3, "bodyhang": 4}
			value, ok := values[r.URL.Query().Get("value")]
			if !ok {
				http.Error(w, "unknown fixture mode", http.StatusBadRequest)
				return
			}
			mode.Store(value)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/api/research" {
			reads.Add(1)
			switch mode.Load() {
			case 1:
				<-r.Context().Done()
				return
			case 2:
				http.Error(w, "fixture unavailable", http.StatusServiceUnavailable)
				return
			case 3:
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"readOnly":true,"report":{}}`))
				return
			case 4:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"readOnly":true,`))
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				return
			}
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	log, err := command.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal("actual research refresh browser", err)
	}
	var receipt struct {
		Status string   `json:"status"`
		Checks []string `json:"checks"`
	}
	result, err := os.ReadFile(filepath.Join(output, "result.json"))
	if err != nil || json.Unmarshal(result, &receipt) != nil || receipt.Status != "PASS_RESEARCH_REFRESH_BROWSER" || len(receipt.Checks) < 10 || reads.Load() < 9 {
		t.Fatal("research refresh browser receipt incomplete", err, string(result))
	}
}
