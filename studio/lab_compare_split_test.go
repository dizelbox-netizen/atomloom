//go:build !atomloom_experimental_no_lab_fixtures

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	draftcomparison "github.com/dizelbox-netizen/atomloom/examples/draft-comparison"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioLabSplitSeparatesRegressionAndFresh(t *testing.T) {
	wb := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	fixture := draftcomparison.EditorFixture
	call := func(edit func(map[string]any), origin string) *httptest.ResponseRecorder {
		data := make(map[string]any)
		for k, v := range fixture() {
			data[k] = v
		}
		if edit != nil {
			edit(data)
		}
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/lab-compare", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		return w
	}
	w := call(nil, "http://127.0.0.1")
	var result struct {
		Schema int
		Report lab.SplitDraftComparison
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Schema != 1 {
		t.Fatal(w.Code, w.Body)
	}
	a, b := result.Report.Regression, result.Report.Fresh
	if result.Report.Status != "draft_split_comparison" || a.Cases != 1 || b.Cases != 1 || a.Regressions != 1 || a.Improvements != 0 || b.Regressions != 0 || b.Improvements != 1 || a.Incumbent.PlanHash != fixture()["expected_incumbent_plan"] || a.Candidate.PlanHash != b.Candidate.PlanHash {
		t.Fatal(w.Body)
	}
	for _, field := range []string{"case_id", "family", "input", "expected", "differences", "counters"} {
		if strings.Contains(w.Body.String(), `"`+field+`"`) {
			t.Fatal(w.Body)
		}
	}
	tc := []struct {
		name   string
		code   int
		want   al.Code
		origin string
		edit   func(map[string]any)
	}{
		{"origin", 403, al.Denied, "http://127.0.0.1:7070", nil},
		{"mode mix", 400, al.Invalid, "", func(m map[string]any) { m["details"] = true }},
		{"unexpected key", 400, al.Invalid, "", func(m map[string]any) { delete(m, "fresh"); m["alternate"] = "[]" }},
		{"empty fresh", 422, al.Invalid, "", func(m map[string]any) { m["fresh"] = "[]" }},
		{"strict family", 422, al.Invalid, "", func(m map[string]any) { m["fresh"] = `[{"case_id":"x","input":{"count":10},"expected":{"value":11}}]` }},
		{"cap", 413, al.Limit, "", func(m map[string]any) { m["fresh"] = strings.Repeat(" ", maxInputs+1) }},
		{"stale before candidate compile", 422, al.Conflict, "", func(m map[string]any) {
			m["expected_incumbent_plan"] = strings.Repeat("0", 64)
			m["candidate"] = "invalid formula"
		}},
		{"same id before candidate compile", 422, al.Invalid, "", func(m map[string]any) { m["fresh"] = m["cases"]; m["candidate"] = "invalid formula" }},
		{"relabeled input before candidate compile", 422, al.Conflict, "", func(m map[string]any) {
			m["fresh"] = `[{"case_id":"relabeled","family":"separate","input":{"quantity":20},"expected":{"adjusted":20}}]`
			m["candidate"] = "invalid formula"
		}},
		{"shared family before candidate compile", 422, al.Conflict, "", func(m map[string]any) {
			m["fresh"] = strings.ReplaceAll(m["fresh"].(string), "new-counts", "published-counts")
			m["candidate"] = "invalid formula"
		}},
	}
	for _, test := range tc {
		t.Run(test.name, func(t *testing.T) {
			w := call(test.edit, test.origin)
			if w.Code != test.code || !strings.Contains(w.Body.String(), `"code":"`+string(test.want)+`"`) || strings.Contains(w.Body.String(), `"report"`) {
				t.Fatal(w.Code, w.Body)
			}
		})
	}
}
