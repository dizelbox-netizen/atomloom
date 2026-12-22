package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioSampleIssuesBeforeDispatch(t *testing.T) {
	var r al.Registry
	calls := 0
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "test.echo", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply:      func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil },
	}); err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	const formula = `loom 1; formula exact; input n: int64; let exact = test.echo@1.0.0(n = $inputs.n); output result = $steps.exact;`
	for _, tc := range []struct {
		input, issue string
		code         int
	}{
		{`{"n":"never echo this sample"}`, "wrong_type", 422},
		{`{}`, "missing", 422},
		{`{"n":9223372036854775807}`, "", 200},
	} {
		body, _ := json.Marshal(al.Inputs{"formula": formula, "inputs": tc.input, "execute": false})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != tc.code || calls != 0 || strings.Contains(w.Body.String(), "never echo") {
			t.Fatalf("unexpected response or execution: %d %s calls=%d", w.Code, w.Body, calls)
		}
		if tc.issue == "" {
			continue
		}
		got, err := al.Decode(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		doc := got.(al.Inputs)
		issue := doc["error"].(al.Inputs)["input_issue"].(al.Inputs)
		where := doc["location"].(al.Inputs)
		if issue["field"] != "n" || issue["expected_kind"] != "int64" || issue["issue"] != tc.issue || where["editor"] != "inputs" {
			t.Fatal(doc)
		}
		if tc.issue == "wrong_type" && (where["start"] != int64(1) || where["end"] != int64(4)) ||
			tc.issue == "missing" && len(where) != 1 {
			t.Fatal(where)
		}
	}
}
