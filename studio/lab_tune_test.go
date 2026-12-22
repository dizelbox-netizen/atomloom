//go:build !atomloom_experimental_no_lab_fixtures

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	tune "github.com/dizelbox-netizen/atomloom/examples/tune-int-literal"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioLabTuneExactAndClosed(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	fixture := tune.EditorFixture
	call := func(edit func(map[string]any), origin string, want int, code al.Code) string {
		t.Helper()
		m := map[string]any{"action": "lab_tune_int"}
		for k, v := range fixture() {
			m[k] = v
		}
		if edit != nil {
			edit(m)
		}
		body, _ := json.Marshal(m)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want || code != "" && !strings.Contains(w.Body.String(), `"code":"`+string(code)+`"`) {
			t.Fatalf("%d / %d %s", w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	var result struct {
		Schema   int
		Status   string
		Trials   []struct{ Value string }
		Selected struct{ Value string }
		Document string
	}
	got := call(nil, "http://127.0.0.1:7071", 200, "")
	if e := json.Unmarshal([]byte(got), &result); e != nil || result.Schema != 1 || result.Status != "review_only" ||
		len(result.Trials) != 3 || result.Trials[2].Value != "9223372036854775807" || result.Selected.Value != "7" ||
		!strings.Contains(result.Document, `"threshold":{"value":7}`) || strings.Contains(got, `"case_id"`) || strings.Contains(got, `"setup"`) {
		t.Fatal(e, got)
	}
	for _, tc := range []struct {
		name, origin string
		http         int
		code         al.Code
		edit         func(map[string]any)
	}{
		{"origin", "http://127.0.0.1:7072", 403, al.Denied, nil},
		{"holdout member", "", 400, al.Invalid, func(m map[string]any) { m["holdout"] = "[]" }},
		{"source mismatch before request parse", "", 422, al.Conflict, func(m map[string]any) { m["incumbent"] = m["incumbent"].(string) + " "; m["request"] = "not JSON" }},
		{"plan mismatch", "", 422, al.Conflict, func(m map[string]any) { m["expected_incumbent_plan"] = strings.Repeat("0", 64) }},
		{"quoted alt", "", 422, al.Invalid, func(m map[string]any) {
			m["request"] = strings.Replace(m["request"].(string), "9223372036854775807", `"9223372036854775807"`, 1)
		}},
		{"overflow alt", "", 422, al.Invalid, func(m map[string]any) {
			m["request"] = strings.Replace(m["request"].(string), "9223372036854775807", "9223372036854775808", 1)
		}},
		{"bundle with correct byte pin", "", 422, al.Invalid, func(m map[string]any) {
			s := `loom bundle 1; entry { loom 1; formula any; output sum = 1; }`
			m["incumbent"] = s
			m["expected_file"] = fmt.Sprintf("%x", sha256.Sum256([]byte(s)))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := call(tc.edit, tc.origin, tc.http, tc.code)
			if strings.Contains(got, `"document"`) || strings.Contains(got, `"calibration"`) {
				t.Fatal(got)
			}
		})
	}
}
