package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

func TestAPIMarketExplainsUnavailableAIInputs(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	d := &dashboard{ai: aistrat.NewAIStrategy(cfg, nil), quotes: []Quote{{Ticker: "PIKK", Price: 1}}}
	w := httptest.NewRecorder()
	d.apiMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/market", nil))
	var response marketResp
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK || len(response.Prep) != 1 {
		t.Fatalf("market returned %d: %v", w.Code, err)
	}
	p := response.Prep[0]
	if !p.AIOn || p.AIAction != "" || !strings.Contains(p.AIIssue, "ещё не поступил") {
		t.Fatalf("market lost the missing classifier reason: %+v", p)
	}
	view := d.ai.ForecastChartAt(response.Updated, p.Ticker, response.Updated)
	if p.AIProgOn || p.AIProgAction != "HOLD" || p.AIProgReason == "" || p.AIProgReason != view.Source.Detail {
		t.Fatalf("market lost the unavailable forecast reason: %+v", p)
	}
}

func TestMarketRejectsExpiredOrInconsistentForecastPlan(t *testing.T) {
	at := time.Date(2026, 11, 26, 13, 25, 0, 500000000, risk.MSK)
	ready := func(entry, exit time.Time) aistrat.ForecastView {
		return aistrat.ForecastView{Plan: &aistrat.ForecastTradePlan{
			Signal: "BUY", Reason: "Пара по прогнозной кривой", ReturnPct: .4,
			Entry: aistrat.ForecastTradePoint{Time: entry.Format(time.RFC3339)},
			Exit:  aistrat.ForecastTradePoint{Time: exit.Format(time.RFC3339)},
		}}
	}
	for _, tc := range []struct {
		name, reason string
		view         aistrat.ForecastView
	}{
		{"expired entry", "уже прошло", ready(at.Add(-time.Minute), at.Add(time.Hour))},
		{"unordered points", "несогласованные точки", ready(at.Add(time.Minute), at)},
		{"no scenario", "нет подходящей пары", aistrat.ForecastView{}},
		{"separate research range", "Цена недоступна", aistrat.ForecastView{
			Source: aistrat.ForecastSource{Issue: "forecast_network_saturated", Detail: "Цена недоступна"},
			Plan:   ready(at, at.Add(time.Minute)).Plan,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p prepResp
			p.setForecastPlan(tc.view, at)
			if p.AIProgOn || p.AIProgAction != "HOLD" || !strings.Contains(p.AIProgReason, tc.reason) ||
				p.AIProgEntry != "" || p.AIProgExit != "" || p.AIProgReturnPct != 0 {
				t.Fatalf("unavailable scenario was presented as active: %+v", p)
			}
		})
	}
	var active prepResp
	active.setForecastPlan(ready(at, at.Add(30*time.Minute).UTC()), at)
	if !active.AIProgOn || active.AIProgAction != "BUY" || active.AIProgEntry != "13:25" ||
		active.AIProgExit != "13:55" || active.AIProgReturnPct != .4 {
		t.Fatalf("active points at the observation time were lost: %+v", active)
	}
}
