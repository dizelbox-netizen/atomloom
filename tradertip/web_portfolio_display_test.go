package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDashboardPortfolioPublishesConfirmedZeroReserve(t *testing.T) {
	b := validSnapshotBroker()
	d := &dashboard{br: b}
	handler := d.handler()
	for _, available := range []bool{true, false} {
		if !available {
			b.snapshot.RetrievedAt = time.Now().Add(-time.Hour)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
		var result map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if available && (w.Code != 200 || string(result["reserved"]) != "0") || !available && (w.Code != 503 || result["reserved"] != nil) {
			t.Fatalf("reserve availability lost: %d %s", w.Code, w.Body.String())
		}
	}
}
