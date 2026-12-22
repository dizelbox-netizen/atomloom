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

func TestStudioSampleLoadStructuredJSON(t *testing.T) {
	for _, tc := range []struct {
		kind                  al.Kind
		prior, file, mismatch string
	}{
		{al.Records, `[]`, " \r\n[ { \"n\": -9223372036854775808, \"text\": \"Привет\" } ] \t", `[4]`},
		{al.Array, `[]`, `[9223372036854775807, {"n":-9223372036854775808}, null]`, `{}`},
		{al.Object, `{}`, `{ "n" : 9223372036854775807, "cover": [0, {"x":null}] }`, `[]`},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			source := "loom 1; formula import_file; input doc: " + string(tc.kind) + "; input n: int64; " +
				"let copied = sample.copy@1.0.0(doc = $inputs.doc); output result = $steps.copied;"
			raw := "{ \r\n \"n\" : 9223372036854775807, \"\\u0064oc\" : " + tc.prior + "  }\n"
			registry := new(al.Registry)
			calls := 0
			if err := registry.Register(al.Func{
				Descriptor: al.Spec{Name: "sample.copy", Version: "1.0.0", Inputs: al.Ports{"doc": tc.kind}, Output: tc.kind, Effect: al.Pure},
				Apply:      func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["doc"], nil },
			}); err != nil {
				t.Fatal(err)
			}
			wb := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
			plan, _, err := wb.compilePreviewDocument(source)
			if err != nil {
				t.Fatal(err)
			}
			body := al.Inputs{"action": "sample_load_json", "formula": source, "expected_plan": plan.Hash(), "sample": raw, "port": "doc", "text": tc.file}
			call := func(status int) string {
				t.Helper()
				payload, _ := json.Marshal(body)
				req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(payload))
				req.Header.Set("Content-Type", "application/json")
				res := httptest.NewRecorder()
				wb.ServeHTTP(res, req)
				if res.Code != status || calls != 0 {
					t.Fatalf("%d want %d calls=%d %.160s", res.Code, status, calls, res.Body.String())
				}
				return res.Body.String()
			}
			var result struct {
				Sample string
				Pin    string `json:"plan_hash"`
			}
			if err := json.Unmarshal([]byte(call(200)), &result); err != nil ||
				result.Sample != strings.Replace(raw, tc.prior, tc.file, 1) || result.Pin != plan.Hash() {
				t.Fatal("not an exact source splice", err, result)
			}
			for _, wrong := range []string{tc.mismatch, `[{"x":1,"\u0078":2}]`, tc.file + ` null`, `[9223372036854775808]`, "\ufeff" + tc.file} {
				body["text"] = wrong
				call(422)
			}
			body["text"] = strings.Repeat(" ", maxSampleTextFile+1)
			call(413)
			body["text"] = tc.file
			body["port"] = "n"
			call(422)
			body["port"] = "doc"
			body["sample"] = strings.Replace(raw, tc.prior, `null`, 1)
			call(422)
			body["sample"] = raw
			body["expected_plan"] = strings.Repeat("0", 64)
			call(422)
			body["expected_plan"] = plan.Hash()
			body["filename"] = "local.json"
			call(400)
		})
	}
}
