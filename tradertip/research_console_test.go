package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResearchConsoleRejectsAllTradingAndMutationRoutes(t *testing.T) {
	e, b := inspectionEngine(t)
	d := &dashboard{eng: e, br: b}
	handler := researchConsoleHandler(d)
	for _, path := range []string{"/api/trade", "/api/orders", "/api/reconciliation/submissions", "/api/agent/start", "/api/model/train", "/api/tune/start", "/api/quotes"} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(method, path, nil))
			want := 404
			if method != http.MethodGet {
				want = 405
			}
			if w.Code != want {
				t.Fatal(method, path, w.Code)
			}
		}
	}
	if b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("console touched broker")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"brokerConnected":false`) {
		t.Fatal(w.Body.String())
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/research", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "TraderTip Lab") || !strings.Contains(w.Body.String(), `id="sidebarCanvas"`) || !strings.Contains(w.Body.String(), `id="inspectSubmissions" disabled`) {
		t.Fatal("console page not ready")
	}
}

func TestResearchConsoleRejectsRemoteBindingAndTradingFlags(t *testing.T) {
	for _, args := range [][]string{{"--addr", "0.0.0.0:8091"}, {"--addr", "localhost:8091"}, {"--trade"}, {"--live"}, {"--broker", "tinkoff"}} {
		if err := runResearchConsole(args, &bytes.Buffer{}); err == nil {
			t.Fatal("unsafe console args", args)
		}
	}
}

func TestResearchConsoleWorkflowRejectsUnprovenTaskResults(t *testing.T) {
	id := "JOB-" + strings.Repeat("a", 24)
	for _, change := range []string{"valid", "stale", "missing_result", "tamper_result", "authority_result", "role_result", "duplicate", "invalid_id", "unregistered_role", "negative_hypotheses", "snapshot", "future", "missing_authority", "missing_result_hash", "wrong_attempts", "duplicate_json"} {
		t.Run(change, func(t *testing.T) {
			root := t.TempDir()
			folder := filepath.Join(root, "research/lab-work/results", id)
			if err := os.MkdirAll(folder, 0700); err != nil {
				t.Fatal(err)
			}
			result := map[string]any{"job_id": id, "role": "Performance Analyst", "status": "COMPLETE", "new_financial_runs": 0, "execution_authorized": false, "validated_oos": false, "live_approved": false}
			if change == "authority_result" {
				result["live_approved"] = true
			}
			if change == "role_result" {
				result["role"] = "Strategy Critic"
			}
			raw, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if change != "missing_result" {
				if err := os.WriteFile(filepath.Join(folder, "report.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			digest := fmtResearchHash(raw)
			if change == "tamper_result" {
				digest = strings.Repeat("0", 64)
			}
			task := map[string]any{"id": id, "role": "Performance Analyst", "state": "COMPLETE", "attempts": 1, "report_sha256": digest}
			tasks := []any{task}
			now := time.Now().UTC()
			value := map[string]any{"schema": "bounded-research-workflow-v1", "status": "OBSERVING", "observed_at": now, "input_snapshot_sha256": "bound-snapshot", "tasks": tasks, "hypothesis_count": 3, "read_only_trading": true, "new_financial_runs": 0, "execution_authorized": false, "validated_oos": false, "live_approved": false}
			switch change {
			case "stale":
				value["observed_at"] = now.Add(-time.Hour)
			case "future":
				value["observed_at"] = now.Add(time.Hour)
			case "duplicate":
				value["tasks"] = []any{task, task}
			case "invalid_id":
				task["id"] = "JOB-" + strings.Repeat("z", 24)
			case "unregistered_role":
				task["role"] = "Trading Agent"
			case "negative_hypotheses":
				value["hypothesis_count"] = -1
			case "snapshot":
				value["input_snapshot_sha256"] = "other-snapshot"
			case "missing_authority":
				delete(value, "execution_authorized")
			case "missing_result_hash":
				delete(task, "report_sha256")
			case "wrong_attempts":
				task["attempts"] = 0
			}
			raw, err = json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if change == "duplicate_json" {
				raw = append([]byte(`{"status":"OBSERVING",`), raw[1:]...)
			}
			if err := os.WriteFile(filepath.Join(root, "research/lab-work/status.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			d := &dashboard{researchRoot: root}
			view := d.researchWorkView(researchDashboardReport{snapshotSHA256: "bound-snapshot"})
			if change == "valid" || change == "stale" {
				if !view.Available || len(view.Tasks) != 1 || view.Stale != (change == "stale") {
					t.Fatalf("unexpected view: %+v", view)
				}
			} else if view.Available || view.Status != "UNKNOWN" || len(view.Tasks) != 0 {
				t.Fatalf("unverified status accepted: %+v", view)
			}
		})
	}
}
