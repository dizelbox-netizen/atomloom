package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResearchQuoteDiagnosticsDoNotReachBroker(t *testing.T) {
	engine, broker := inspectionEngine(t)
	d := &dashboard{eng: engine, br: broker, researchRoot: t.TempDir()}
	for _, handler := range []http.Handler{http.HandlerFunc(d.apiResearchQuotesHandler), researchConsoleHandler(d)} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(method, "/api/research/quotes", nil))
			if method != http.MethodGet {
				if response.Code != 405 {
					t.Fatal(method, response.Code)
				}
				continue
			}
			if response.Code != 503 || response.Header().Get("Cache-Control") == "" {
				t.Fatal(response.Code, response.Body.String())
			}
			var result struct {
				ReadOnly            bool
				Available           bool
				State               string
				ExecutionAuthorized bool
				ValidatedOOS        bool
				LiveApproved        bool
				Quotes              []any
			}
			if json.Unmarshal(response.Body.Bytes(), &result) != nil || !result.ReadOnly || result.Available || result.State != "UNKNOWN" || result.ExecutionAuthorized || result.ValidatedOOS || result.LiveApproved || len(result.Quotes) != 0 {
				t.Fatal(response.Body.String())
			}
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/research/quotes?path=other", nil))
		if response.Code != 400 {
			t.Fatal(response.Code)
		}
	}
	if broker.reads != 0 || len(broker.requests) != 0 {
		t.Fatal("read-only quote diagnostics touched broker")
	}
}
