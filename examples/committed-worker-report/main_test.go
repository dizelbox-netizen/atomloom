//go:build darwin || linux || freebsd

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const approvedReportPlan = "498ed9c46e65d703b982cc7a4855923d1144bbc27ecc4de18305e33a66209d36"

func TestWorkerReportRequestGate(t *testing.T) {
	if _, err := compileReport(strings.Repeat("0", 64)); !al.Is(err, al.Conflict) {
		t.Fatal("report plan identity accepted", err)
	}
	if _, err := compileReport(approvedReportPlan); err != nil {
		t.Fatal("exact report not compilable", err)
	}
	stateCalls := 0
	h := readReport{slot: make(chan struct{}, 1), state: func() (al.State, error) { stateCalls++; return al.State{}, al.Reject(al.Unavailable) }}
	for _, c := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", publicRoute, "", http.StatusMethodNotAllowed}, {"GET", publicRoute + "?", "", http.StatusNotFound},
		{"GET", publicRoute + "?job=other", "", http.StatusNotFound}, {"GET", "/api/%72eport", "", http.StatusNotFound},
		{"GET", publicRoute, "{}", http.StatusBadRequest}, {"GET", internalRoute, "", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		h.ServeHTTP(w, req)
		if w.Code != c.status || stateCalls != 0 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("invalid request reached private store", w.Code)
		}
	}
	h.slot <- struct{}{}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", publicRoute, nil))
	if w.Code != 503 || stateCalls != 0 {
		t.Fatal("concurrent request was not bounded")
	}
	<-h.slot
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", publicRoute, nil))
	if w.Code != 503 || stateCalls != 1 || w.Body.String() != `{"state":"unavailable"}` {
		t.Fatal("one bounded read was not redacted")
	}
}
