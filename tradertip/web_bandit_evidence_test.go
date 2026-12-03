package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestBanditEvidenceAPIExposesSourceAndRecordedFees(t *testing.T) {
	d, p := tuneTestDashboard(t)
	exit := time.Now().Add(-time.Minute)
	tr := trades.Trade{ID: "web-source", Ticker: "SBER", Qty: 10, EntryPrice: 100, ExitPrice: 101,
		EntryTime: exit.Add(-time.Hour).Format(time.RFC3339Nano), ExitTime: exit.Format(time.RFC3339Nano),
		PnL: 9, PnLPct: .9, Commission: 1, CommissionSource: "broker", Win: true, ContextSource: "snapshot",
		Regime: "боковик", EntryTurnover: 500000, EntryRvol: 1.1, Vol: 1.2, Score: .8}
	entry, _ := time.Parse(time.RFC3339Nano, tr.EntryTime)
	var err error
	tr.EntryDecision, err = trades.SealEntryDecision(trades.EntryDecision{At: entry, Ticker: tr.Ticker, Buy: true, ReferencePrice: tr.EntryPrice,
		Regime: tr.Regime, Turnover: tr.EntryTurnover, RVOL: tr.EntryRvol, Vol: tr.Vol, Score: tr.Score})
	if err != nil {
		t.Fatal(err)
	}
	tr = syntheticOutcomeCash(tr)
	if err := p.ReportTrade(tr, time.Now()); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	d.apiTuneStateHandler(r, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
	var st tuneStateResp
	if err := json.Unmarshal(r.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	e := st.BanditEvidence
	if r.Code != http.StatusOK || e == nil || e.Status != "diagnostic_only" || e.Eligible != 1 || e.NetPnL != 9 || e.RecordedCommission != 1 || e.BeforeCommissionPnL != 10 || e.LedgerSHA256 == "" {
		t.Fatalf("source/fees missing from API: %s", r.Body.String())
	}
}

func TestBanditEvidenceOfflineAPIDoesNotAttestCachedCounters(t *testing.T) {
	d, p := tuneTestDashboard(t)
	p.Close()
	d.tune = nil
	r := httptest.NewRecorder()
	d.apiTuneStateHandler(r, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
	var st tuneStateResp
	if err := json.Unmarshal(r.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if r.Code != http.StatusOK || st.BanditEvidence != nil || st.BanditEvidenceUnavailable == "" {
		t.Fatal("offline cache was presented as verified financial lineage")
	}
}
