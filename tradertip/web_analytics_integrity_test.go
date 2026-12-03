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
	"sync"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func analyticsIntegrityFixture(t *testing.T) (*dashboard, map[string]string) {
	t.Helper()
	f := newPositionFlowFixture(t)
	p := f.d.eng.PendingOrders()[0]
	if err := f.d.eng.Confirm(context.Background(), p.ID, p.Revision); err != nil {
		t.Fatal(err)
	}
	f.complete()
	f.stop()
	f.d.pf.path = filepath.Join(t.TempDir(), "portfolio.json")
	if err := f.d.pf.Sync(nil, 19968.03); err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(risk.MSK)
	previous := now.AddDate(0, 0, -1)
	entry := time.Date(previous.Year(), previous.Month(), previous.Day(), 11, 0, 0, 0, risk.MSK)
	if err := f.d.tr.Add(trades.Trade{ID: "analytics-previous", Ticker: "GAZP", Qty: 10, EntryPrice: 100, ExitPrice: 102,
		PnL: 19, PnLPct: 1.9, Commission: 1, EntryTime: entry.Format(time.RFC3339), ExitTime: entry.Add(time.Hour).Format(time.RFC3339), Reason: "synthetic analytics fixture"}); err != nil {
		t.Fatal(err)
	}
	f.d.stocks = append(f.d.stocks, Stock{Ticker: "GAZP", Name: "Synthetic GAZP"})
	return f.d, map[string]string{"today": now.Format("2006-01-02"), "previous": previous.Format("2006-01-02"), "tomorrow": now.AddDate(0, 0, 1).Format("2006-01-02")}
}

func TestAnalyticsIntegrityCurrentCapitalIsNotHistoricalStart(t *testing.T) {
	d, dates := analyticsIntegrityFixture(t)
	for i, capital := range []float64{19968.03, 45000} {
		if err := d.pf.Sync(nil, capital); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/analytics?from="+dates["today"]+"&to="+dates["today"]+"&ticker=SBER", nil))
		var response struct {
			Basis, CapitalIssue string
			CapitalAvailable    bool
			Equity              []map[string]json.RawMessage
			Summary             struct{ Total float64 }
		}
		var fields map[string]json.RawMessage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || json.Unmarshal(w.Body.Bytes(), &fields) != nil {
			t.Fatal("invalid analytics response", w.Code, w.Body.String())
		}
		if response.Basis != "closed_trades_realized_pnl" || response.CapitalAvailable || response.CapitalIssue != "historical_equity_unavailable" || fields["capitalAvailable"] == nil || fields["deposit"] != nil {
			t.Errorf("current capital was presented as an historical baseline: %s", w.Body.String())
		}
		if len(response.Equity) != 1 || response.Equity[0]["deposit"] != nil || response.Summary.Total != -31.97 {
			t.Errorf("realized series invented a capital curve: %s", w.Body.String())
		}
		if root := os.Getenv("TRADERTIP_ANALYTICS_EXPORT"); root != "" {
			if err := os.MkdirAll(root, 0700); err != nil {
				t.Fatal(err)
			}
			name := []string{"current-capital", "different-current-capital"}[i] + ".json"
			if err := os.WriteFile(filepath.Join(root, name), w.Body.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAnalyticsIntegrityRejectsInvalidDateRanges(t *testing.T) {
	d, dates := analyticsIntegrityFixture(t)
	for _, route := range []string{"/api/analytics", "/api/analytics/trades"} {
		for _, query := range []string{"from=invalid", "to=2026-02-30", "from=" + dates["tomorrow"] + "&to=" + dates["today"]} {
			w := httptest.NewRecorder()
			d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, route+"?"+query, nil))
			if w.Code != 400 {
				t.Errorf("invalid requested period silently changed: %s?%s status=%d", route, query, w.Code)
			}
		}
	}
}

func TestAnalyticsIntegrityBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_ANALYTICS_NODE"), os.Getenv("TRADERTIP_ANALYTICS_BROWSER"), os.Getenv("TRADERTIP_ANALYTICS_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated analytics browser required")
	}
	d, dates := analyticsIntegrityFixture(t)
	handler := d.handler()
	var mu sync.Mutex
	mode := "ok"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/__fixture/dates" {
			_ = json.NewEncoder(w).Encode(dates)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/mode" {
			value := r.URL.Query().Get("value")
			if value != "ok" && value != "offline" && value != "malformed" && value != "hang" {
				http.Error(w, "invalid fixture mode", 400)
				return
			}
			mu.Lock()
			mode = value
			mu.Unlock()
			w.WriteHeader(204)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read-only fixture", 405)
			return
		}
		if r.URL.Path == "/api/analytics" {
			mu.Lock()
			current := mode
			mu.Unlock()
			switch current {
			case "hang":
				<-r.Context().Done()
				return
			case "offline":
				http.Error(w, "synthetic analytics unavailable", 503)
				return
			case "malformed":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"summary":null,"equity":[]}`))
				return
			}
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := cmd.CombinedOutput()
	t.Log(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal("analytics browser", err)
	}
}
