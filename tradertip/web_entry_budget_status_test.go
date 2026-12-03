package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func TestDashboardWaitsForCurrentBudgetAfterMidnight(t *testing.T) {
	now := time.Now().In(risk.MSK)
	yesterday := now.AddDate(0, 0, -1).Format(time.DateOnly)
	e := proactiveBudgetFixture(t, "")
	e.cfg.Proactive = proactive.New(e.cfg.Proactive.Config())
	closed := proactive.BudgetState{Version: 1, Date: yesterday, Entries: 1, PnL: -55}
	if err := e.cfg.Proactive.RestoreBudget(&closed, yesterday); err != nil {
		t.Fatal(err)
	}
	e.cfg.Proactive.SetSessionBudget(yesterday, .005, 10000)
	d := &dashboard{eng: e, tuneDataDir: t.TempDir()}
	status := d.executionStatusAt(now)
	code, reason := e.agentEntryAdmissionPreview(Action{Ticker: "A", IsBuy: true}, false, now)
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/proactive/state", nil))
	var panel proactiveStateResp
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &panel) != nil {
		t.Fatalf("budget status unavailable: %d", w.Code)
	}
	if reason == "" || reason == "лимит сделок дня" || reason == "бюджет дня исчерпан" || code != "proactive_budget" ||
		status.ProactiveBudgetReason != reason || panel.Live.BudgetReason != reason || panel.Live.Budget != nil ||
		!slices.Contains(status.Restrictions, localExecutionRestriction{"*", "PROACTIVE_BUDGET_BLOCKED"}) {
		t.Fatalf("inconsistent current-session status after rollover: execution=%+v proactive=%+v precheck=%s %q",
			status, panel.Live, code, reason)
	}
	if got := e.cfg.Proactive.BudgetState(); got != closed {
		t.Fatalf("a status read changed stored accounting: %+v", got)
	}
	today := now.Format(time.DateOnly)
	e.cfg.Proactive.BeginSession(today)
	if got := d.executionStatusAt(now); !strings.Contains(got.ProactiveBudgetReason, "оценки капитала") {
		t.Fatalf("new session without confirmed equity should still wait: %+v", got)
	}
	e.cfg.Proactive.SetSessionBudget(today, .005, 10000)
	if got := d.executionStatusAt(now); got.ProactiveBudgetReason != "" {
		t.Fatalf("new valuation did not clear the waiting status: %+v", got)
	}
}

func TestPreparationAndPrecheckRespectProactiveBudget(t *testing.T) {
	now := time.Now().In(risk.MSK)
	e := proactiveBudgetFixture(t, "")
	if err := e.cfg.Proactive.RestoreBudget(nil, now.Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
	before, reason := e.cfg.Proactive.BudgetStatus()
	for _, tc := range []struct {
		name   string
		signal strategy.Signal
		held   int
		entry  bool
	}{
		{"open", strategy.Buy, 0, true}, {"increase", strategy.Buy, 10, true},
		{"short intent", strategy.Sell, 0, true}, {"increase short", strategy.Sell, -10, true},
		{"reduce", strategy.Sell, 10, false}, {"cover", strategy.Buy, -10, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := clientFreshnessQuote(now)
			q.Signal, q.Held, q.BuyBudget = tc.signal, tc.held, 10000
			row := prepList([]Quote{q}, 10000, e, now)[0]
			code, detail := e.agentEntryAdmissionPreview(Action{Ticker: q.Ticker, IsBuy: q.Signal == strategy.Buy}, !tc.entry, now)
			if tc.entry {
				if row.Ready || row.EnterOK || row.BuyBudget != 0 || row.ShortBudget != 0 || row.Action != "—" ||
					len(row.Gates) != 1 || row.Gates[0].Detail != reason || code != "proactive_budget" || detail == "" {
					t.Errorf("budget hold missing in preparation or precheck: %+v / %s %s", row, code, detail)
				}
			} else if code != "not_applicable_reduction" || detail != "" || row.Stage == "Проактивный бюджет закрыл вход" {
				t.Error("entry budget suppressed a reduction", row, code, detail)
			}
		})
	}
	if e.cfg.Proactive.BudgetState() != before {
		t.Fatal("preparation altered the budget")
	}
}

func TestDashboardExplainsCurrentProactiveBudgetWithoutChangingIt(t *testing.T) {
	now := time.Now().In(risk.MSK)
	day := now.Format("2006-01-02")
	for _, tc := range []struct {
		name    string
		budget  proactive.BudgetState
		blocked bool
	}{
		{"missing history", proactive.BudgetState{Version: 1, Date: day, Unknown: true}, true},
		{"quota reached", proactive.BudgetState{Version: 1, Date: day, Entries: 1}, true},
		{"loss reached", proactive.BudgetState{Version: 1, Date: day, PnL: -55}, true},
		{"available", proactive.BudgetState{Version: 1, Date: day}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := proactiveBudgetFixture(t, "")
			controller := e.cfg.Proactive
			if err := controller.RestoreBudget(&tc.budget, day); err != nil {
				t.Fatal(err)
			}
			d := &dashboard{eng: e}
			before, reason := controller.BudgetStatus()
			if (reason != "") != tc.blocked {
				t.Fatal("unexpected fixture", before, reason)
			}
			status := d.executionStatus()
			hold := localExecutionRestriction{"*", "PROACTIVE_BUDGET_BLOCKED"}
			if slices.Contains(status.Restrictions, hold) != tc.blocked || status.ExecutionAuthorized || status.ProactiveBudgetReason != reason {
				t.Errorf("incorrect execution restrictions %v", status)
			}
			for _, open := range []bool{false, true} {
				notice := tradeStatusObserved(e, open, cycleObservation{}, now)
				if strings.Contains(notice, "Проактивный бюджет") != tc.blocked || tc.blocked && !strings.Contains(notice, reason) {
					t.Errorf("marketOpen=%v, cause missing or incorrect in %q", open, notice)
				}
				if !open && !strings.HasPrefix(notice, "Движок ожидает начала своего торгового окна") {
					t.Error("lost session state", notice)
				}
			}
			if yesterday := tradeStatusObserved(e, true, cycleObservation{}, now.AddDate(0, 0, -1)); !strings.Contains(yesterday, "дата учёта") {
				t.Error("future budget not reported", yesterday)
			}
			tomorrow := tradeStatusObserved(e, true, cycleObservation{}, now.AddDate(0, 0, 1))
			if !strings.Contains(tomorrow, "текущую дату ожидает сверки") ||
				reason != "" && strings.Contains(tomorrow, reason) || controller.BudgetState() != before {
				t.Errorf("status carried over a past restriction or advanced the budget: %s", tomorrow)
			}
		})
	}
}
