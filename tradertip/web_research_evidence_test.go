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

func researchEvidenceFixture(t *testing.T) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(testResearchReport())
	var report map[string]any
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	report["qualityLearning"] = map[string]any{"status": "FITTED", "classifierFitted": true,
		"trainingRows": 209, "requiredRows": 200, "trainingSessions": 112, "eligibleBins": 0, "controlProbability": 0,
		"archived": true, "caveat": "Старые метки не проверены новым симулятором",
		"calibrationReasons": []any{map[string]any{"group": 2, "known": 132, "unknown": 0, "reason": "no_positive_costed_evidence", "meanNetRub": -12.34, "ci95NetRub": []float64{-43.77, 25.18}}}}
	report["coverage"] = map[string]any{"publishedRows": 1, "rawPortfolioRuns": 600, "searchUpperBound": 614, "archiveFullyIndexed": false}
	report["checks"] = []any{map[string]any{"id": "v2-signals", "scope": "SIGNALS", "status": "FAIL",
		"summary": "Историческая проверка причины не пройдена", "codeID": strings.Repeat("c", 64)},
		map[string]any{"id": "v3-prefix", "scope": "SIGNALS", "status": "PASS", "summary": "Сверены закрытые префиксы", "codeID": strings.Repeat("d", 64)}}
	return report
}

