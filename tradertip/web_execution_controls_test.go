package main

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExecutionControlsRequirePOSTBeforeChangingState(t *testing.T) {
	for _, path := range []string{"/api/mode", "/api/short"} {
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			t.Run(path+"/"+method, func(t *testing.T) {
				e := &Engine{manual: true}
				body := `{"manual":false}`
				if path == "/api/short" {
					body = `{"short":true}`
				}
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				w := httptest.NewRecorder()
				(&dashboard{eng: e}).handler().ServeHTTP(w, r)
				if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != http.MethodPost || !e.Manual() || e.ShortEnabled() {
					t.Fatalf("unexpected mode mutation: HTTP %d manual=%v short=%v", w.Code, e.Manual(), e.ShortEnabled())
				}
			})
		}
	}
}

func TestExecutionControlsRequireExplicitUnambiguousBoolean(t *testing.T) {
	for _, path := range []string{"/api/mode", "/api/short"} {
		key := "manual"
		if path == "/api/short" {
			key = "short"
		}
		for _, body := range []string{`{}`, `null`, `[]`, `{"unknown":true}`, `{"` + key + `":null}`,
			`{"` + key + `":"false"}`, `{"` + key + `":false,"` + key + `":true}`, `{"` + key + `":false} {}`,
			`{"` + key + `":false,"unknown":true}`, `{"` + key + `":false,"padding":"` + strings.Repeat("x", 4096) + `"}`} {
			t.Run(path+"/"+body[:min(len(body), 64)], func(t *testing.T) {
				e := &Engine{manual: true}
				w := httptest.NewRecorder()
				(&dashboard{eng: e}).handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
				if w.Code != http.StatusBadRequest || !e.Manual() || e.ShortEnabled() {
					t.Fatalf("ambiguous control accepted: HTTP %d manual=%v short=%v", w.Code, e.Manual(), e.ShortEnabled())
				}
			})
		}
	}
}

func TestExecutionControlsRejectCancelledRequestBeforeChangingState(t *testing.T) {
	e := &Engine{manual: true}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodPost, "/api/mode", strings.NewReader(`{"manual":false}`)).WithContext(ctx)
	w := httptest.NewRecorder()
	(&dashboard{eng: e}).handler().ServeHTTP(w, r)
	if w.Code != http.StatusRequestTimeout || !e.Manual() {
		t.Fatal("cancelled request changed mode", w.Code)
	}
}

func TestExecutionControlsCrossOriginMutationIsRefused(t *testing.T) {
	for _, headers := range []map[string]string{
		{"Origin": "https://foreign.example"}, {"Origin": "null"}, {"Sec-Fetch-Site": "cross-site"},
		{"Sec-Fetch-Site": "same-site"}, {"Origin": "http://example.com/forged"},
		{"Origin": "http://example.com", "Sec-Fetch-Site": "cross-site"},
	} {
		e := &Engine{manual: true}
		r := httptest.NewRequest(http.MethodPost, "http://example.com/api/mode", strings.NewReader(`{"manual":false}`))
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		(&dashboard{eng: e}).handler().ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || !e.Manual() {
			t.Fatalf("cross-origin mutation accepted: headers=%v HTTP=%d", headers, w.Code)
		}
	}
}

