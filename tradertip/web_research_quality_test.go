package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func qualityWorkspace(t *testing.T) (string, string, string) {
	t.Helper()
	stage := "research/product-release-2026-11-06/inputs"
	raw, err := os.ReadFile(filepath.Join(stage, "quality-fixture-sha256.json"))
	if err != nil {
		t.Fatal("explicit product test fixture required", err)
	}
	var files map[string]string
	if json.Unmarshal(raw, &files) != nil {
		t.Fatal("fixture manifest")
	}
	root := t.TempDir()
	journal, quality := "", ""
	for name, digest := range files {
		raw, err := readResearchLocal(filepath.Join(stage, "quality-workspace", name), 2<<20)
		if err != nil || qualityHash(raw) != digest {
			t.Fatal("fixture differs", name, err)
		}
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(name, "research/scheduled/") {
			journal = path
		}
		if strings.HasPrefix(name, "research/daily-quality/") && strings.HasSuffix(name, "/report.json") {
			quality = path
		}
	}
	if journal == "" || quality == "" {
		t.Fatal("incomplete product fixture")
	}
	return root, journal, quality
}

func TestResearchQualityCurrentPublicationAndNoBrokerCalls(t *testing.T) {
	root, _, _ := qualityWorkspace(t)
	e, b := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	d := &dashboard{researchRoot: root, researchReportPath: filepath.Join(root, "research/platform-status.json"), eng: e, br: b}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var response struct {
		DailyQuality researchQualityView `json:"dailyQuality"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !response.DailyQuality.Available || response.DailyQuality.Status != "GAPS_REQUIRE_REVIEW" {
		t.Fatal("quality not published", w.Code, w.Body.String())
	}
	q := response.DailyQuality
	if q.Symbols["LKOH"].PeerCount == nil || *q.Symbols["LKOH"].PeerCount != 1 || q.Training || q.Live || q.Execution || b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("quality/authority/broker", q)
	}
	if q.Symbols["LKOH"].Peer[0].Start != "2026-11-04T14:40:00+03:00" {
		t.Fatal("incorrect missing minute")
	}
	after := inspectionFiles(t, e.statePath)
	for name, value := range before {
		if after[name] != value {
			t.Fatal("quality changed trading state")
		}
	}
}

// This is quality-schema compatibility only. The view never certifies the
// separate diagnostic context or promotes any strategy from a v6 receipt.
func TestResearchQualityV6PublicationCompatibility(t *testing.T) {
	for _, version := range []int{4, 6, 5, 7} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			root, journal, _ := qualityWorkspace(t)
			raw, err := os.ReadFile(journal)
			if err != nil {
				t.Fatal(err)
			}
			var receipt map[string]any
			if json.Unmarshal(raw, &receipt) != nil {
				t.Fatal("fixture receipt")
			}
			receipt["version"] = version
			raw, _ = json.Marshal(receipt)
			if err := os.WriteFile(journal, raw, 0600); err != nil {
				t.Fatal(err)
			}
			report, err := loadResearchDashboard(filepath.Join(root, "research/platform-status.json"))
			if err != nil {
				t.Fatal(err)
			}
			d := &dashboard{researchRoot: root}
			got := d.researchQualityView(report)
			if got.Available != (version == 4 || version == 6) || got.Execution || got.Live || got.Training {
				t.Fatalf("incorrect quality compatibility or authority for v%d: %+v", version, got)
			}
		})
	}
}

func TestResearchQualityV6PinnedPublication(t *testing.T) {
	root := os.Getenv("DPUB1_WORKSPACE")
	if root == "" {
		t.Skip("optional original pinned publication workspace not supplied")
	}
	path := filepath.Join(root, "research/platform-status.json")
	raw, err := os.ReadFile(path)
	if err != nil || qualityHash(raw) != os.Getenv("DPUB1_SNAPSHOT_SHA256") {
		t.Fatal("pinned publication differs", err)
	}
	files, err := filepath.Glob(filepath.Join(root, "research/scheduled/release-runs/*/report.json"))
	if err != nil || len(files) != 1 {
		t.Fatal("original v6 receipt unavailable")
	}
	receipt, err := os.ReadFile(files[0])
	if err != nil || qualityHash(receipt) != os.Getenv("DPUB1_RECEIPT_SHA256") {
		t.Fatal("pinned receipt differs")
	}
	var saved struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(receipt, &saved) != nil || saved.Version != 6 {
		t.Fatal("expected original v6 publication")
	}
	d := &dashboard{researchRoot: root, researchReportPath: path}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var response struct {
		Report       researchDashboardReport `json:"report"`
		DailyQuality researchQualityView     `json:"dailyQuality"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !response.DailyQuality.Available || response.Report.ExperimentCount != 174 {
		t.Fatal("original publication unavailable in native API", w.Code, w.Body.String())
	}
	if response.DailyQuality.Execution || response.DailyQuality.Live || response.DailyQuality.Training || response.Report.ValidatedOOS || response.Report.LiveApproved {
		t.Fatal("diagnostic publication granted authority")
	}
}

func TestResearchQualityPreservesEveryPublishedExperimentIncludingUnknownStatistics(t *testing.T) {
	root, _, _ := qualityWorkspace(t)
	path := filepath.Join(root, "research/platform-status.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var original map[string]any
	if err := json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchRoot: root, researchReportPath: path}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	var response struct {
		Report map[string]any `json:"report"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil {
		t.Fatal("API unavailable", w.Code)
	}
	if !reflect.DeepEqual(response.Report["experiments"], original["experiments"]) {
		t.Fatal("API changed published financial evidence, including unknown expectancy")
	}
	unknown, known := 0, 0
	for _, item := range original["experiments"].([]any) {
		if item.(map[string]any)["expectancyRub"] == nil {
			unknown++
		} else {
			known++
		}
	}
	if unknown == 0 || known == 0 {
		t.Fatal("fixture must include both unknown and known statistics")
	}
}

func TestResearchQualityTamperStaysUnknownWithoutDiscardingResearch(t *testing.T) {
	for _, kind := range []string{"digest", "daily binding", "clear internal gap", "clear peer gap", "cause", "training", "missing flag", "null rows", "worker source", "raw page", "escape", "symlink", "duplicate", "missing report", "missing receipt", "ambiguous receipt"} {
		t.Run(kind, func(t *testing.T) {
			root, journal, path := qualityWorkspace(t)
			raw, _ := os.ReadFile(path)
			var doc map[string]any
			_ = json.Unmarshal(raw, &doc)
			jr, _ := os.ReadFile(journal)
			var receipt map[string]any
			_ = json.Unmarshal(jr, &receipt)
			row := doc["symbols"].(map[string]any)["LKOH"].(map[string]any)
			switch kind {
			case "daily binding":
				doc["daily_report_sha256"] = strings.Repeat("a", 64)
			case "clear internal gap":
				row["missing_within_observed_span_minutes"] = 0
				row["missing_within_observed_span"] = []any{}
			case "clear peer gap":
				row["missing_against_observed_union_minutes"] = 0
				row["missing_against_observed_union"] = []any{}
			case "cause":
				row["missing_against_observed_union"].([]any)[0].(map[string]any)["cause"] = "MARKET_CLOSED"
			case "training":
				doc["training_eligible"] = true
			case "missing flag":
				delete(doc, "execution_authorized")
			case "null rows":
				row["rows"] = nil
			case "escape":
				doc["input_sha256"].(map[string]any)["../../private.json"] = strings.Repeat("a", 64)
			}
			changed, _ := json.Marshal(doc)
			if kind == "duplicate" {
				changed = append([]byte(`{"training_eligible":true,`), changed[1:]...)
			}
			if err := os.WriteFile(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
			receipt["daily_quality_sha256"] = qualityHash(changed)
			if kind == "digest" {
				receipt["daily_quality_sha256"] = strings.Repeat("a", 64)
			}
			jr, _ = json.Marshal(receipt)
			if err := os.WriteFile(journal, jr, 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "worker source" {
				_ = os.WriteFile(filepath.Join(filepath.Dir(path), "sources/daily_quality.py"), []byte("changed"), 0600)
			}
			if kind == "raw page" {
				_ = os.WriteFile(filepath.Join(root, "research/daily-observations/2026-11-04/capture/attempts/SBER-2026-11-04-2026-11-04--01/capture/page-0000.json"), []byte("changed"), 0600)
			}
			if kind == "missing report" {
				_ = os.Remove(path)
			}
			if kind == "missing receipt" {
				_ = os.Remove(journal)
			}
			if kind == "symlink" {
				_ = os.Rename(path, path+".kept")
				if err := os.Symlink(path+".kept", path); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "ambiguous receipt" {
				p := filepath.Join(filepath.Dir(filepath.Dir(journal)), "2026-11-04-"+strings.Repeat("a", 20), "report.json")
				_ = os.MkdirAll(filepath.Dir(p), 0700)
				_ = os.WriteFile(p, jr, 0600)
			}
			d := &dashboard{researchRoot: root, researchReportPath: filepath.Join(root, "research/platform-status.json")}
			w := httptest.NewRecorder()
			d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
			var response struct {
				DailyQuality researchQualityView     `json:"dailyQuality"`
				Report       researchDashboardReport `json:"report"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &response)
			if w.Code != 200 || response.DailyQuality.Available || response.DailyQuality.Status != "UNKNOWN" || response.Report.ExperimentCount != 491 {
				t.Fatal("tampered quality or research loss", w.Body.String())
			}
		})
	}
}
