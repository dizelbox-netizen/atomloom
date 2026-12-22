package studio

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioPreviewIFOptInAndClosed(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	const source = `loom 1;
formula if-preview;
input use_add: bool;
if selected when $inputs.use_add then integer.add@1.0.0 else integer.multiply@1.0.0(left = 2, right = 2);
output result = $steps.selected;
`
	invoke := func(path, formula, inputs, origin string, extras al.Inputs, status int) string {
		t.Helper()
		req := al.Inputs{"formula": formula, "inputs": inputs, "execute": true}
		for k, v := range extras {
			req[k] = v
		}
		raw, _ := json.Marshal(req)
		r := httptest.NewRequest("POST", "http://127.0.0.1"+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("got %d want %d: %s", w.Code, status, w.Body.String())
		}
		return w.Body.String()
	}
	opts := al.Inputs{"if_branches": true}
	for _, target := range []struct{ input, arm, operation string }{{`{"use_add":true}`, "then", "integer.add"}, {`{"use_add":false}`, "else", "integer.multiply"}} {
		raw := invoke("/api/preview", source, target.input, "http://127.0.0.1", opts, 200)
		if !strings.Contains(raw, `"if_branches":[{"id":"selected","arm":"`+target.arm+`","operation":"`+target.operation+`@1.0.0"}]`) {
			t.Fatal(raw)
		}
	}
	if raw := invoke("/api/preview", source, `{"use_add":true}`, "", nil, 200); strings.Contains(raw, `"if_branches"`) {
		t.Fatal(raw)
	}
	invoke("/api/preview-stream", source, `{"use_add":true}`, "", opts, 400)
	invoke("/api/preview", source, `{"use_add":true}`, "", al.Inputs{"if_branches": true, "trace": "top_level"}, 400)
	invoke("/api/preview", source, `{"use_add":true}`, "", al.Inputs{"if_branches": true, "step_values": true}, 400)
	invoke("/api/preview", source, `{"use_add":true}`, "", al.Inputs{"if_branches": true, "execute": false}, 400)
	invoke("/api/preview", source, `{"use_add":true}`, "http://example.invalid", opts, 403)
	failed := strings.Replace(source, "output result = $steps.selected;", "assert fail when false then integer.add@1.0.0(left = 2, right = 2);\noutput result = $steps.selected;", 1)
	invoke("/api/preview", failed, `{"use_add":true}`, "", opts, 422)
	if raw := invoke("/api/preview", source, `{"use_add":"secret-example"}`, "", opts, 422); strings.Contains(raw, "secret-example") || strings.Contains(raw, "if_branches") {
		t.Fatal(raw)
	}
}