func TestExecutionControlsExplicitSameOriginAndCLIRequestsStillWork(t *testing.T) {
	for _, headers := range []map[string]string{nil, {"Origin": "http://example.com"}, {"Sec-Fetch-Site": "same-origin", "Origin": "http://example.com"}, {"Sec-Fetch-Site": "none"}} {
		e := &Engine{manual: true, short: true}
		h := (&dashboard{eng: e}).handler()
		for _, control := range []struct{ path, body string }{{"/api/mode", `{"manual":false}`}, {"/api/short", `{"short":false}`}} {
			r := httptest.NewRequest(http.MethodPost, "http://example.com"+control.path, strings.NewReader(control.body))
			for k, v := range headers {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK || w.Body.String() != `{"ok":true}` || w.Header().Get("Cache-Control") == "" {
				t.Fatal("valid existing control refused", w.Code, w.Body.String())
			}
		}
		if e.Manual() || e.ShortEnabled() {
			t.Fatal("explicit controls did not apply")
		}
	}
}

type failingControlReader struct{ cancel context.CancelFunc }

func (r failingControlReader) Read([]byte) (int, error) {
	if r.cancel != nil {
		r.cancel()
	}
	return 0, errors.New("private control transport details")
}

func TestExecutionControlsReadFailureCannotChangeStateOrLeakDetails(t *testing.T) {
	for _, disconnected := range []bool{false, true} {
		e := &Engine{manual: true}
		r := httptest.NewRequest(http.MethodPost, "/api/mode", failingControlReader{})
		d := &dashboard{eng: e}
		if disconnected {
			d.eng = nil
		}
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest || !e.Manual() || strings.Contains(w.Body.String(), "private") {
			t.Fatal("read failure changed mode or leaked details", w.Code, w.Body.String())
		}
	}
}

func TestExecutionControlsMutationGuardCoversAllRuntimeAndTradingRoutes(t *testing.T) {
	h := (&dashboard{}).handler()
	for _, path := range []string{"/api/mode", "/api/short", "/api/deposit", "/api/buy", "/api/sell", "/api/positions/reduce", "/api/accounting/reconcile-quantity", "/api/accounting/verify-imported-quantity", "/api/accounting/reconcile-adaptive-attribution", "/api/accounting/reconcile-startup-read",
		"/api/orders/confirm", "/api/orders/cancel", "/api/orders/clear", "/api/model/learn", "/api/tune/mode", "/api/tune/grid/apply",
		"/api/agent/order", "/api/agent/protect", "/api/behavior/study", "/api/ai-strategy/retrain"} {
		r := httptest.NewRequest(http.MethodPost, "http://example.com"+path, strings.NewReader(`{}`))
		r.Header.Set("Origin", "https://foreign.example")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatal("mutation route escaped common boundary", path, w.Code)
		}
	}
}

func TestExecutionControlsMutationGuardChecksExactBrowserOrigin(t *testing.T) {
	for _, c := range []struct {
		origin, host string
		tls, allow   bool
	}{
		{"http://example.com", "example.com", false, true}, {"http://EXAMPLE.COM:80", "example.com", false, true},
		{"https://example.com:443", "example.com", true, true}, {"http://[::1]:8080", "[::1]:8080", false, true},
		{"http://example.com:8081", "example.com:8080", false, false}, {"http://sub.example.com", "example.com", false, false},
		{"https://example.com", "example.com", false, false}, {"http://user@example.com", "example.com", false, false},
		{"http://example.com/?forged", "example.com", false, false}, {"http://example.com#forged", "example.com", false, false},
		{"http://example.com?", "example.com", false, false}, {"http://example.com, http://foreign.example", "example.com", false, false},
		{"null", "example.com", false, false}, {"", "example.com", false, false},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://"+c.host+"/api/mode", nil)
		if c.tls {
			r.TLS = &tls.ConnectionState{}
		}
		if dashboardSameOrigin(r, c.origin) != c.allow {
			t.Fatalf("wrong origin comparison %+v", c)
		}
	}
	for _, header := range []string{"Origin", "Sec-Fetch-Site"} {
		r := httptest.NewRequest(http.MethodPost, "http://example.com/api/mode", nil)
		value := "http://example.com"
		if header == "Sec-Fetch-Site" {
			value = "same-origin"
		}
		r.Header.Add(header, value)
		r.Header.Add(header, value)
		w := httptest.NewRecorder()
		protectDashboardMutations(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("duplicate browser provenance reached mutation") })).ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatal("duplicate provenance accepted", header, w.Code)
		}
	}
}

func TestExecutionControlsMutationGuardKeepsReadRoutesReadable(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		called := false
		r := httptest.NewRequest(method, "http://example.com/", nil)
		r.Header.Set("Origin", "https://foreign.example")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		w := httptest.NewRecorder()
		protectDashboardMutations(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { called = true; w.WriteHeader(http.StatusNoContent) })).ServeHTTP(w, r)
		if !called || w.Code != http.StatusNoContent {
			t.Fatal("read route changed", method, w.Code)
		}
	}
}
