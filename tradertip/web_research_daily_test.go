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

func dailyObservationFixture() map[string]any {
	return map[string]any{"schema": "daily-observation-view-v1", "asOf": "2024-01-01", "jobStatus": "COMPLETE", "collectionStatus": "OBSERVED", "requested": true, "expectedJobs": 3, "observedJobs": 3, "unavailableJobs": 0, "failedJobs": 0, "pendingJobs": 0, "rows": 42, "statuses": map[string]int{"CAPTURED": 3}, "observedAt": "2024-01-02T06:10:00Z", "reportSHA256": strings.Repeat("a", 64), "projectedLegacyReport": false, "sessionCoverageAttested": false, "microstructureAvailable": false, "trainingEligible": false, "executionAuthorized": false, "validatedOOS": false, "liveApproved": false}
}

func TestResearchDailyObservationStrictContract(t *testing.T) {
	for _, kind := range []string{"valid", "missing flag", "null flag", "promotion", "bool count", "float count", "missing rows", "negative", "overfull", "no rows", "unknown state", "naive clock", "future clock", "missing receipt", "invalid day", "future day", "bad digest", "gap complete", "extra field"} {
		t.Run(kind, func(t *testing.T) {
			v := dailyObservationFixture()
			switch kind {
			case "missing flag":
				delete(v, "trainingEligible")
			case "null flag":
				v["executionAuthorized"] = nil
			case "promotion":
				v["liveApproved"] = true
			case "bool count":
				v["rows"] = true
			case "float count":
				v["rows"] = 1.5
			case "missing rows":
				delete(v, "rows")
			case "negative":
				v["rows"] = -1
			case "overfull":
				v["statuses"] = map[string]int{"CAPTURED": 3, "FAILED": 1}
			case "no rows":
				v["rows"] = 0
			case "unknown state":
				v["statuses"] = map[string]int{"UNKNOWN": 3}
			case "naive clock":
				v["observedAt"] = "2024-01-02T06:10:00"
			case "future clock":
				v["observedAt"] = "2099-01-01T00:00:00Z"
			case "missing receipt":
				v["observedAt"] = nil
			case "invalid day":
				v["asOf"] = "2024-02-30"
			case "future day":
				v["asOf"] = "2099-01-01"
			case "bad digest":
				v["reportSHA256"] = "bad"
			case "gap complete":
				v["collectionStatus"], v["observedJobs"], v["unavailableJobs"], v["rows"], v["statuses"] = "UNAVAILABLE", 0, 3, 0, map[string]int{"DATA_UNAVAILABLE": 3}
			case "extra field":
				v["enableLive"] = false
			}
			b, _ := json.Marshal(v)
			var observation researchDailyObservation
			err := json.Unmarshal(b, &observation)
			if err == nil {
				err = validateResearchDailyObservation(&observation, time.Now())
			}
			if (err == nil) != (kind == "valid") {
				t.Fatalf("contract acceptance: %s: %v", kind, err)
			}
		})
	}
}

func TestResearchDailyCollectionStates(t *testing.T) {
	for _, state := range []string{"PARTIAL", "UNAVAILABLE", "INCOMPLETE", "NOT_REQUESTED"} {
		t.Run(state, func(t *testing.T) {
			v := dailyObservationFixture()
			v["collectionStatus"], v["jobStatus"], v["observedJobs"], v["rows"], v["observedAt"] = state, "COMPLETE_WITH_DATA_GAPS", 0, 0, nil
			switch state {
			case "PARTIAL":
				v["statuses"], v["observedJobs"], v["unavailableJobs"], v["rows"], v["observedAt"] = map[string]int{"CAPTURED": 1, "DATA_UNAVAILABLE": 2}, 1, 2, 10, "2024-01-02T06:10:00Z"
			case "UNAVAILABLE":
				v["statuses"], v["unavailableJobs"] = map[string]int{"DATA_UNAVAILABLE": 3}, 3
				// Older immutable COMPLETE reports may be projected, visibly labelled.
				v["jobStatus"], v["projectedLegacyReport"] = "COMPLETE", true
			case "INCOMPLETE":
				v["statuses"], v["failedJobs"], v["pendingJobs"] = map[string]int{"FAILED": 1, "INTERRUPTED": 2}, 1, 2
			case "NOT_REQUESTED":
				v["statuses"], v["requested"], v["expectedJobs"], v["jobStatus"] = map[string]int{}, false, 0, "COMPLETE"
			}
			b, _ := json.Marshal(v)
			var observation researchDailyObservation
			if err := json.Unmarshal(b, &observation); err != nil {
				t.Fatal(err)
			}
			if err := validateResearchDailyObservation(&observation, time.Now()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestResearchDailyFreshnessScheduleBoundaries(t *testing.T) {
	yes := true
	v := &researchDailyObservation{AsOf: "2026-11-03", Requested: &yes}
	for _, tc := range []struct {
		at, expected string
		stale        bool
	}{
		{"2026-11-05T06:09:59Z", "2026-11-03", false},
		{"2026-11-05T06:10:00Z", "2026-11-04", true},
		{"2026-11-05T21:00:00Z", "2026-11-04", true},
	} {
		now, _ := time.Parse(time.RFC3339, tc.at)
		stale, expected := researchDailyFreshness(v, now)
		if stale == nil || *stale != tc.stale || expected != tc.expected {
			t.Fatalf("freshness at %s: %v %s", tc.at, stale, expected)
		}
	}
	if stale, _ := researchDailyFreshness(nil, time.Now()); stale != nil {
		t.Fatal("legacy observation is unknown")
	}
}

func TestResearchDailyAPISeparatesFreshExportFromOldObservation(t *testing.T) {
	r := testResearchReport()
	raw, _ := json.Marshal(dailyObservationFixture())
	if err := json.Unmarshal(raw, &r.DailyObservation); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(r)
	p := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	e, b := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	d := &dashboard{researchReportPath: p, eng: e, br: b}
	w := httptest.NewRecorder()
	d.apiResearchHandler(w, httptest.NewRequest(http.MethodGet, "/api/research", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"dailyObservationStale":true`) || !strings.Contains(w.Body.String(), `"stale":false`) || b.reads != 0 || len(b.requests) != 0 {
		t.Fatal("daily evidence confused with export freshness or broker queried", w.Body.String())
	}
	after := inspectionFiles(t, e.statePath)
	for name, value := range before {
		if after[name] != value {
			t.Fatal("daily view changed trading state")
		}
	}
}
