package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/model"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// This builder describes a synthetic decision before a test outcome is used.
// It is never a migration function for real account history.
func syntheticRecordedTradeDecision(t *testing.T, tr trades.Trade) trades.Trade {
	t.Helper()
	tr = syntheticOutcomeCash(tr)
	at, err := time.Parse(time.RFC3339Nano, tr.EntryTime)
	if err != nil {
		t.Fatal(err)
	}
	tr.EntryDecision, err = trades.SealEntryDecision(trades.EntryDecision{
		At: at, Ticker: tr.Ticker, Buy: !tr.IsShort, ReferencePrice: tr.EntryPrice, Score: tr.Score, Vol: tr.Vol,
		RVOL: tr.EntryRvol, Drop: tr.EntryDrop, Turnover: tr.EntryTurnover, Regime: tr.Regime, Ind: tr.Ind, Strats: tr.EntryStrats,
	})
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestContextAdmissionModelAPIReportsLegacyWithoutChangingSource(t *testing.T) {
	store, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tr := admittedLearningTrade("legacy", -11, time.Now().Add(-time.Minute))
	tr.Ind, tr.EntryStrats = make([]float64, 14), make([]float64, 15)
	if err := store.Add(tr); err != nil {
		t.Fatal(err)
	}
	before, err := store.All()
	if err != nil {
		t.Fatal(err)
	}
	an, _ := model.NewAnalyzer("")
	d := &dashboard{tr: store, modelAn: an}
	w := httptest.NewRecorder()
	d.apiModelLearnHandler(w, httptest.NewRequest(http.MethodPost, "/api/model/learn", nil))
	var response struct {
		OK   bool
		Info model.Info
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	after, err := store.All()
	if err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || !response.OK || response.Info.Trades != 0 || response.Info.Training.Excluded["missing_entry_decision"] != 1 || !reflect.DeepEqual(before, after) {
		t.Fatalf("legacy API admission erased source or trained: %s", w.Body.String())
	}
}

func TestContextAdmissionBanditAPISeparatesFinancialAndContextTotals(t *testing.T) {
	d, p := tuneTestDashboard(t)
	exit := time.Now().Add(-time.Minute)
	legacy := admittedLearningTrade("legacy", -11, exit)
	good := admittedLearningTrade("proven", 99, exit)
	good.Regime, good.EntryTurnover, good.Vol, good.EntryRvol = "боковик", 500000, 1, 1.1
	good = syntheticRecordedTradeDecision(t, good)
	for _, tr := range []trades.Trade{legacy, good} {
		if err := p.ReportTrade(tr, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	d.apiTuneStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
	var st tuneStateResp
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || st.Rolling.N != 2 || st.Rolling.PnL != 88 || st.BanditEvidence.Eligible != 1 || st.BanditEvidence.NetPnL != 99 || st.BanditEvidence.Excluded["missing_entry_decision"] != 1 || st.BanditEvidence.ContextPolicyVersion != trades.ContextLearningPolicyVersion || st.Mode != tune.ModeObserve {
		t.Fatalf("API misrepresented financial results or context admission: %s", w.Body.String())
	}
}
