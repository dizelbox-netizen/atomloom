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
	"sync/atomic"
	"testing"
	"time"
)

// Synthetic quality fixtures contain no financial results or market prices.
func pqFixture(at time.Time) pqReport {
	return pqFixtureFor(at, pqArchivedWindow)
}

func pqFixtureFor(at time.Time, registration pqRegistration) pqReport {
	r := pqReport{Schema: "prospective-data-quality-v1", Status: "WAITING_FOR_COMPLETED_DATE", Decision: "NO_TRADE", ObservedAt: at.Format(time.RFC3339Nano),
		CapturePolicySHA256: registration.capturePolicy, QuotePolicySHA256: pqQuotePolicy, ProtocolSHA256: registration.protocol,
		FirstDeclaredDay: registration.ranges[0].first, LastDeclaredDay: registration.ranges[len(registration.ranges)-1].last,
		PlannedDays: 30, DeclaredWindow: pqWindow{"10:00", "18:40", "Europe/Moscow", 520},
		Days: []pqDay{}, InputFiles: 1, InputBytes: 1024, InputSetID: strings.Repeat("a", 64), InputSetScope: "CURRENT_PROCESSED_DATE_ONLY",
		EvidenceID: strings.Repeat("b", 64), CachedSummariesIncluded: true, MaximumDatesReplayedPerPass: 1,
		ProducerSourceSHA256: map[string]string{
			"experiment_queue.py":     "a002f2d962cd9b3c6a2bf690efa743725075e6406c7439cd82f85927fe0193b3",
			"lab_supervisor.py":       "74d1f77ad0c14ea0255a01e2860c425a1f0c7ef11719cf90b3d07b3d27cc8614",
			"native_market_inputs.py": "224919c4762d83cd0d1b212934cf8aa46650505745e5795a2f7f9c6fefbda305",
			"prospective_inputs.py":   "17f74df559722ee27d74e31021faab09deed6a50da57b9324ce9ecee4eec13c4",
			"prospective_quality.py":  "e4fb34c83f6d4b0e0d8e8e5e05059a99f008bf4cbf726875826774e8b640dbbe",
		}}
	if registration.protocol == pqORBCurrentWindow.protocol {
		r.ProducerSourceSHA256 = map[string]string{
			"experiment_queue.py":     "ab4a745dd126602c2b7fff40d818053b58d6feec244f438f628fa413f20689bb",
			"lab_supervisor.py":       "68297f86d79e7f5e9c7847036a27aca93512591ca02daabb9e2ba49d82dd4645",
			"native_market_inputs.py": "354e949713ed8aa0b68f5df40e05819e9ab8c140c49b17027b249c9618bba849",
			"prospective_inputs.py":   "22195a4de71920bc43d454505c40f2c2208f60c8bcb4d6fb5abb93ea70e87f99",
			"prospective_quality.py":  "3b1f787eae3a0e84bdc574f8d36916d96e44921413a56fcee0188c25be84ddbc",
		}
	}
	for _, day := range registration.completedDates(at.UTC().Format(time.DateOnly)) {
		checked, evidence, input, source := r.ObservedAt, r.EvidenceID, r.InputSetID, registration.sourceID
		r.Days = append(r.Days, pqDay{Day: day, Status: "WAITING_FOR_CAPTURE", Jobs: &pqJobs{Pending: 3}, Symbols: []pqSymbol{}, PreopenMetadata: "NOT_CHECKED", CheckedAt: &checked, EvidenceID: &evidence, InputSetID: &input, SourceID: &source})
	}
	r.EligibleDays = len(r.Days)
	r.PendingDays = len(r.Days)
	if r.EligibleDays > 0 {
		r.Status = "OBSERVING_REGISTERED_DATES"
		r.ProcessedDay = &r.Days[0].Day
	}
	return r
}
func pqObserved(row *pqDay) {
	witnesses := 3
	row.Status = "OBSERVED_WINDOW_ONLY"
	row.Jobs = &pqJobs{Captured: 3}
	row.PreopenMetadata = "OBSERVED_PREOPEN"
	row.MetadataWitnesses = &witnesses
	for _, symbol := range []string{"SBER", "GAZP", "LKOH"} {
		row.Symbols = append(row.Symbols, pqSymbol{Ticker: symbol, Rows: 520, DeclaredWindowMinutes: 520, ObservedDeclaredMinutes: 520, DeclaredWindowObserved: true})
	}
}
func pqTestRaw(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func pqWrite(t *testing.T, root string, raw []byte) {
	t.Helper()
	pqWriteWindow(t, root, pqArchivedWindow, raw)
}

func pqWriteWindow(t *testing.T, root string, registration pqRegistration, raw []byte) {
	t.Helper()
	path := filepath.Join(root, registration.reportPath)
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestResearchProspectiveQualityCurrentWindowDoesNotFillCalendarGap(t *testing.T) {
	registration := pqORBCurrentWindow
	dayEnd := time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC)
	waiting := pqFixtureFor(dayEnd, registration)
	if waiting.EligibleDays != 0 {
		t.Fatal("counted the first date before the capture boundary")
	}
	at := time.Date(2027, 1, 12, 12, 0, 0, 0, time.UTC)
	report := pqFixtureFor(at, registration)
	if len(report.Days) != 21 || report.Days[19].Day != "2026-12-25" || report.Days[20].Day != "2027-01-11" ||
		len(registration.completedDates("2027-01-23")) != 30 {
		t.Fatalf("capture calendar differs: %d completed", len(report.Days))
	}
	pqObserved(&report.Days[20])
	report.CheckedDays++
	report.PendingDays--
	if _, err := decodeProspectiveQuality(pqTestRaw(t, report), at, registration); err != nil {
		t.Fatal(err)
	}
	report.Days[20].Day = "2027-01-05"
	if _, err := decodeProspectiveQuality(pqTestRaw(t, report), at, registration); err == nil {
		t.Fatal("an unregistered January date entered the review")
	}

	root := t.TempDir()
	handler := researchConsoleHandler(researchConsoleDashboard(root))
	now := time.Now().UTC()
	archive := pqFixture(now)
	current := pqFixtureFor(now, registration)
	pqWrite(t, root, pqTestRaw(t, archive))
	get := func(query string, want int, first string) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/research/prospective-quality"+query, nil))
		var view pqView
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), &view) != nil {
			t.Fatalf("unexpected quality response %d %s", w.Code, w.Body.String())
		}
		if first == "" && view.Available || first != "" && (view.Report == nil || view.Report.FirstDeclaredDay != first) {
			t.Fatalf("received a report for the wrong window: %+v", view)
		}
	}
	get("?window=orb-current", http.StatusServiceUnavailable, "")
	pqWriteWindow(t, root, registration, pqTestRaw(t, current))
	get("?window=orb-current", http.StatusOK, "2026-11-30")
	get("", http.StatusOK, "2026-11-12")
	pqWriteWindow(t, root, registration, pqTestRaw(t, archive))
	get("?window=orb-current", http.StatusServiceUnavailable, "")
}

