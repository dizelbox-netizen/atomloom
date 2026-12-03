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

func nativeAutomationFixture(t *testing.T, root string) (map[string]any, map[string]any, map[string]any) {
	t.Helper()
	work, native, _ := nativeAnalysisFixture(t, root)
	auto := map[string]any{"schema": "native-plan-automation-v1", "status": "AUTOMATION_BUDGET_EXHAUSTED", "registeredThisTick": 0, "registrations": 1, "maxRegistrations": 1,
		"allowNativeWork": true, "policySHA256": strings.Repeat("a", 64), "factorySourceSHA256": strings.Repeat("b", 64), "newFinancialRuns": 0,
		"executionAuthorized": false, "validatedOOS": false, "liveApproved": false}
	work["native_automation"] = auto
	writeNativeAutomationFixture(t, root, work, native, auto)
	return work, native, auto
}

func writeNativeAutomationFixture(t *testing.T, root string, work, native, auto map[string]any) {
	t.Helper()
	folder := filepath.Join(root, "research/lab-experiments/automation")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(auto)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "status.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	work["native_automation_sha256"] = fmtResearchHash(raw)
	writeNativeWorkFixture(t, root, work, native)
}

func TestResearchNativeAutomationRejectsCounterAuthorityAndStateCorruption(t *testing.T) {
	for _, kind := range []string{"valid", "policy_unknown", "review_required", "authority", "missing_authority", "budget", "count", "false_new", "unhalted", "state", "hash", "tamper", "mismatch", "false_healthy"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			work, native, auto := nativeAutomationFixture(t, root)
			switch kind {
			case "policy_unknown":
				auto["status"] = "POLICY_REVIEW_REQUIRED"
				auto["allowNativeWork"] = false
				delete(auto, "registrations")
				delete(auto, "maxRegistrations")
				work["status"] = "FAILED"
			case "review_required":
				auto["status"] = "REGISTRATION_REVIEW_REQUIRED"
				auto["allowNativeWork"] = false
				work["status"] = "FAILED"
			case "authority":
				auto["executionAuthorized"] = true
			case "missing_authority":
				delete(auto, "validatedOOS")
			case "budget":
				auto["maxRegistrations"] = 9
			case "count":
				auto["registrations"] = 2
			case "false_new":
				auto["registeredThisTick"] = 1
			case "unhalted":
				auto["status"] = "REGISTRATION_REVIEW_REQUIRED"
			case "state":
				auto["status"] = "LIVE_APPROVED"
			case "false_healthy":
				auto["status"] = "REGISTRATION_REVIEW_REQUIRED"
				auto["allowNativeWork"] = false
			}
			writeNativeAutomationFixture(t, root, work, native, auto)
			if kind == "tamper" {
				os.WriteFile(filepath.Join(root, "research/lab-experiments/automation/status.json"), []byte("{}"), 0600)
			}
			if kind == "hash" || kind == "mismatch" {
				if kind == "hash" {
					work["native_automation_sha256"] = strings.Repeat("0", 64)
				} else {
					auto["status"] = "NO_ELIGIBLE_NEW_STUDY"
				}
				raw, _ := json.Marshal(work)
				os.WriteFile(filepath.Join(root, "research/lab-work/status.json"), raw, 0600)
			}
			d := &dashboard{researchRoot: root}
			view := d.researchWorkView(researchDashboardReport{})
			if kind == "valid" || kind == "policy_unknown" || kind == "review_required" {
				if !view.Available || view.Automation == nil {
					t.Fatalf("factory status lost: %+v", view)
				}
			} else if view.Available || view.Automation != nil {
				t.Fatalf("unproven factory accepted: %+v", view)
			}
		})
	}
}

func TestResearchNativeAutomationActualAPIAndBrowser(t *testing.T) {
	root := t.TempDir()
	work, native, auto := nativeAutomationFixture(t, root)
	raw, err := os.ReadFile("research/product-release-2026-11-06/inputs/quality-workspace/research/platform-status.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "snapshot.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	e, b := inspectionEngine(t)
	d := &dashboard{researchRoot: root, researchReportPath: path, eng: e, br: b}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var value struct {
		Work researchWorkView `json:"researchWorkflow"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &value) != nil || !value.Work.Available || value.Work.Automation == nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if node := os.Getenv("AE3_BROWSER_NODE"); node != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/__fixture/review", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(405)
				return
			}
			auto["status"] = "REGISTRATION_REVIEW_REQUIRED"
			auto["allowNativeWork"] = false
			work["status"] = "FAILED"
			writeNativeAutomationFixture(t, root, work, native, auto)
			w.WriteHeader(204)
		})
		mux.HandleFunc("/__fixture/corrupt", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(405)
				return
			}
			if err := os.WriteFile(filepath.Join(root, "research/lab-experiments/automation/status.json"), []byte("{}"), 0600); err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			w.WriteHeader(204)
		})
		mux.Handle("/", d.handler())
		server := httptest.NewServer(mux)
		defer server.Close()
		output, err := exec.Command(node, os.Getenv("AE3_BROWSER_SCRIPT"), server.URL, os.Getenv("AE3_BROWSER_OUTPUT")).CombinedOutput()
		if err != nil {
			t.Fatalf("factory browser: %v\n%s", err, output)
		}
	}
	if b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("factory UI accessed broker")
	}
}
