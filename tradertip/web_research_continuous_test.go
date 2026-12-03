package main

import (
	"context"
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

func continuousFixtureReport() researchDashboardReport {
	r := testResearchReport()
	b := func(v bool) *bool { return &v }
	errorRub := 1e-9
	c := &researchContinuousEvidence{Schema: "continuous-diagnostic-dashboard-v1", Status: "COMPLETE_FIXED_DIAGNOSTIC", CycleID: "fixture-continuous", HypothesisID: "H-FIXTURE", Period: []string{"2016-11-01", "2026-10-31"}, CapitalRub: r.CapitalRub,
		DataID: strings.Repeat("a", 64), AuditSHA256: strings.Repeat("b", 64), CodeID: strings.Repeat("c", 64), ProtocolSHA256: strings.Repeat("d", 64), ReviewSHA256: strings.Repeat("e", 64), ReviewSourceID: strings.Repeat("f", 64),
		SourceRows: 3000, RegularBars: 2500, SourceSymbols: []string{"GAZP", "LKOH", "SBER"}, PortfolioRuns: 10, FillsChecked: 36, EquityPointsChecked: 1000, SoftwareTests: 135, MaximumCashErrorRub: &errorRub, ReviewCompletedAt: time.Now().UTC(),
		OneCapitalAccount: b(true), AnnualResets: b(false), PreviouslyInspected: b(true), FullJSONVerified: b(true), BootstrapRecomputed: b(true), HistoricalMetadataAttested: b(false), ExecutionAuthorized: b(false), ValidatedOOS: b(false), LiveApproved: b(false)}
	for _, candidate := range []string{"M0", "ORB15", "VW1", "CASH"} {
		for _, scenario := range []string{"base", "double_cost", "delay_1m"} {
			if candidate == "CASH" && scenario != "base" {
				continue
			}
			id := c.CycleID + "/" + candidate + "/" + scenario
			row := researchExperiment{ID: id, Cycle: c.CycleID, Candidate: candidate, Phase: "continuous_diagnostic", Scenario: scenario, Period: append([]string(nil), c.Period...), Status: "TESTED", NetReturn: -.01, Drawdown: .01, Trades: 2, TurnoverRub: 10000, FeesRub: 2, FrictionRub: 3, ArtifactSHA256: strings.Repeat("1", 64), EvidenceState: "NOT_OOS", CodeID: c.CodeID, DataID: c.DataID, ParametersID: strings.Repeat("2", 64)}
			if candidate == "CASH" {
				row.NetReturn, row.Drawdown, row.Trades, row.TurnoverRub, row.FeesRub, row.FrictionRub = 0, 0, 0, 0, 0, 0
			}
			r.Experiments = append(r.Experiments, row)
			c.ExperimentIDs = append(c.ExperimentIDs, id)
		}
	}
	r.ExperimentCount = len(r.Experiments)
	r.ContinuousResearch = c
	return r
}

func TestContinuousResearchMetadataAndNoBrokerAuthority(t *testing.T) {
	report := continuousFixtureReport()
	path := filepath.Join(t.TempDir(), "report.json")
	raw, _ := json.Marshal(report)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	e, br := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	d := &dashboard{eng: e, br: br, researchReportPath: path, researchRoot: t.TempDir()}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var response struct {
		AccountingAvailable bool                    `json:"accountingAvailable"`
		Report              researchDashboardReport `json:"report"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !response.AccountingAvailable || response.Report.ExperimentCount != 11 || response.Report.ContinuousResearch == nil {
		t.Fatal("continuous report not available", w.Body.String())
	}
	if br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("read-only report queried or changed broker")
	}
	for name, value := range inspectionFiles(t, e.statePath) {
		if before[name] != value {
			t.Fatal("read-only report changed trading state")
		}
	}
}

func TestContinuousResearchRefusesInconsistentEvidence(t *testing.T) {
	for _, kind := range []string{"missing authority", "live", "annual reset", "missing source", "foreign row", "wrong period", "exclusive period", "positive count", "cash gain", "missing row", "duplicate scenario", "cash error", "capital"} {
		t.Run(kind, func(t *testing.T) {
			r := continuousFixtureReport()
			c := r.ContinuousResearch
			switch kind {
			case "missing authority":
				c.ExecutionAuthorized = nil
			case "live":
				*c.LiveApproved = true
			case "annual reset":
				*c.AnnualResets = true
			case "missing source":
				c.ReviewSHA256 = ""
			case "foreign row":
				r.Experiments[1].DataID = strings.Repeat("3", 64)
			case "wrong period":
				r.Experiments[1].Period[1] = "2025-10-31"
			case "exclusive period":
				r.Experiments[1].PeriodEndExclusive = true
			case "positive count":
				c.PositiveNonCash = 1
			case "cash gain":
				r.Experiments[len(r.Experiments)-1].NetReturn = .01
			case "missing row":
				r.Experiments = r.Experiments[:len(r.Experiments)-1]
				r.ExperimentCount--
			case "duplicate scenario":
				r.Experiments[2].Scenario = "base"
			case "cash error":
				*c.MaximumCashErrorRub = .01
			case "capital":
				c.CapitalRub = 10000
			}
			path := filepath.Join(t.TempDir(), "report.json")
			raw, _ := json.Marshal(r)
			_ = os.WriteFile(path, raw, 0600)
			d := &dashboard{researchReportPath: path, researchRoot: t.TempDir()}
			w := httptest.NewRecorder()
			d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
			if w.Code != 503 || strings.Contains(w.Body.String(), `"experiments"`) {
				t.Fatal("inconsistent continuous evidence was displayed", w.Code)
			}
		})
	}
}

func TestContinuousResearchActualStagedSnapshotAndBrowser(t *testing.T) {
	input, node, driver, output := os.Getenv("TRADERTIP_CONTINUOUS_SNAPSHOT"), os.Getenv("TRADERTIP_CONTINUOUS_NODE"), os.Getenv("TRADERTIP_CONTINUOUS_DRIVER"), os.Getenv("TRADERTIP_CONTINUOUS_OUTPUT")
	if input == "" || node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated continuous dashboard inputs required")
	}
	raw, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	report, err := loadResearchDashboard(path)
	if err != nil || report.ExperimentCount != 533 || report.ContinuousResearch == nil || report.ContinuousResearch.FillsChecked != 23306 {
		t.Fatal("actual staged export rejected", err)
	}
	d := &dashboard{researchReportPath: path, researchRoot: t.TempDir()}
	base := researchConsoleHandler(d)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/research" && strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, "isolated source unavailable", http.StatusServiceUnavailable)
			return
		}
		base.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, driver, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	log, err := command.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal("continuous dashboard browser", err)
	}
}