func writeResearchEvidenceFixture(t *testing.T, report map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "snapshot.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResearchQualityAndEvidenceSurviveAPIRoundTripWithoutBrokerCalls(t *testing.T) {
	report := researchEvidenceFixture(t)
	e, br := inspectionEngine(t)
	d := &dashboard{researchReportPath: writeResearchEvidenceFixture(t, report), eng: e, br: br}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	if w.Code != 200 || br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("research evidence unavailable or touched broker", w.Code)
	}
	var body struct {
		Report map[string]any `json:"report"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"qualityLearning", "coverage", "checks"} {
		want, _ := json.Marshal(report[key])
		got, _ := json.Marshal(body.Report[key])
		if string(got) != string(want) {
			t.Fatalf("API discarded or changed %s: got%s want%s", key, got, want)
		}
	}
}

func TestResearchEvidenceMalformedProofDoesNotReachDashboard(t *testing.T) {
	for _, kind := range []string{"coverage_count", "coverage_negative", "coverage_upper", "check_status", "check_hash", "check_duplicate", "quality_negative", "quality_interval", "period_order", "negative_fee", "invalid_protocol"} {
		t.Run(kind, func(t *testing.T) {
			r := researchEvidenceFixture(t)
			checks := r["checks"].([]any)
			switch kind {
			case "coverage_count":
				r["coverage"].(map[string]any)["publishedRows"] = 2
			case "coverage_negative":
				r["coverage"].(map[string]any)["rawPortfolioRuns"] = -1
			case "coverage_upper":
				r["coverage"].(map[string]any)["searchUpperBound"] = 599
			case "check_status":
				checks[0].(map[string]any)["status"] = "APPROVED"
			case "check_hash":
				checks[0].(map[string]any)["codeID"] = "not-a-hash"
			case "check_duplicate":
				checks[1].(map[string]any)["id"] = "v2-signals"
			case "quality_negative":
				r["qualityLearning"].(map[string]any)["trainingRows"] = -1
			case "quality_interval":
				r["qualityLearning"].(map[string]any)["calibrationReasons"].([]any)[0].(map[string]any)["ci95NetRub"] = []float64{25, -43}
			case "period_order":
				r["experiments"].([]any)[0].(map[string]any)["period"] = []string{"2023-05-01", "2023-01-01"}
			case "negative_fee":
				r["experiments"].([]any)[0].(map[string]any)["feesRub"] = -1
			case "invalid_protocol":
				r["protocolSHA256"] = "unknown"
			}
			path := writeResearchEvidenceFixture(t, r)
			if _, err := loadResearchDashboard(path); err == nil {
				t.Fatal("malformed evidence accepted", kind)
			}
		})
	}
}

func TestResearchDashboardDuplicateJSONAndFalseCapitalPromotionReject(t *testing.T) {
	for _, kind := range []string{"duplicate_json", "selected_promotion"} {
		r := researchEvidenceFixture(t)
		if kind == "selected_promotion" {
			r["selected"] = "AUTO_LIVE"
		}
		raw, _ := json.Marshal(r)
		if kind == "duplicate_json" {
			raw = append([]byte(`{"liveApproved":true,`), raw[1:]...)
		}
		p := filepath.Join(t.TempDir(), "snapshot.json")
		if err := os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadResearchDashboard(p); err == nil {
			t.Fatal("ambiguous or promoting snapshot accepted", kind)
		}
	}
}

func TestResearchEvidenceNewCycleCarriesExactMoneyAndExclusiveDates(t *testing.T) {
	r := researchEvidenceFixture(t)
	e := r["experiments"].([]any)[0].(map[string]any)
	e["netReturn"] = -.0000509554
	e["netRub"] = -50.9554
	e["evidenceState"] = "FAILED_SIGNAL_REFERENCE"
	e["periodEndExclusive"] = true
	e["codeID"] = strings.Repeat("e", 64)
	e["dataID"] = strings.Repeat("f", 64)
	e["parametersID"] = strings.Repeat("1", 64)
	e["period"] = []string{"2023-05-01", "2023-08-08"}
	p := writeResearchEvidenceFixture(t, r)
	report, err := loadResearchDashboard(p)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(report)
	if !strings.Contains(string(raw), `"netRub":-50.9554`) || !strings.Contains(string(raw), `"evidenceState":"FAILED_SIGNAL_REFERENCE"`) || !strings.Contains(string(raw), `"periodEndExclusive":true`) {
		t.Fatal("new cycle diagnostics were discarded", string(raw))
	}
	e["netRub"] = -50
	if _, err := loadResearchDashboard(writeResearchEvidenceFixture(t, r)); err == nil {
		t.Fatal("inconsistent capital and return accepted")
	}
	e["netRub"] = -50.9554
	e["evidenceState"] = "LIVE_APPROVED"
	if _, err := loadResearchDashboard(writeResearchEvidenceFixture(t, r)); err == nil {
		t.Fatal("UI evidence used as promotion")
	}
}

func TestResearchEvidenceOptionalChecksKeepLegacySnapshotReadable(t *testing.T) {
	raw, _ := json.Marshal(testResearchReport())
	p := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadResearchDashboard(p); err != nil {
		t.Fatal("legacy interface broken", err)
	}
	r := researchEvidenceFixture(t)
	r["generatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := loadResearchDashboard(writeResearchEvidenceFixture(t, r)); err != nil {
		t.Fatal("valid evidence rejected", err)
	}
}

func TestResearchExportSnapshotReadable(t *testing.T) {
	root := os.Getenv("RD1_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit keyless dashboard export required")
	}
	path := filepath.Join(root, "dashboard.json")
	r, err := loadResearchDashboard(path)
	if err != nil || r.ExperimentCount != 491 || r.Selected != "CASH" || r.ValidatedOOS || r.LiveApproved {
		t.Fatal("staged snapshot rejected", err)
	}
	d := &dashboard{researchReportPath: path}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	if w.Code != 200 {
		t.Fatal("snapshot API failed", w.Code)
	}
	if os.Getenv("RD1_EXPECT_EVIDENCE") == "1" && (!strings.Contains(w.Body.String(), `"qualityLearning"`) || !strings.Contains(w.Body.String(), `"coverage"`) || !strings.Contains(w.Body.String(), `"checks"`)) {
		t.Fatal("staged evidence lost in API")
	}
	if err := os.WriteFile(filepath.Join(root, "api.json"), w.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "page.html"), []byte(pageWithSidebar(researchHTML)), 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("RESEARCH_EXPORT_READABLE=491")
}

func TestResearchCandidateSelectionRemainsSeparateFromTradingAuthority(t *testing.T) {
	r := researchEvidenceFixture(t)
	r["selected"] = "A0"
	path := writeResearchEvidenceFixture(t, r)
	loaded, err := loadResearchDashboard(path)
	if err != nil || loaded.Selected != "A0" || loaded.Decision != "NO_TRADE" || loaded.LiveApproved {
		t.Fatal("research candidate was lost or granted trading authority", err)
	}
}
