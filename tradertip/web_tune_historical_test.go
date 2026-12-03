package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

func historicalDashboardFixture(t *testing.T, d *dashboard, overfit bool) {
	t.Helper()
	var all []trades.Trade
	for day := 1; day <= 10; day++ {
		for i, rvol := range []float64{1, 1.4} {
			pnl := 120.0
			if i == 0 && (!overfit || day <= 7) {
				pnl = -100
			}
			at := time.Date(2026, 9, day, 12+i, 0, 0, 0, time.FixedZone("MSK", 10800))
			all = append(all, trades.Trade{ID: fmt.Sprintf("%d-%d", day, i), Ticker: "SBER", Qty: 100,
				EntryPrice: 100, ExitPrice: 100 + (pnl+1)/100, PnL: pnl, PnLPct: pnl / 100, Win: pnl > 0,
				Commission: 1, CommissionSource: "broker", ContextSource: "snapshot", Vol: 1,
				EntryTime: at.Format(time.RFC3339), ExitTime: at.Add(time.Hour).Format(time.RFC3339),
				Score: .95, EntryRvol: rvol, EntryTurnover: 500000})
		}
	}
	p := filepath.Join(d.tuneDataDir, "tune", "enriched", "acc", "history.json")
	for i := range all {
		all[i] = syntheticRecordedTradeDecision(t, all[i])
	}
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAutoTuneHistoricalRejectedAndPassedRunsAreRetained(t *testing.T) {
	for _, overfit := range []bool{false, true} {
		t.Run(fmt.Sprint(overfit), func(t *testing.T) {
			d, tp := tuneTestDashboard(t)
			historicalDashboardFixture(t, d, overfit)
			r := httptest.NewRecorder()
			d.apiTuneNightHandler(r, httptest.NewRequest(http.MethodPost, "/api/tune/night", nil))
			if r.Code != http.StatusOK {
				t.Fatalf("night API: %d %s", r.Code, r.Body.String())
			}
			files, err := filepath.Glob(filepath.Join(d.tuneDataDir, "tune", "research-candidates", "*.json"))
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 1 {
				t.Fatalf("all diagnostic attempts must be retained: %v", files)
			}
			b, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			var c tune.Candidate
			if err := json.Unmarshal(b, &c); err != nil {
				t.Fatal(err)
			}
			if c.WFOk == overfit || c.CanApply || len(c.Trials) < 2 || c.Evidence.DataSHA256 == "" {
				t.Fatalf("incorrect diagnostic artifact: %+v", c)
			}
			if tp.SnapshotTable().Global != nil {
				t.Fatal("research API changed trading profile")
			}
			if overfit && tp.SnapshotTable().Candidate != nil {
				t.Fatal("failed comparison became a shadow candidate")
			}
		})
	}
}

func TestAutoTuneHistoricalArchiveErrorIsVisible(t *testing.T) {
	d, _ := tuneTestDashboard(t)
	historicalDashboardFixture(t, d, false)
	bad := filepath.Join(d.tuneDataDir, "tune", "enriched", "acc", "damaged.json")
	if err := os.WriteFile(bad, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	info := d.tuneEnrichedInfo()
	if info == nil || info.Error == "" || info.Trades != 0 || info.SHA256 != "" {
		t.Fatalf("partial archive displayed as complete: %+v", info)
	}
	r := httptest.NewRecorder()
	d.apiTuneNightHandler(r, httptest.NewRequest(http.MethodPost, "/api/tune/night", nil))
	if r.Code != http.StatusConflict {
		t.Fatalf("damaged archive accepted: %d %s", r.Code, r.Body.String())
	}
}

func TestAutoTuneHistoricalCandidateStateUsesActualJSONSchema(t *testing.T) {
	d, _ := tuneTestDashboard(t)
	historicalDashboardFixture(t, d, false)
	r := httptest.NewRecorder()
	d.apiTuneNightHandler(r, httptest.NewRequest(http.MethodPost, "/api/tune/night", nil))
	r = httptest.NewRecorder()
	d.apiTuneStateHandler(r, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
	var st map[string]json.RawMessage
	if err := json.Unmarshal(r.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(st["candidate"], &c); err != nil {
		t.Fatal(err)
	}
	if c["status"] != "shadow" || c["Status"] != nil || !strings.Contains(string(st["shadowDays"]), "1") {
		t.Fatalf("unexpected wire format: %s", r.Body.String())
	}
}
