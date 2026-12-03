package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

func TestTuneFinancialIntakeMatchesSelectedAccount(t *testing.T) {
	for _, discrepancy := range []string{"", "foreign trade", "changed outcome"} {
		t.Run("discrepancy="+discrepancy, func(t *testing.T) {
			dir := t.TempDir()
			store, err := trades.NewStore(filepath.Join(dir, "history"))
			if err != nil {
				t.Fatal(err)
			}
			provider, err := tune.NewLiveProvider(dir, tune.ModeObserve, false)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(provider.Close)
			at := time.Now().Add(-time.Second)
			counted := admittedLearningTrade("counted", -34, at)
			outside := admittedLearningTrade("outside", 15, at)
			excluded := admittedLearningTrade("excluded", 50, at)
			excluded.EntryDecisionIssue = "unverified source"
			for _, row := range []trades.Trade{counted, outside, excluded} {
				if err := store.Add(row); err != nil {
					t.Fatal(err)
				}
			}
			if discrepancy == "foreign trade" {
				counted = admittedLearningTrade("foreign", -34, at)
			} else if discrepancy == "changed outcome" {
				counted = admittedLearningTrade(counted.ID, 30, at)
			}
			if err := provider.ReportTrade(counted, at); err != nil {
				t.Fatal(err)
			}
			d := &dashboard{tr: store}
			d.SetTune(provider, dir, tune.Bases{MinScore: .65, RVOLMin: .7})
			response := httptest.NewRecorder()
			d.apiTuneStateHandler(response, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
			var state tuneStateResp
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &state) != nil {
				t.Fatalf("unexpected API reply: %d %s", response.Code, response.Body.String())
			}
			view := state.FinancialIntake
			if view == nil || view.HistoryRecords != 3 || view.Excluded != 1 || view.RequiredDays != tune.RollingWindow ||
				len(view.ExclusionReasons) != 1 || view.ExclusionReasons[0] != "не подтверждено исходное решение — 1" {
				t.Fatalf("unverified closure is hidden or counted: %+v", view)
			}
			if discrepancy == "" {
				if view.Status != "verified" || view.CountedInLedger != 1 || view.OutsideLedger != 1 || view.UnmatchedInLedger != 0 ||
					view.ObservedDays != 1 || state.Rolling.N != 1 || state.Rolling.PnL != -34 {
					t.Fatalf("financial totals count a different set of trades: %+v %+v", view, state.Rolling)
				}
			} else if view.Status != "reconciliation_required" || view.CountedInLedger != 0 || view.OutsideLedger != 2 ||
				view.UnmatchedInLedger != 1 || view.ObservedDays != 0 {
				t.Fatalf("foreign or changed record was presented as an outcome of this account: %+v", view)
			}
		})
	}
}
