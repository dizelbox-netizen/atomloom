package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestBehaviorRuntimeAPIIsReadOnlyAndNeverAuthorizesExecution(t *testing.T) {
	// Use a completed historical context. The API uses the wall clock and must
	// expire it without changing the sealed observation stored by the engine.
	local := time.Now().In(mskZone)
	at := time.Date(local.Year(), local.Month(), local.Day()-1, 11, 0, 0, 0, mskZone)
	e, evidence := behaviorReadyEngine(t, at)
	d := &dashboard{eng: e}
	w := httptest.NewRecorder()
	d.apiBehaviorRuntimeHandler(w, httptest.NewRequest(http.MethodGet, "/api/behavior/runtime", nil))
	var out struct {
		Enabled             bool
		Status              string
		ExecutionAuthorized bool
		Records             []behaviorRuntime
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Enabled || out.Status != "RESEARCH_ONLY" || out.ExecutionAuthorized || len(out.Records) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	if out.Records[0].Status != "CONTEXT_BLOCKED" || out.Records[0].Issue != "behavior_context_expired" || out.Records[0].Evidence != nil {
		t.Fatal("API reissued historical context as current", out.Records[0])
	}
	stored := e.behaviorRuntimeAt(at)[0].Evidence
	if stored == nil || stored.ID != evidence.ID || stored.Validate() != nil {
		t.Fatal("read-only API changed the original context")
	}
	w = httptest.NewRecorder()
	d.apiBehaviorRuntimeHandler(w, httptest.NewRequest(http.MethodPost, "/api/behavior/runtime", nil))
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != http.MethodGet {
		t.Fatal("write accepted")
	}
	w = httptest.NewRecorder()
	(&dashboard{}).apiBehaviorRuntimeHandler(w, httptest.NewRequest(http.MethodGet, "/api/behavior/runtime", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatal("missing engine looks available")
	}
}

func TestBehaviorRuntimePreparationRejectsQuoteWithoutOriginalContext(t *testing.T) {
	at := behNow()
	e, b := behaviorReadyEngine(t, at)
	q := clientFreshnessQuote(at)
	q.Ticker = "SBER"
	p := prepList([]Quote{q}, 10000, e, at)
	if len(p) != 1 || p[0].Ready || p[0].BuyBudget != 0 || len(p[0].Gates) != 1 || p[0].Gates[0].Name != "behavior_context" {
		t.Fatal("unbound quote advertised as ready", p)
	}
	q.BehaviorStateID = b.StateID
	inputs := e.entryDecisionInputs([]Quote{q}, at, nil)
	acts := []Action{{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}}
	attachEntryDecisions(acts, map[string]int{}, inputs)
	if len(inputs) != 1 || acts[0].EntryDecision == nil || acts[0].EntryDecision.Behavior == nil || acts[0].EntryDecision.Behavior.StateID != b.StateID {
		t.Fatal("original behavior evidence did not reach the action")
	}
}

func TestBehaviorRuntimeMoscowDayBoundaryRequiresCompletedCurrentDayBar(t *testing.T) {
	// In the first five minutes of the Moscow day a just-closed 5m bar still
	// began yesterday. A ready-context fixture must not bypass this protection.
	for _, tc := range []struct {
		name  string
		at    time.Time
		issue string
	}{
		{"before_moscow_midnight", time.Date(2026, 11, 4, 20, 59, 0, 0, time.UTC), ""},
		{"at_moscow_midnight", time.Date(2026, 11, 4, 21, 0, 0, 0, time.UTC), "behavior_current_day_or_history_missing"},
		{"before_first_closed_bar", time.Date(2026, 11, 4, 21, 4, 59, 999999999, time.UTC), "behavior_current_day_or_history_missing"},
		{"first_closed_current_day_bar", time.Date(2026, 11, 4, 21, 5, 0, 0, time.UTC), ""},
		{"after_utc_midnight", time.Date(2026, 11, 5, 0, 4, 0, 0, time.UTC), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bars := behaviorFixtureBars(tc.at, 2, 100)
			_, days, end, _, issue := causalBehaviorDayCtx(bars, tc.at, 5)
			if issue != tc.issue {
				t.Fatalf("got %q, want %q", issue, tc.issue)
			}
			if issue == "" && (days != 2 || !end.Equal(tc.at)) {
				t.Fatal("accepted context lost its causal coverage", days, end)
			}
		})
	}
}

func TestBehaviorRuntimeWorkingOrderRetainsEvidenceButCannotRestartPermission(t *testing.T) {
	at := behNow()
	e, b := behaviorReadyEngine(t, at)
	a := behaviorBoundAction(t, b)
	p := PendingOrder{Ticker: "SBER", IsBuy: true, Shares: 1, OrderID: "test-order", Status: statusWorking, EntryDecision: a.EntryDecision}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var restored PendingOrder
	if json.Unmarshal(raw, &restored) != nil || restored.EntryDecision.Behavior.ID != b.ID {
		t.Fatal("pending evidence lost")
	}
	e.mu.Lock()
	expired := e.workingEntryCancellationReasonLocked(&restored, at, nil) != ""
	e.mu.Unlock()
	if expired {
		t.Fatal("valid original context expired prematurely")
	}
	fresh := recoveryEngine(t, "", &fakeBroker{}, nil)
	fresh.SetBehavior(e.cfg.Behavior)
	fresh.mu.Lock()
	expired = fresh.workingEntryCancellationReasonLocked(&restored, at, nil) != ""
	fresh.mu.Unlock()
	if !expired {
		t.Fatal("persisted context restored entry authority without a current observation")
	}
	copied := trades.CopyEntryDecision(restored.EntryDecision)
	copied.Behavior.PassportID = "changed"
	if copied.Validate() == nil {
		t.Fatal("persisted context mutation undetected")
	}
}
