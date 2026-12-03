package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func actualStudyReport(t *testing.T) researchDashboardReport {
	t.Helper()
	raw, err := os.ReadFile("research/reversal-memory-publication-2026-11-10/baseline-study.json")
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Outcome researchStudyOutcome `json:"outcome"`
		Rows    []researchExperiment `json:"rows"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	r := testResearchReport()
	r.Experiments = saved.Rows
	r.ExperimentCount = len(saved.Rows)
	r.ResearchOutcomes = []researchStudyOutcome{saved.Outcome}
	return r
}

func TestResearchStudiesActualSavedRowsSurviveAPIWithoutBroker(t *testing.T) {
	r := actualStudyReport(t)
	e, b := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	raw, _ := json.Marshal(r)
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchReportPath: path, eng: e, br: b}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var response struct {
		Report researchDashboardReport `json:"report"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !reflect.DeepEqual(response.Report.ResearchOutcomes, r.ResearchOutcomes) {
		t.Fatal("study discarded", w.Code, w.Body.String())
	}
	if b.reads != 0 || len(b.requests) != 0 || !reflect.DeepEqual(before, inspectionFiles(t, e.statePath)) {
		t.Fatal("study queried broker or changed state")
	}
}

func TestResearchStudiesRejectCorruptedAuthorityScopeMoneyAndLinks(t *testing.T) {
	for _, kind := range []string{"missing authority", "authority", "run count", "independence", "money", "trades", "parent", "parent hash", "finding order", "missing row", "duplicate outcome", "code"} {
		t.Run(kind, func(t *testing.T) {
			r := actualStudyReport(t)
			s := &r.ResearchOutcomes[0]
			switch kind {
			case "missing authority":
				s.Execution = nil
			case "authority":
				v := true
				s.Execution = &v
			case "run count":
				s.HistoricalRuns++
			case "independence":
				v := 1
				s.Independent = &v
			case "money":
				s.Findings[0].NetRub++
			case "trades":
				s.Findings[0].Trades++
			case "parent":
				s.ParentCells[0].Trades++
			case "parent hash":
				s.SourceContextID = s.CodeID
			case "finding order":
				s.Findings[0], s.Findings[1] = s.Findings[1], s.Findings[0]
			case "missing row":
				r.Experiments = r.Experiments[1:]
			case "duplicate outcome":
				r.ResearchOutcomes = append(r.ResearchOutcomes, *s)
			case "code":
				r.Experiments[0].CodeID = s.SourceID
			}
			if validateResearchStudies(r) == nil {
				t.Fatal("invalid study accepted", kind)
			}
		})
	}
}

func TestResearchStudiesEconomicsScopeRetainsStrictVocabulary(t *testing.T) {
	r := actualStudyReport(t)
	r.Checks = []researchEvidenceCheck{{ID: "rc1-economics", Scope: "ECONOMICS", Status: "FAIL", Summary: "Fixed branch rejected"}}
	if err := validateResearchDashboardEvidence(r); err != nil {
		t.Fatal("registered economics scope rejected", err)
	}
	r.Checks[0].Scope = "AUTO_APPROVED"
	if validateResearchDashboardEvidence(r) == nil {
		t.Fatal("unknown scope accepted")
	}
}

func TestResearchStudiesV7QualityRequiresBoundContext(t *testing.T) {
	root, journal, _ := qualityWorkspace(t)
	path := filepath.Join(root, "research/platform-status.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r researchDashboardReport
	if json.Unmarshal(raw, &r) != nil {
		t.Fatal("fixture")
	}
	actual := actualStudyReport(t)
	r.ResearchOutcomes = actual.ResearchOutcomes
	r.Experiments = append(r.Experiments, actual.Experiments...)
	r.ExperimentCount = len(r.Experiments)
	if r.Coverage != nil {
		r.Coverage.PublishedRows = r.ExperimentCount
	}
	raw, _ = json.Marshal(r)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(journal)
	var receipt map[string]any
	_ = json.Unmarshal(saved, &receipt)
	receipt["version"] = 7
	receipt["snapshot_sha256"] = qualityHash(raw)
	receipt["new_experiment_runs"] = 0
	refs := []researchStudyReference{{Cycle: "GO-aaaaaaaaaaaaaaaaaaaaaaaa", Review: "R-bbbbbbbbbbbbbbbbbbbbbbbb", Outcome: r.ResearchOutcomes[0].ID, Evidence: r.ResearchOutcomes[0].SourceID, SHA: r.ResearchOutcomes[0].EvidenceSHA256}}
	context := map[string]any{"schema": "research-evidence-context-v2", "study_references": refs, "research_outcomes": r.ResearchOutcomes, "decision": "NO_TRADE", "execution_authorized": false, "validated_oos": false, "live_approved": false, "training_eligible": false}
	ctx, _ := json.Marshal(context)
	contextPath := filepath.Join(filepath.Dir(journal), "diagnostic-context.json")
	if err := os.WriteFile(contextPath, ctx, 0600); err != nil {
		t.Fatal(err)
	}
	receipt["diagnostic_context_sha256"] = qualityHash(ctx)
	receipt["study_refs"] = refs
	receipt["study_count"] = 1
	saved, _ = json.Marshal(receipt)
	if err := os.WriteFile(journal, saved, 0600); err != nil {
		t.Fatal(err)
	}
	report, err := loadResearchDashboard(path)
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchRoot: root}
	if !d.researchQualityView(report).Available {
		t.Fatal("valid v7 quality unavailable")
	}
	if err := os.WriteFile(contextPath, append(ctx, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if d.researchQualityView(report).Available {
		t.Fatal("changed v7 context accepted")
	}
}

func TestResearchStudiesPinnedPublicationAndBrowser(t *testing.T) {
	root := os.Getenv("RMP1_WORKSPACE")
	if root == "" {
		t.Skip("explicit isolated RMP1 workspace required")
	}
	raw, err := readResearchLocal(filepath.Join(root, "research/platform-status.json"), 2<<20)
	if err != nil || qualityHash(raw) != os.Getenv("RMP1_SNAPSHOT_SHA256") {
		t.Fatal("pinned snapshot differs", err)
	}
	path := filepath.Join(t.TempDir(), "snapshot.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	e, b := inspectionEngine(t)
	d := &dashboard{researchRoot: root, researchReportPath: path, eng: e, br: b}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var response struct {
		Report  researchDashboardReport `json:"report"`
		Quality researchQualityView     `json:"dailyQuality"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Report.ExperimentCount != 507 || len(response.Report.ResearchOutcomes) != 1 || !response.Quality.Available {
		t.Fatal("full v7 publication unavailable", w.Code, w.Body.String())
	}
	if b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("API queried broker")
	}
	node, script, output := os.Getenv("RMP1_BROWSER_NODE"), os.Getenv("RMP1_BROWSER_SCRIPT"), os.Getenv("RMP1_BROWSER_OUTPUT")
	if node == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/__fixture/corrupt", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(204)
	})
	mux.Handle("/", d.handler())
	server := httptest.NewServer(mux)
	defer server.Close()
	command := exec.Command(node, script, server.URL, output)
	result, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v\n%s", err, result)
	}
	if b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("browser queried broker")
	}
}
