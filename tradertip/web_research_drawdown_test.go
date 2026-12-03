package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func researchDrawdownFixture(t *testing.T) researchDashboardReport {
	t.Helper()
	raw, err := os.ReadFile("research/event-drawdown-display-2026-11-17/publication-fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Synthetic bool                 `json:"synthetic"`
		Rows      []researchExperiment `json:"rows"`
	}
	if json.Unmarshal(raw, &fixture) != nil || !fixture.Synthetic || len(fixture.Rows) != 4 {
		t.Fatal("invalid synthetic publication bridge")
	}
	r := testResearchReport()
	r.Experiments, r.ExperimentCount = fixture.Rows, len(fixture.Rows)
	r.DataCapture.Statuses = map[string]int{}
	r.DataCapture.Agents = []struct {
		Role   string `json:"role"`
		Status string `json:"status"`
	}{}
	return r
}
func writeResearchDrawdown(t *testing.T, r researchDashboardReport) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "report.json")
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func alterResearchDrawdown(t *testing.T, row *researchExperiment, edit func(map[string]any, map[string]any)) {
	t.Helper()
	var p, observation map[string]any
	if json.Unmarshal(row.EventDrawdown, &p) != nil || json.Unmarshal([]byte(p["observationJSON"].(string)), &observation) != nil {
		t.Fatal("fixture parse")
	}
	edit(p, observation)
	body, err := json.Marshal(observation)
	if err != nil {
		t.Fatal(err)
	}
	p["observationJSON"], p["observationSHA256"] = string(body), qualityHash(body)
	row.EventDrawdown, err = json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
}

func TestResearchDrawdownPythonProjectionAndReadOnlyAPI(t *testing.T) {
	r := researchDrawdownFixture(t)
	path := writeResearchDrawdown(t, r)
	loaded, err := loadResearchDashboard(path)
	if err != nil || len(loaded.Experiments[0].EventDrawdown) == 0 || len(loaded.Experiments[2].EventDrawdown) != 0 {
		t.Fatal("Python bridge rejected or legacy dates invented", err)
	}
	e, br := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	d := &dashboard{eng: e, br: br, researchRoot: t.TempDir(), researchReportPath: path}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var response struct {
		ReadOnly bool                    `json:"readOnly"`
		Report   researchDashboardReport `json:"report"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !response.ReadOnly || response.Report.LiveApproved || len(response.Report.Experiments[0].EventDrawdown) == 0 {
		t.Fatal("drawdown API dropped evidence", w.Body.String())
	}
	if br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("drawdown view touched broker")
	}
	for name, value := range inspectionFiles(t, e.statePath) {
		if before[name] != value {
			t.Fatal("drawdown view changed trading state")
		}
	}
}
func TestResearchDrawdownRejectsRehashedInvalidEvidence(t *testing.T) {
	for _, kind := range []string{"live", "missing grant", "code", "artifact", "data", "status", "missing source check", "recorded source check", "unknown wrapper", "unknown observation", "null depth", "period", "depth", "duration", "mark order", "equity", "recovery order", "missing recovery", "wrong timezone", "missing count"} {
		t.Run(kind, func(t *testing.T) {
			r := researchDrawdownFixture(t)
			alterResearchDrawdown(t, &r.Experiments[0], func(p, v map[string]any) {
				w := v["worst_episode"].(map[string]any)
				switch kind {
				case "live":
					p["liveApproved"] = true
				case "missing grant":
					delete(p, "executionAuthorized")
				case "code":
					p["codeID"] = strings.Repeat("d", 64)
				case "artifact":
					p["artifactSHA256"] = strings.Repeat("d", 64)
				case "data":
					p["dataID"] = strings.Repeat("d", 64)
				case "status":
					p["status"] = "VALIDATED_OOS"
				case "missing source check":
					p["verificationSHA256"] = ""
				case "recorded source check":
					p["status"] = "ENGINE_RECORDED"
				case "unknown wrapper":
					p["allowTrade"] = true
				case "unknown observation":
					v["extra"] = 1
				case "null depth":
					v["max_drawdown"] = nil
				case "period":
					v["first_mark_at"] = "2010-01-01T00:00:00+00:00"
				case "depth":
					v["max_drawdown"] = .1
				case "duration":
					w["peak_to_trough_seconds"] = 1
				case "mark order":
					w["trough_mark"] = w["peak_mark"]
				case "equity":
					w["trough_equity"] = 1000
				case "recovery order":
					w["recovered_at"] = w["peak_at"]
				case "missing recovery":
					w["recovered_at"] = nil
				case "wrong timezone":
					v["time_zone"] = "Europe/Moscow"
				case "missing count":
					delete(v, "observations")
				}
			})
			if _, err := loadResearchDashboard(writeResearchDrawdown(t, r)); err == nil {
				t.Fatal("rehashed invalid event evidence accepted")
			}
		})
	}
}
func TestResearchDrawdownDigestDuplicateAndNullRefused(t *testing.T) {
	for _, kind := range []string{"digest", "duplicate", "null"} {
		t.Run(kind, func(t *testing.T) {
			r := researchDrawdownFixture(t)
			if kind == "null" {
				r.Experiments[0].EventDrawdown = json.RawMessage("null")
			} else {
				var p map[string]any
				_ = json.Unmarshal(r.Experiments[0].EventDrawdown, &p)
				if kind == "digest" {
					p["observationSHA256"] = strings.Repeat("0", 64)
				} else {
					s := p["observationJSON"].(string)
					s = `{"schema":"event-mark-drawdown-v1",` + s[1:]
					p["observationJSON"], p["observationSHA256"] = s, qualityHash([]byte(s))
				}
				r.Experiments[0].EventDrawdown, _ = json.Marshal(p)
			}
			if _, err := loadResearchDashboard(writeResearchDrawdown(t, r)); err == nil {
				t.Fatal("bad digest/duplicate/null accepted")
			}
		})
	}
}
