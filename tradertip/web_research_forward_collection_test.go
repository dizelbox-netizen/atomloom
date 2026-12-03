package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestResearchForwardCollection(t *testing.T) {
	receipt := func(at, state string, count int, current json.RawMessage) map[string]any {
		return map[string]any{
			"schema": "registered-forward-collector-v1", "observedAt": at, "state": state,
			"indexedDays": count, "executionAuthorized": false, "current": current,
		}
	}
	write := func(t *testing.T, dir, name string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	parse := func(raw string) time.Time {
		at, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}

	t.Run("before_start", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, forwardCollectionDir)
		write(t, dir, "status.json", receipt("2026-12-02T20:58:00Z", "awaiting-start", 0, json.RawMessage(`{}`)))
		view := readForwardCollection(root, parse("2026-12-02T20:59:00Z"))
		if view.Phase != "awaiting-start" || view.Collector != "available" || view.Index != "awaiting-start" ||
			view.Coverage == nil || *view.Coverage != (forwardDayCounts{}) || view.CalendarDays != 88 {
			t.Fatalf("wrong starting coverage: %+v", view)
		}
		view = readForwardCollection(root, parse("2026-12-02T21:00:00Z"))
		if view.Phase != "collecting" || view.Index != "missing" || view.Coverage != nil {
			t.Fatalf("wrong coverage at start: %+v", view)
		}
	})

	t.Run("collecting_sanitized", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, forwardCollectionDir)
		write(t, dir, "status.json", receipt("2026-12-06T16:28:00Z", "collecting", 1, json.RawMessage(`{
			"2026-12-06":{
				"retainedPublications":1,"classification":"session_missing_inputs",
				"morning":{"state":"point_in_time_inputs_missing","missing":["daily","terms.json","PRIVATE"]},
				"missing":["decisionSHA256","termsSHA256","tapeSHA256"],
				"core":{"state":"retry","reason":"PRIVATE","attempt":"PRIVATE"},
				"classificationIssue":"PRIVATE","prices":[123.98]
			},
			"2026-12-05":{"classification":"session_missing_inputs"}
		}`)))
		write(t, dir, "index.json", json.RawMessage(`{"schema":"registered-forward-market-index-v1","days":{
			"2026-12-04":{"status":"session","tapeSHA256":"PRIVATE"},"2026-12-05":{"status":"closed"}
		}}`))
		now := parse("2026-12-06T16:30:00Z")
		view := readForwardCollection(root, now)
		if view.Phase != "collecting" || view.Collector != "available" || view.Index != "available" ||
			view.Coverage == nil || *view.Coverage != (forwardDayCounts{Sessions: 1, Closed: 1}) || len(view.Diagnostics) != 1 {
			t.Fatalf("wrong collecting state: %+v", view)
		}
		row := view.Diagnostics[0]
		if row.Date != "2026-12-06" || row.Classification != "session_missing_inputs" ||
			row.Publications == nil || *row.Publications != 1 ||
			!reflect.DeepEqual(row.MissingInputs, []string{"terms", "daily", "decision", "tape"}) ||
			!reflect.DeepEqual(row.Retrying, []string{"tape"}) {
			t.Fatalf("wrong day diagnostic: %+v", row)
		}
		raw, err := json.Marshal(view)
		if err != nil || strings.Contains(string(raw), "PRIVATE") || strings.Contains(string(raw), "123.98") ||
			strings.Contains(string(raw), "SHA256") {
			t.Fatalf("raw evidence leaked: %s (%v)", raw, err)
		}
		stale := readForwardCollection(root, now.Add(time.Hour))
		if stale.Collector != "stale" || stale.ObservedAt == nil || stale.Coverage == nil {
			t.Fatalf("lost last receipt: %+v", stale)
		}
	})

	t.Run("invalid_or_missing", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, forwardCollectionDir)
		now := parse("2027-02-28T21:00:00Z")
		missing := readForwardCollection(root, now)
		if missing.Phase != "ready-for-validation" || missing.Collector != "missing" ||
			missing.Index != "missing" || missing.Coverage != nil {
			t.Fatalf("wrong missing state: %+v", missing)
		}
		for _, invalid := range []string{
			`{"schema":"registered-forward-market-index-v1","days":{"2027-02-29":{"status":"session"}}}`,
			`{"schema":"registered-forward-market-index-v1","days":{"2027-02-28":{"status":"open"}}}`,
			`{"schema":"registered-forward-market-index-v1","days":{},"days":{}}`,
			`{"schema":"registered-forward-market-index-v1","days":null}`,
		} {
			write(t, dir, "index.json", json.RawMessage(invalid))
			view := readForwardCollection(root, now)
			if view.Index != "invalid" || view.Coverage != nil {
				t.Fatalf("accepted index %s: %+v", invalid, view)
			}
		}
		bad := receipt("2027-02-28T20:58:00Z", "collecting", 0, json.RawMessage(`{}`))
		bad["executionAuthorized"] = true
		write(t, dir, "status.json", bad)
		invalid := readForwardCollection(root, now)
		if invalid.Collector != "invalid" || invalid.ObservedAt != nil {
			t.Fatalf("accepted unauthorized receipt: %+v", invalid)
		}
	})
}

func TestResearchForwardCollectionHTTP(t *testing.T) {
	d := &dashboard{researchReportPath: filepath.Join(t.TempDir(), "research", "absent.json")}
	mux := d.handler()
	path := "/api/research/forward-collection"
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, path, http.StatusOK},
		{http.MethodPost, path, http.StatusMethodNotAllowed},
		{http.MethodGet, path + "?day=2026-12-03", http.StatusBadRequest},
		{http.MethodGet, "/api/research", http.StatusServiceUnavailable},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body)
		}
		if tc.status == http.StatusOK && !bytes.Contains(w.Body.Bytes(), []byte(`"collector":"missing"`)) {
			t.Fatalf("expected independent collection response: %s", w.Body)
		}
		if tc.status == http.StatusMethodNotAllowed && w.Header().Get("Allow") != http.MethodGet {
			t.Fatal("method restriction missing")
		}
	}
}
