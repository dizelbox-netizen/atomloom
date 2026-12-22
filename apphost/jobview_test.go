package apphost

import (
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/jobs"
)

func TestJobPanelReadOnlyAndPrivateFields(t *testing.T) {
	handler := JobDashboard(func() (jobs.Record, bool, error) {
		return jobs.Record{Job: "sample", Ticks: 2, NextDue: 10, State: al.Inputs{"private": "secret"}, LastResult: "<script>danger</script>"}, true, nil
	})
	for _, path := range []string{"/", "/api/status"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "<script>") {
			t.Fatal(w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "sample") || !strings.Contains(w.Body.String(), "danger") {
			t.Fatal(w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/api/status", nil))
	if w.Code != 405 {
		t.Fatal(w.Code)
	}
}