func TestProspectiveQualityPythonAndLegacySourceIDs(t *testing.T) {
	at := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	report := pqFixture(at)
	// Taken from the Python publisher's checked day, independent of pqSourceID.
	id := "1c358d89c00d90ebd731323ca19bd806b020a83fddcce0d4b046c2fb2ed93ecf"
	if pqSourceID(report.ProducerSourceSHA256) != id {
		t.Fatal("source digest differs from Python compact JSON")
	}
	report.Days[0].SourceID = &id
	legacy := pqLegacyProducerSourceID
	report.Days[1].SourceID = &legacy
	if _, err := decodeProspectiveQuality(pqTestRaw(t, report), at, pqArchivedWindow); err != nil {
		t.Fatal(err)
	}
	report.ProducerSourceSHA256["lab_supervisor.py"] = strings.Repeat("0", 64)
	if _, err := decodeProspectiveQuality(pqTestRaw(t, report), at, pqArchivedWindow); err == nil {
		t.Fatal("unrecognized producer accepted")
	}
}

func TestResearchProspectiveQualityCompletedDatesAndCaches(t *testing.T) {
	at := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	r := pqFixture(at)
	pqObserved(&r.Days[0])
	r.CheckedDays = 1
	r.PendingDays--
	if _, err := decodeProspectiveQuality(pqTestRaw(t, r), at, pqArchivedWindow); err != nil {
		t.Fatal(err)
	}
	if r.EligibleDays != 2 || len(pqArchivedWindow.completedDates("2026-12-24")) != 30 {
		t.Fatal("registered dates differ")
	}
	// A cached summary may be older than the current processed date. Its
	// own timestamp stays visible; current inputSetID must not cover it.
	r.ProcessedDay = &r.Days[1].Day
	older := at.Add(-time.Hour).Format(time.RFC3339Nano)
	r.Days[0].CheckedAt = &older
	other := strings.Repeat("c", 64)
	r.Days[0].InputSetID = &other
	if _, err := decodeProspectiveQuality(pqTestRaw(t, r), at, pqArchivedWindow); err != nil {
		t.Fatal(err)
	}
	r.Days[0].Status = "DATA_REVIEW_REQUIRED"
	r.Days[0].PreopenMetadata = "REVIEW_REQUIRED"
	r.Days[0].MetadataWitnesses = nil
	reason := "QUOTE_LEDGER_UNAVAILABLE"
	r.Days[0].Reason = &reason
	r.CheckedDays--
	r.ReviewDays++
	r.Status = "DATA_REVIEW_REQUIRED"
	if _, err := decodeProspectiveQuality(pqTestRaw(t, r), at, pqArchivedWindow); err != nil {
		t.Fatal(err)
	}
}

