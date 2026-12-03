package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardPreviewUsesPagesButRejectsMutations(t *testing.T) {
	d := &dashboard{preview: true}
	handler := d.handler()
	for _, path := range []string{"/", "/analytics", "/ai-strategy", "/ai-forecast", "/auto-tune", "/proactive", "/research", "/docs"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("X-TraderTip-Mode") != "dashboard-preview" ||
			strings.Count(rec.Body.String(), `id="previewNotice"`) != 1 {
			t.Fatalf("preview page %s returned %d or lost its mode banner", path, rec.Code)
		}
	}
	for _, path := range []string{"/api/orders/confirm", "/api/buy", "/api/ai-strategy/retrain", "/api/tune/opt/apply", "/api/short"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Fatalf("preview accepted mutation %s: %d", path, rec.Code)
		}
	}
}

func TestDashboardPreviewRefusesNonLoopback(t *testing.T) {
	err := runDashboardPreview(context.Background(), []string{"--addr", "0.0.0.0:18083", "--ai-config", "unread.json"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "локальным") {
		t.Fatal("public preview address was not refused before loading the archive", err)
	}
}

func TestDashboardPreviewQuoteFeedIsReadOnly(t *testing.T) {
	calls := 0
	redirect := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/quotes" || r.Method != http.MethodGet {
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		calls++
		if redirect {
			http.Redirect(w, r, "/must-not-follow", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		fmt.Fprint(w, `[{"ticker":"FESH","price":25,"chgPct":-1.2}]`)
	}))
	defer upstream.Close()
	for _, origin := range []string{"https://127.0.0.1:18081", "http://192.0.2.1:18081", "http://127.0.0.1", upstream.URL + "/api/broker"} {
		if _, err := newDashboardQuoteFeed(origin); err == nil {
			t.Fatalf("invalid origin was accepted: %s", origin)
		}
	}
	feed, err := newDashboardQuoteFeed(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := (&dashboard{preview: true, previewQuoteFeed: feed}).handler()
	for i, tc := range []struct {
		method string
		status int
	}{
		{http.MethodPost, 405}, {http.MethodGet, 200}, {http.MethodGet, 503},
	} {
		redirect = i == 2
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(tc.method, "/api/quotes", nil))
		if w.Code != tc.status || tc.status == 200 && (w.Header().Get("X-TraderTip-Quote-Source") != "moex-public-view" ||
			!strings.Contains(w.Body.String(), `"ticker":"FESH"`)) {
			t.Fatalf("unexpected quote reply: %d %s", w.Code, w.Body)
		}
	}
	if calls != 2 {
		t.Fatalf("unexpected upstream calls: %d", calls)
	}
}
