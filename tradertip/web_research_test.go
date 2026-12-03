package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testResearchReport() researchDashboardReport {
	return researchDashboardReport{Version: "research-dashboard-v1", GeneratedAt: time.Now().UTC(), Decision: "NO_TRADE", Selected: "CASH", CapitalRub: 1e6, ExperimentCount: 1,
		Experiments: []researchExperiment{{ID: "test", Candidate: "A0", Status: "TESTED", Period: []string{"2021-01-01", "2022-12-31"}, ArtifactSHA256: strings.Repeat("a", 64)}}, ProtocolSHA256: strings.Repeat("b", 64)}
}

func TestResearchDashboardIsReadOnlyAndIncludesAccountingHold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	b, _ := json.Marshal(testResearchReport())
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	e, br := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	d := &dashboard{researchReportPath: path, eng: e, br: br}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"uncertainOrders":1`) || !strings.Contains(w.Body.String(), `"readOnly":true`) || br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("dashboard mutated or queried broker", w.Body.String())
	}
	after := inspectionFiles(t, e.statePath)
	for k, v := range before {
		if after[k] != v {
			t.Fatal("dashboard changed trading state")
		}
	}
	w = httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodPost, "/api/research", nil))
	if w.Code != 405 {
		t.Fatal("mutation accepted")
	}
}

func TestResearchDashboardRejectsUnsupportedOrPromotingSnapshots(t *testing.T) {
	for _, kind := range []string{"promotion", "invalid experiment", "duplicate", "future", "corrupt", "symlink", "missing"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.json")
			r := testResearchReport()
			switch kind {
			case "promotion":
				r.LiveApproved = true
			case "invalid experiment":
				r.Experiments[0].Status = "VALIDATED_OOS"
			case "duplicate":
				r.Experiments = append(r.Experiments, r.Experiments[0])
				r.ExperimentCount = 2
			case "future":
				r.GeneratedAt = time.Now().Add(time.Hour)
			}
			b, _ := json.Marshal(r)
			if kind == "corrupt" {
				b = []byte("{")
			}
			if kind != "missing" {
				if err := os.WriteFile(path, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "symlink" {
				link := path + ".link"
				if err := os.Symlink(path, link); err != nil {
					t.Fatal(err)
				}
				path = link
			}
			d := &dashboard{researchReportPath: path}
			w := httptest.NewRecorder()
			d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
			if w.Code != 503 || strings.Contains(w.Body.String(), `"experiments"`) {
				t.Fatal("invalid snapshot shown as evidence")
			}
		})
	}
}

func TestResearchDashboardStaleReportExplicitlyMarked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	r := testResearchReport()
	r.GeneratedAt = time.Now().Add(-48 * time.Hour)
	b, _ := json.Marshal(r)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchReportPath: path}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"stale":true`) {
		t.Fatal("old report advertised as current")
	}
}

func TestResearchPageAndScopeRoutes(t *testing.T) {
	d := &dashboard{}
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/research", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "researchTable") || strings.Contains(w.Body.String(), sidebarMarker) {
		t.Fatal("research page unavailable")
	}
	e, b := inspectionEngine(t)
	d.eng = e
	d.br = b
	w = httptest.NewRecorder()
	d.apiSubmissionInspectionHandler(w, httptest.NewRequest(http.MethodGet, "/api/reconciliation/submissions?scope=invalid", nil))
	if w.Code != 400 || b.reads != 0 {
		t.Fatal("invalid scope queried broker")
	}
}
