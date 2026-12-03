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

func relativeStudyReport(t *testing.T) researchDashboardReport {
	t.Helper()
	raw, err := os.ReadFile("research/relative-memory-publication-2026-11-10/baseline-relative-study.json")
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
	r := actualStudyReport(t)
	r.Experiments = append(r.Experiments, saved.Rows...)
	r.ExperimentCount = len(r.Experiments)
	r.ResearchOutcomes = append(r.ResearchOutcomes, saved.Outcome)
	return r
}

func TestResearchRelativeStudyActualRowsAndBothOutcomesSurviveAPI(t *testing.T) {
	r := relativeStudyReport(t)
	if err := validateResearchStudies(r); err != nil {
		t.Fatal(err)
	}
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
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !reflect.DeepEqual(response.Report.ResearchOutcomes, r.ResearchOutcomes) || len(response.Report.Experiments) != 32 {
		t.Fatal("relative outcome lost", w.Code, w.Body.String())
	}
	if b.reads != 0 || len(b.requests) != 0 || !reflect.DeepEqual(before, inspectionFiles(t, e.statePath)) {
		t.Fatal("study accessed broker or state")
	}
}

func TestResearchRelativeStudyRejectsWrongMethodFindingAndSource(t *testing.T) {
	for _, kind := range []string{"kind", "scope", "rule", "hypothesis", "parent trades", "parent result", "parent parameters", "finding", "missing row", "authority"} {
		t.Run(kind, func(t *testing.T) {
			r := relativeStudyReport(t)
			s := &r.ResearchOutcomes[1]
			switch kind {
			case "kind":
				s.Kind = "TECHNICAL_REVERSAL_EXIT"
			case "scope":
				s.Scope = "ONE_FIXED_EXIT_ON_VIEWED_BASELINE_NOT_ALL_EXIT_RULES"
			case "rule":
				s.TestedRule = "confirm_next_close"
			case "hypothesis":
				s.Hypothesis = "ED-H1-RC1"
			case "parent trades":
				s.ParentCells[0].Trades++
			case "parent result":
				s.ParentCells[0].ResultHash = s.CodeID
			case "parent parameters":
				s.ParentCells[0].ParametersHash = s.CodeID
			case "finding":
				s.Findings[0].NetRub++
			case "missing row":
				r.Experiments = r.Experiments[:len(r.Experiments)-1]
			case "authority":
				v := true
				s.Execution = &v
			}
			if kind == "parent trades" || kind == "parent result" || kind == "parent parameters" {
				raw, _ := json.Marshal(s.ParentCells)
				s.SourceContextID = qualityHash(append(raw, '\n'))
			}
			if validateResearchStudies(r) == nil {
				t.Fatal("corrupted relative study accepted")
			}
		})
	}
}

func TestResearchRelativeStudyPinnedPublicationAndBrowser(t *testing.T) {
	root := os.Getenv("RSP1_WORKSPACE")
	if root == "" {
		t.Skip("explicit isolated RSP1 workspace required")
	}
	raw, err := readResearchLocal(filepath.Join(root, "research/platform-status.json"), 2<<20)
	if err != nil || qualityHash(raw) != os.Getenv("RSP1_SNAPSHOT_SHA256") {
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
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Report.ExperimentCount != 523 || len(response.Report.ResearchOutcomes) != 2 || !response.Quality.Available {
		t.Fatal("full v7 publication unavailable", w.Code, w.Body.String())
	}
	if b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("API queried broker")
	}
	node, script, output := os.Getenv("RSP1_BROWSER_NODE"), os.Getenv("RSP1_BROWSER_SCRIPT"), os.Getenv("RSP1_BROWSER_OUTPUT")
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