func TestResearchProspectiveQualityRejectsAmbiguousAndFalseEvidence(t *testing.T) {
	at := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	for _, name := range []string{"missing-flag", "null-counter", "unknown", "alias", "source", "clock", "total", "day", "row-flag", "row-missing-flag", "cache-clock", "source-id", "processed-id", "not-checked", "partial-observed", "null-symbols", "negative-gap", "unknown-reason", "failure-view"} {
		t.Run(name, func(t *testing.T) {
			r := pqFixture(at)
			pqObserved(&r.Days[0])
			r.CheckedDays++
			r.PendingDays--
			var value map[string]any
			if err := json.Unmarshal(pqTestRaw(t, r), &value); err != nil {
				t.Fatal(err)
			}
			day := value["days"].([]any)[0].(map[string]any)
			switch name {
			case "missing-flag":
				delete(value, "trainingEligible")
			case "null-counter":
				value["checkedDays"] = nil
			case "unknown":
				value["buy"] = true
			case "alias":
				value["ExecutionAuthorized"] = false
			case "source":
				value["capturePolicySHA256"] = strings.Repeat("a", 64)
			case "clock":
				value["observedAt"] = at.Add(time.Second).Format(time.RFC3339Nano)
			case "total":
				value["pendingDays"] = 0
			case "day":
				day["day"] = "2026-11-11"
			case "row-flag":
				day["sessionCoverageAttested"] = true
			case "row-missing-flag":
				delete(day, "liveApproved")
			case "cache-clock":
				day["checkedAt"] = at.Add(time.Second).Format(time.RFC3339Nano)
			case "source-id":
				day["sourceID"] = strings.Repeat("a", 64)
			case "processed-id":
				day["inputSetID"] = strings.Repeat("c", 64)
			case "not-checked":
				day["status"] = "NOT_CHECKED_YET"
			case "partial-observed":
				day["symbols"] = day["symbols"].([]any)[:2]
			case "null-symbols":
				day["symbols"] = nil
			case "negative-gap":
				day["symbols"].([]any)[0].(map[string]any)["missingOutsideDeclaredMinutes"] = -1
			case "unknown-reason":
				day["reason"] = "arbitrary source text"
			case "failure-view":
				value = map[string]any{"schema": "prospective-data-quality-v1", "status": "INPUT_REVIEW_REQUIRED", "checkedDays": nil}
			}
			if _, err := decodeProspectiveQuality(pqTestRaw(t, value), at, pqArchivedWindow); err == nil {
				t.Fatal("invalid quality accepted")
			}
		})
	}
}

func TestResearchProspectiveQualityAPIReadOnlyAndUnavailable(t *testing.T) {
	engine, broker := inspectionEngine(t)
	root := t.TempDir()
	d := &dashboard{eng: engine, br: broker, researchRoot: root}
	for _, h := range []http.Handler{http.HandlerFunc(d.apiResearchProspectiveQualityHandler), researchConsoleHandler(d)} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, "/api/research/prospective-quality", nil))
			if method != http.MethodGet {
				if w.Code != 405 {
					t.Fatal(method, w.Code)
				}
				continue
			}
			var value pqView
			if w.Code != 503 || json.Unmarshal(w.Body.Bytes(), &value) != nil || value.Report != nil || value.Stale != nil || value.Available || !value.ReadOnly || value.Status != "UNKNOWN" {
				t.Fatal(w.Code, w.Body.String())
			}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/research/prospective-quality?path=other", nil))
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
	if broker.reads != 0 || len(broker.requests) != 0 {
		t.Fatal("quality endpoint touched broker")
	}
}

func TestResearchProspectiveQualityRejectsJobCounterOverflow(t *testing.T) {
	at := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	r := pqFixture(at)
	row := &r.Days[1]
	row.Status = "DATA_REVIEW_REQUIRED"
	reason := "CAPTURE_FAILED_OR_UNAVAILABLE"
	row.Reason = &reason
	maximum := int(^uint(0) >> 1)
	row.Jobs = &pqJobs{Failed: maximum, Unavailable: maximum, Pending: 5}
	r.Status = "DATA_REVIEW_REQUIRED"
	r.ReviewDays, r.PendingDays = 1, 1
	if _, err := decodeProspectiveQuality(pqTestRaw(t, r), at, pqArchivedWindow); err == nil {
		t.Fatal("overflowing job counters accepted")
	}
}

