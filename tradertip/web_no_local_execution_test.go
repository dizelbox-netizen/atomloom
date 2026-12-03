package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalExecutionEndpointsDoNotModifyBrokerSnapshot(t *testing.T) {
	pf := NewBrokerPortfolio(filepath.Join(t.TempDir(), "broker_portfolio.json"))
	if err := pf.Sync([]Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}, 10000); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(pf.path)
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{pf: pf}
	for _, tc := range []struct {
		name, body string
		fn         func(context.Context, []byte) error
	}{
		{"buy", `{"ticker":"SBER","qty":10,"price":100}`, d.handleBuy},
		{"sell", `{"ticker":"SBER","qty":5}`, d.handleSell},
		{"quick sell", `{"ticker":"SBER","qty":5}`, d.handleQuickSell},
		{"deposit", `{"amount":1000000}`, d.handleDeposit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.fn(context.Background(), []byte(tc.body)); err == nil || !strings.Contains(err.Error(), "не подключён") {
				t.Fatalf("local execution was not rejected: %v", err)
			}
		})
	}
	after, err := os.ReadFile(pf.path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || pf.GetDeposit() != 10000 || pf.Held("SBER") != 10 {
		t.Fatal("rejected local requests changed broker snapshot")
	}
}

func TestBrokerCacheCannotActivateLegacyLocalBalance(t *testing.T) {
	file := filepath.Join(t.TempDir(), "legacy.json")
	legacy := []byte(`{"deposit":1000000,"positions":[{"ticker":"SBER","qty":100,"avgPrice":100}]}`)
	if err := os.WriteFile(file, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	pf := NewBrokerPortfolio(file)
	if pf.GetDeposit() != 0 || len(pf.Snapshot()) != 0 {
		t.Fatal("legacy local money was activated")
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != string(legacy) {
		t.Fatal("constructor changed legacy evidence")
	}
}

func TestDisconnectedPortfolioDoesNotReturnFakeFunds(t *testing.T) {
	w := httptest.NewRecorder()
	(&dashboard{}).apiPortfolioHandler(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected unavailable, got %d: %s", w.Code, w.Body.String())
	}
}
