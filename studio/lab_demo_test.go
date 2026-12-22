//go:build !atomloom_experimental_no_lab_fixtures

package studio

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioLabRegistryComparisonUsesFreshPureFixture(t *testing.T) {
	wb := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	call := func(method, origin, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1/api/lab-demo", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		recorder := httptest.NewRecorder()
		wb.ServeHTTP(recorder, req)
		return recorder
	}
	const example = `{"example":"latest-record-revisions"}`
	for _, tc := range []struct {
		method, origin, body string
		code                 int
	}{
		{"GET", "", example, 405},
		{"POST", "http://127.0.0.1:7079", example, 403},
		{"POST", "", `{"example":"unknown"}`, 400},
		{"POST", "", `{"example":"latest-record-revisions","formula":{}}`, 400},
	} {
		if got := call(tc.method, tc.origin, tc.body); got.Code != tc.code {
			t.Fatalf("invalid request got %d %s", got.Code, got.Body)
		}
	}
	out := call("POST", "http://127.0.0.1", example)
	var data struct {
		Schema int                         `json:"schema"`
		Report lab.MeasuredDraftComparison `json:"report"`
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &data) != nil || data.Schema != 1 {
		t.Fatal(out.Code, out.Body)
	}
	r := data.Report
	if r.Comparison.Cases != 5 || r.Comparison.Incumbent.Correct != 2 ||
		r.Comparison.Candidate.Correct != 5 || r.Comparison.Regressions != 0 ||
		r.Comparison.Improvements != 3 || r.PairedSuccesses != 5 ||
		r.Candidate.NativeCalls != 5 || r.Incumbent.NativeCalls != 5 ||
		strings.Contains(out.Body.String(), "listing_id") {
		t.Fatal(r)
	}
}
