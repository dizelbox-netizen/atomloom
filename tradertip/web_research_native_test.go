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
	"time"
)

func nativeWorkFixture(t *testing.T, root string) (map[string]any, map[string]any) {
	t.Helper()
	native := map[string]any{"schema": "finite-native-research-plan-v1", "status": "BOUNDED_RESEARCH",
		"plans":             []any{map[string]any{"id": "AE1-synthetic", "state": "COMPLETE"}, map[string]any{"id": "interrupted-plan", "state": "REVIEW_REQUIRED"}},
		"processedThisTick": 2, "nativeTaskAttempts": 4, "nativeTaskBudget": 4,
		"historicalFinancialRunsTotal": 0, "newFinancialRuns": 0,
		"executionAuthorized": false, "validatedOOS": false, "liveApproved": false}
	work := map[string]any{"schema": "bounded-native-research-workflow-v2", "status": "WAITING_FOR_INPUTS", "observed_at": time.Now().UTC(),
		"tasks": []any{}, "hypothesis_count": 3, "read_only_trading": true, "new_financial_runs": 0,
		"execution_authorized": false, "validated_oos": false, "live_approved": false, "native_research": native}
	writeNativeWorkFixture(t, root, work, native)
	return work, native
}

func writeNativeWorkFixture(t *testing.T, root string, work, native map[string]any) {
	t.Helper()
	for _, path := range []string{"research/lab-work", "research/lab-experiments"} {
		if err := os.MkdirAll(filepath.Join(root, path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(native)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "research/lab-experiments/status.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	work["native_status_sha256"] = fmtResearchHash(raw)
	raw, err = json.Marshal(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "research/lab-work/status.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestResearchNativeWorkflowRejectsUnboundOrUnsafeCounters(t *testing.T) {
	for _, kind := range []string{"valid", "budget_exhausted", "missing_hash", "wrong_hash", "tamper", "mismatched_summary", "authority", "missing_authority", "attempts", "budget", "historical", "financial", "status", "plan_state", "duplicate_plan", "unsafe_id", "v1"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			work, native := nativeWorkFixture(t, root)
			switch kind {
			case "budget_exhausted":
				native["status"] = "COHORT_BUDGET_EXHAUSTED"
			case "authority":
				native["executionAuthorized"] = true
			case "missing_authority":
				delete(native, "validatedOOS")
			case "attempts":
				native["nativeTaskAttempts"] = 5
			case "budget":
				native["nativeTaskBudget"] = 65
			case "historical":
				native["historicalFinancialRunsTotal"] = 5
			case "financial":
				work["new_financial_runs"] = 1
			case "status":
				native["status"] = "LIVE"
			case "plan_state":
				native["plans"] = []any{map[string]any{"id": "plan", "state": "LIVE_APPROVED"}}
			case "duplicate_plan":
				native["plans"] = []any{map[string]any{"id": "plan", "state": "COMPLETE"}, map[string]any{"id": "plan", "state": "COMPLETE"}}
			case "unsafe_id":
				native["plans"] = []any{map[string]any{"id": "../plan", "state": "COMPLETE"}}
			case "v1":
				work["schema"] = "bounded-research-workflow-v1"
			}
			writeNativeWorkFixture(t, root, work, native)
			if kind == "tamper" {
				os.WriteFile(filepath.Join(root, "research/lab-experiments/status.json"), []byte("{}"), 0600)
			}
			if kind == "wrong_hash" || kind == "missing_hash" || kind == "mismatched_summary" {
				if kind == "missing_hash" {
					delete(work, "native_status_sha256")
				} else if kind == "wrong_hash" {
					work["native_status_sha256"] = strings.Repeat("0", 64)
				} else {
					native["processedThisTick"] = 1
				}
				raw, _ := json.Marshal(work)
				os.WriteFile(filepath.Join(root, "research/lab-work/status.json"), raw, 0600)
			}
			d := &dashboard{researchRoot: root}
			view := d.researchWorkView(researchDashboardReport{})
			if kind == "valid" || kind == "budget_exhausted" {
				if !view.Available || view.Native == nil || *view.Native.Attempts != 4 || view.Execution || view.OOS || view.Live {
					t.Fatalf("native status lost: %+v", view)
				}
			} else if view.Available || view.Native != nil {
				t.Fatalf("unverified native view accepted: %+v", view)
			}
		})
	}
}

func TestResearchNativeCohortCountersAreBoundToHistory(t *testing.T) {
	for _, kind := range []string{"valid", "remaining", "active_used", "active_budget", "total_used", "total_budget", "closed_unused", "active_identity", "duplicate_identity", "group_budget", "group_used", "group_missing", "one_group", "unsafe_id", "missing_counter"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			work, native := nativeWorkFixture(t, root)
			native["nativeTaskAttempts"], native["nativeTaskBudget"] = 5, 16
			initial := map[string]any{"id": "INITIAL", "identity": strings.Repeat("a", 64), "budget": 8, "attempts": 5}
			active := map[string]any{"id": "C2-test", "identity": strings.Repeat("b", 64), "budget": 8, "attempts": 0}
			cohorts := map[string]any{
				"cohorts": []any{initial, active}, "activeCohortSHA256": active["identity"],
				"activeNativeTaskBudget": 8, "activeNativeTaskAttempts": 0, "activeRemainingNativeSlots": 8,
				"cumulativeNativeTaskBudget": 16, "cumulativeNativeTaskAttempts": 5, "closedUnusedNativeSlots": 3,
			}
			native["cohortBudgets"] = cohorts
			switch kind {
			case "remaining":
				cohorts["activeRemainingNativeSlots"] = 11
			case "active_used":
				cohorts["activeNativeTaskAttempts"] = 5
			case "active_budget":
				cohorts["activeNativeTaskBudget"] = 16
			case "total_used":
				cohorts["cumulativeNativeTaskAttempts"] = 0
			case "total_budget":
				cohorts["cumulativeNativeTaskBudget"] = 8
			case "closed_unused":
				cohorts["closedUnusedNativeSlots"] = 0
			case "active_identity":
				cohorts["activeCohortSHA256"] = initial["identity"]
			case "duplicate_identity":
				active["identity"] = initial["identity"]
			case "group_budget":
				initial["budget"] = 4
			case "group_used":
				initial["attempts"] = 9
			case "group_missing":
				delete(initial, "budget")
			case "one_group":
				cohorts["cohorts"] = []any{active}
			case "unsafe_id":
				active["id"] = "../cohort"
			case "missing_counter":
				delete(cohorts, "closedUnusedNativeSlots")
			}
			writeNativeWorkFixture(t, root, work, native)
			d := &dashboard{researchRoot: root}
			view := d.researchWorkView(researchDashboardReport{})
			if kind == "valid" {
				if !view.Available || view.Native == nil || view.Native.Cohorts == nil || *view.Native.Cohorts.Remaining != 8 || *view.Native.Cohorts.ClosedUnused != 3 {
					t.Fatalf("cohort budget lost: %+v", view)
				}
			} else if view.Available {
				t.Fatalf("inconsistent cohort accepted: %+v", view)
			}
		})
	}
}

func TestResearchNativeWorkflowActualAPIAndBrowser(t *testing.T) {
	root := t.TempDir()
	nativeWorkFixture(t, root)
	// Use the complete published fixture, including collection/role fields used
	// by the real page. Minimal API structs cannot stand in for the UI contract.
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
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &value) != nil || !value.Work.Available || value.Work.Native == nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if node := os.Getenv("AE1_BROWSER_NODE"); node != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/__fixture/corrupt", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(405)
				return
			}
			if err := os.WriteFile(filepath.Join(root, "research/lab-experiments/status.json"), []byte("{}"), 0600); err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			w.WriteHeader(204)
		})
		mux.Handle("/", d.handler())
		server := httptest.NewServer(mux)
		defer server.Close()
		result, err := exec.Command(node, os.Getenv("AE1_BROWSER_SCRIPT"), server.URL, os.Getenv("AE1_BROWSER_OUTPUT")).CombinedOutput()
		if err != nil {
			t.Fatalf("native workflow browser: %v\n%s", err, result)
		}
	}
	if b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("native research UI accessed broker")
	}
}
