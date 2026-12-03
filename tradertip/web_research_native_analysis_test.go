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

func nativeAnalysisFixture(t *testing.T, root string) (map[string]any, map[string]any, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile("research/native-performance-2026-11-10/baseline-performance.json")
	if err != nil {
		t.Fatal(err)
	}
	var analysis map[string]any
	if err := json.Unmarshal(raw, &analysis); err != nil {
		t.Fatal(err)
	}
	work, native := nativeWorkFixture(t, root)
	first := analysis["cells"].([]any)[0].(map[string]any)
	native["plans"] = []any{map[string]any{"id": first["plan"], "state": "COMPLETE"}}
	native["processedThisTick"] = 0
	work["schema"] = "bounded-native-analysis-workflow-v3"
	work["native_analysis"] = analysis
	writeNativeAnalysisFixture(t, root, work, native, analysis)
	return work, native, analysis
}

func writeNativeAnalysisFixture(t *testing.T, root string, work, native, analysis map[string]any) {
	t.Helper()
	dir := filepath.Join(root, "research/lab-work/native-analysis")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(analysis)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "status.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	work["native_analysis_sha256"] = fmtResearchHash(raw)
	writeNativeWorkFixture(t, root, work, native)
}

func TestResearchNativeAnalysisRejectsFalseAuthorityAndBrokenMoney(t *testing.T) {
	for _, kind := range []string{"valid", "authority", "missing_authority", "independent", "counts", "missing_money", "bad_return", "pf", "drawdown", "duplicate", "plan", "task", "hash", "tamper", "mismatch", "v2", "double_cost", "false_diagnosis"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			work, native, analysis := nativeAnalysisFixture(t, root)
			cells := analysis["cells"].([]any)
			cell := cells[0].(map[string]any)
			switch kind {
			case "authority":
				analysis["liveApproved"] = true
			case "missing_authority":
				delete(analysis, "trainingEligible")
			case "independent":
				analysis["independentObservations"] = 1
			case "counts":
				analysis["syntheticCells"] = 3
			case "missing_money":
				delete(cell, "paidCommissionRub")
			case "bad_return":
				cell["netReturn"] = 3.0
			case "double_cost":
				cell["sameFillClosedReferenceGrossRub"] = 100
			case "false_diagnosis":
				cell["diagnosis"] = "COSTS_EXHAUST_REFERENCE_GAIN"
			case "pf":
				cell["profitFactor"] = 100
			case "drawdown":
				cell["drawdown"] = 1.1
			case "duplicate":
				analysis["cells"] = []any{cells[0], cells[0], cells[2], cells[3]}
			case "plan":
				cell["plan"] = "not-a-registered-plan"
			case "task":
				cell["task"] = "../task"
			case "v2":
				work["schema"] = "bounded-native-research-workflow-v2"
			}
			writeNativeAnalysisFixture(t, root, work, native, analysis)
			if kind == "tamper" {
				os.WriteFile(filepath.Join(root, "research/lab-work/native-analysis/status.json"), []byte("{}"), 0600)
			}
			if kind == "hash" || kind == "mismatch" {
				if kind == "hash" {
					work["native_analysis_sha256"] = strings.Repeat("0", 64)
				} else {
					cell["turnoverRub"] = 0
				}
				raw, _ := json.Marshal(work)
				os.WriteFile(filepath.Join(root, "research/lab-work/status.json"), raw, 0600)
			}
			d := &dashboard{researchRoot: root}
			view := d.researchWorkView(researchDashboardReport{})
			if kind == "valid" {
				if !view.Available || view.Analysis == nil || len(view.Analysis.Cells) != 4 || *view.Analysis.Synthetic != 4 || *view.Analysis.Historical != 0 {
					t.Fatalf("analysis lost: %+v", view)
				}
			} else if view.Available || view.Analysis != nil {
				t.Fatalf("unproven analysis accepted: %+v", view)
			}
		})
	}
}

func TestResearchNativeAnalysisActualAPIAndBrowser(t *testing.T) {
	root := t.TempDir()
	nativeAnalysisFixture(t, root)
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
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &value) != nil || !value.Work.Available || value.Work.Analysis == nil || *value.Work.Analysis.Completed != 4 {
		t.Fatal(w.Code, w.Body.String())
	}
	if node := os.Getenv("AE2_BROWSER_NODE"); node != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/__fixture/corrupt", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(405)
				return
			}
			if err := os.WriteFile(filepath.Join(root, "research/lab-work/native-analysis/status.json"), []byte("{}"), 0600); err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			w.WriteHeader(204)
		})
		mux.Handle("/", d.handler())
		server := httptest.NewServer(mux)
		defer server.Close()
		output, err := exec.Command(node, os.Getenv("AE2_BROWSER_SCRIPT"), server.URL, os.Getenv("AE2_BROWSER_OUTPUT")).CombinedOutput()
		if err != nil {
			t.Fatalf("native performance browser: %v\n%s", err, output)
		}
	}
	if b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("native performance UI accessed broker")
	}
}
