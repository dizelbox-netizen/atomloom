package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioPlainTextExplicitPurePreview(t *testing.T) {
	const formula = "loom 1;\nformula exact-text;\ninput value: string;\noutput doc = $inputs.value;\n"
	wb := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 2)}
	call := func(source string, input string, fields al.Inputs, target string, status int) al.Inputs {
		t.Helper()
		body := al.Inputs{"formula": source, "inputs": input, "execute": true}
		for key, value := range fields {
			body[key] = value
		}
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+target, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("response status %d want %d", w.Code, status)
		}
		result, err := al.Decode(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return result.(al.Inputs)
	}
	args := al.Inputs{"plain_text_export": true}
	for _, value := range []string{"Киров 🚦\r\n", ""} {
		raw, _ := json.Marshal(al.Inputs{"value": value})
		ordinary := call(formula, string(raw), nil, "/api/preview", 200)
		opted := call(formula, string(raw), args, "/api/preview", 200)
		if ordinary[plainTextOutputKey] != nil || opted[plainTextOutputKey] != "doc" ||
			ordinary["outputs"] != opted["outputs"] {
			t.Fatal("ordinary response changed, or opted response did not describe the same result")
		}
	}
	for _, tc := range []struct {
		name, source, input string
	}{
		{"no text", "loom 1;\nformula no-text;\ninput n: int64;\noutput number = $inputs.n;\n", "{\"n\":2}"},
		{"two texts", formula + "output ambiguous = $inputs.value;\n", "{\"value\":\"text\"}"},
		{"NUL", formula, "{\"value\":\"\\u0000\"}"},
		{"over bytes", formula, "{\"value\":\"" + strings.Repeat("ж", maxPlainTextBytes/2+1) + "\"}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := call(tc.source, tc.input, args, "/api/preview", 200)
			if report[plainTextOutputKey] != nil || report["outputs"] == nil {
				t.Fatal("unqualified payload got export or lost ordinary result")
			}
		})
	}
	call(formula, "{\"value\":\"text\"}", al.Inputs{"plain_text_export": false}, "/api/preview", 400)
	call(formula, "", al.Inputs{"plain_text_export": true, "execute": false}, "/api/preview", 400)
	call(formula, "{\"value\":\"text\"}", args, "/api/preview-stream", 400)
	call(formula, "{\"value\":2}", args, "/api/preview", 422)
	if got := plainTextOutput(nil, al.Ports{"doc": al.String}, al.Inputs{"doc": "ok"}); got != "" {
		t.Fatal("missing trusted plan granted export")
	}
}
