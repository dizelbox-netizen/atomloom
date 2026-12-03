package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnregisteredDashboardAPIReturnsJSONNotFound(t *testing.T) {
	handler := (&dashboard{}).handler()
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, "/api/missing-panel", nil))
		var body struct{ Error string }
		if w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "no-store" ||
			!strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") ||
			json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Error == "" {
			t.Fatalf("%s unknown route: HTTP %d, content type %q", method, w.Code, w.Header().Get("Content-Type"))
		}
	}
}
