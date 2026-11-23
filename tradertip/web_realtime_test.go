package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tradertip/internal/trades"
)

func TestSessionMetrics(t *testing.T) {
	m := &sessionMetrics{}
	m.account(trades.Trade{Ticker: "SBER", PnL: 100})
	m.account(trades.Trade{Ticker: "GAZP", PnL: -40})
	m.account(trades.Trade{Ticker: "NLMK", PnL: -10})
	pnl, wins, losses, n := m.snapshot()
	if pnl != 50 || wins != 1 || losses != 2 || n != 3 {
		t.Fatalf("неверный счёт сессии: pnl=%v wins=%v losses=%v n=%v", pnl, wins, losses, n)
	}
}

func TestMetricsHandlerBody(t *testing.T) {
	d := &dashboard{mtr: &sessionMetrics{}}
	d.mtr.account(trades.Trade{Ticker: "SBER", PnL: 100})
	d.mtr.account(trades.Trade{Ticker: "GAZP", PnL: -40})

	rec := httptest.NewRecorder()
	d.metricsHandler(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("метрики должны отвечать 200, получили %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("неверный Content-Type метрик: %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"tradertip_realized_pnl_rur 60",
		"tradertip_trades_total 2",
		"tradertip_trades_wins 1",
		"tradertip_trades_losses 1",
		"tradertip_win_rate 0.5",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("в /metrics нет строки %q:\n%s", want, body)
		}
	}
}

func TestMetricsHandlerAdaptiveSection(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10}))
	eng := &Engine{ad: a}
	d := &dashboard{mtr: &sessionMetrics{}, eng: eng}

	rec := httptest.NewRecorder()
	d.metricsHandler(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		"tradertip_adaptive_enabled 1",
		"tradertip_adaptive_loss_streak 2",
		"tradertip_adaptive_scale 0.5",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("в /metrics нет адаптивной метрики %q:\n%s", want, body)
		}
	}
}

func TestAPISstreamWithoutHub(t *testing.T) {
	d := &dashboard{} // hub не создан — поток не включён
	rec := httptest.NewRecorder()
	d.apiStreamHandler(rec, httptest.NewRequest(http.MethodGet, "/api/stream", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("без hub поток должен отвечать 404, получили %d", rec.Code)
	}
}