func TestResearchProspectiveQualityAPIFreshStaleAndUnsafeFiles(t *testing.T) {
	root := t.TempDir()
	h := researchConsoleHandler(researchConsoleDashboard(root))
	at := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	for _, delta := range []time.Duration{0, -615 * time.Second, -616 * time.Second} {
		r := pqFixture(at.Add(delta))
		raw := pqTestRaw(t, r)
		// Direct decoder verifies a deterministic clock boundary; the actual
		// API uses its current clock and marks older observations stale.
		if _, err := decodeProspectiveQuality(raw, at, pqArchivedWindow); err != nil {
			t.Fatal(err)
		}
		fixed := pqSavedView(raw, at, pqArchivedWindow)
		if fixed.Stale == nil || *fixed.Stale != (delta < -615*time.Second) {
			t.Fatal("freshness boundary", delta)
		}
		pqWrite(t, root, raw)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/research/prospective-quality", nil))
		var v pqView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || !v.Available || v.Report == nil || v.Stale == nil || v.ReportSHA256 == nil || *v.ReportSHA256 != qualityHash(raw) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, raw := range [][]byte{[]byte(`{"schema":"prospective-data-quality-v1","checkedDays":null}`), []byte(strings.Repeat(" ", 512<<10+1))} {
		pqWrite(t, root, raw)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/research/prospective-quality", nil))
		if w.Code != 503 {
			t.Fatal(w.Code)
		}
	}
	status := filepath.Join(root, "research/prospective-quality/status.json")
	if err := os.Remove(status); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "absent"), status); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/research/prospective-quality", nil))
	if w.Code != 503 {
		t.Fatal("symlink accepted", w.Code)
	}
}

func TestResearchProspectiveQualityActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_PQ_NODE"), os.Getenv("TRADERTIP_PQ_BROWSER"), os.Getenv("TRADERTIP_PQ_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated prospective-quality browser required")
	}
	clock := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	var mode atomic.Int32
	h := researchConsoleHandler(researchConsoleDashboard(t.TempDir()))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/__fixture/mode" {
			modes := map[string]int32{"waiting": 0, "populated": 1, "review": 2, "stale": 3, "offline": 4, "malformed": 5, "authority": 6, "hang": 7, "null": 8}
			value, ok := modes[r.URL.Query().Get("value")]
			if !ok {
				http.Error(w, "fixture mode", 400)
				return
			}
			mode.Store(value)
			w.WriteHeader(204)
			return
		}
		if r.URL.Path != "/api/research/prospective-quality" || r.URL.RawQuery != "window=orb-current" {
			h.ServeHTTP(w, r)
			return
		}
		noStore(w)
		w.Header().Set("Content-Type", "application/json")
		m := mode.Load()
		if m == 4 {
			http.Error(w, "fixture unavailable", 503)
			return
		}
		if m == 5 {
			w.Write([]byte(`{"status":"WAITING_FOR_COMPLETED_DATE"}`))
			return
		}
		if m == 7 {
			<-r.Context().Done()
			return
		}
		at := clock
		if m == 0 {
			at = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
		}
		rawReport := pqFixtureFor(at, pqORBCurrentWindow)
		if m != 0 {
			pqObserved(&rawReport.Days[0])
			rawReport.CheckedDays++
			rawReport.PendingDays--
		}
		if m == 2 {
			row := &rawReport.Days[0]
			row.Status = "DATA_REVIEW_REQUIRED"
			reason := "DECLARED_WINDOW_MINUTE_GAP"
			row.Reason = &reason
			row.PreopenMetadata = "NOT_CHECKED"
			row.MetadataWitnesses = nil
			row.Symbols[0].ObservedDeclaredMinutes--
			row.Symbols[0].MissingDeclaredMinutes++
			row.Symbols[0].DeclaredWindowObserved = false
			rawReport.Status = "DATA_REVIEW_REQUIRED"
			rawReport.CheckedDays--
			rawReport.ReviewDays++
		}
		if _, err := decodeProspectiveQuality(pqTestRaw(t, rawReport), clock, pqORBCurrentWindow); err != nil {
			http.Error(w, "invalid test fixture", 500)
			return
		}
		stale := m == 3
		digest := qualityHash(pqTestRaw(t, rawReport))
		view := pqView{Schema: "prospective-quality-view-v1", ReadOnly: true, Available: true, Status: rawReport.Status, Stale: &stale, StaleAfterSeconds: pqStaleSeconds, Report: &rawReport, ReportSHA256: &digest}
		if m == 6 {
			view.Report.ExecutionAuthorized = true
		}
		if m == 8 {
			view.Report = nil
		}
		_ = json.NewEncoder(w).Encode(view)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	log, err := cmd.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Status string
		Checks []string
	}
	raw, err := os.ReadFile(filepath.Join(output, "result.json"))
	if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Status != "PASS_PROSPECTIVE_QUALITY_BROWSER" || len(receipt.Checks) < 12 {
		t.Fatal("incomplete prospective quality browser", err)
	}
}
