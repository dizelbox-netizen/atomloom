package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTradeStatusExplainsUnresolvedSubmission(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.uncertainExecutionLocked("A", "client-id")
	status := tradeStatus(e, true)
	if !strings.Contains(status, "сверк") || strings.Contains(status, "автоторговля готова") {
		t.Fatalf("unresolved order advertised as ready: %s", status)
	}
}

func TestSubmissionInspectionAPIIsReadOnlyAndNeverAdvertisesResume(t *testing.T) {
	e, b := inspectionEngine(t)
	d := &dashboard{eng: e, br: b}
	w := httptest.NewRecorder()
	d.apiSubmissionInspectionHandler(w, httptest.NewRequest(http.MethodPost, "/api/reconciliation/submissions", nil))
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET" || b.reads != 0 {
		t.Fatal("mutation method accepted")
	}
	w = httptest.NewRecorder()
	d.apiSubmissionInspectionHandler(w, httptest.NewRequest(http.MethodGet, "/api/reconciliation/submissions", nil))
	var report submissionInspection
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &report) != nil || !report.ReadOnly || !report.RequiresReconciliation || len(report.Items) != 1 || report.Items[0].Status != "observed_requires_review" {
		t.Fatalf("bad diagnostic response, status %d", w.Code)
	}
	observation := report.Items[0].Observation
	if observation == nil || observation.AccountID != "" || strings.Contains(w.Body.String(), b.SelectedAccountID()) {
		t.Fatal("diagnostic response exposed broker identity or lost order evidence")
	}
	original, err := e.InspectSubmissions(context.Background(), 0)
	if err != nil || len(original.Items) != 1 || original.Items[0].Observation == nil ||
		original.Items[0].Observation.AccountID != b.SelectedAccountID() ||
		original.Items[0].Observation.Order.FilledShares != observation.Order.FilledShares {
		t.Fatal("inconsistent evidence after read")
	}
	if w.Header().Get("Cache-Control") != "no-store" || len(b.requests) != 0 || !e.uncertainTickers["A"] {
		t.Fatal("diagnostic read changed execution")
	}
}

func TestSubmissionInspectionAPIFailuresDoNotReturnPartialSuccess(t *testing.T) {
	for _, kind := range []string{"no engine", "no journal path", "busy", "corrupt"} {
		t.Run(kind, func(t *testing.T) {
			e, b := inspectionEngine(t)
			d := &dashboard{eng: e, br: b}
			want := http.StatusServiceUnavailable
			switch kind {
			case "no engine":
				d.eng = nil
			case "no journal path":
				e.statePath = ""
			case "busy":
				e.orderMu.Lock()
				defer e.orderMu.Unlock()
				want = http.StatusConflict
			case "corrupt":
				if err := appendAccountingJSON(e.statePath+".submissions.jsonl", map[string]string{"bad": "private details"}); err != nil {
					t.Fatal(err)
				}
			}
			w := httptest.NewRecorder()
			d.apiSubmissionInspectionHandler(w, httptest.NewRequest(http.MethodGet, "/api/reconciliation/submissions", nil))
			var body map[string]any
			if w.Code != want || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["requiresReconciliation"] != true || body["items"] != nil || strings.Contains(w.Body.String(), "private details") || b.reads != 0 {
				t.Fatalf("partial failure leaked: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestSubmissionInspectionAPIRejectsInvalidPagingAndConcurrentProbe(t *testing.T) {
	e, b := inspectionEngine(t)
	d := &dashboard{eng: e, br: b}
	for _, offset := range []string{"-1", "bad", "999999999999999999999999", "2"} {
		w := httptest.NewRecorder()
		d.apiSubmissionInspectionHandler(w, httptest.NewRequest(http.MethodGet, "/api/reconciliation/submissions?offset="+offset, nil))
		if w.Code != http.StatusBadRequest || b.reads != 0 {
			t.Fatalf("invalid page caused lookup: %d", w.Code)
		}
	}
	d.submissionInspectionMu.Lock()
	defer d.submissionInspectionMu.Unlock()
	w := httptest.NewRecorder()
	d.apiSubmissionInspectionHandler(w, httptest.NewRequest(http.MethodGet, "/api/reconciliation/submissions", nil))
	if w.Code != http.StatusConflict || b.reads != 0 {
		t.Fatal("concurrent diagnostic allowed")
	}
}
