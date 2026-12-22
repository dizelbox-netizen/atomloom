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

func TestStudioSampleLoadTextExactPinnedAndPure(t *testing.T) {
	const source = `loom 1;
formula file_load;
input text: string;
input n: int64;
input nested: object;
let echoed = sample.echo@1.0.0(text = $inputs.text);
output value = $steps.echoed;
`
	const raw = `{
 "n":9223372036854775807, "nested":{"text":"keep","n":-9223372036854775808},
 "\u0074ext" : "old"
}`
	const content = "\ufeffпервая\r\nвторая\r\n"
	registry := new(al.Registry)
	calls := 0
	if e := registry.Register(al.Func{Descriptor: al.Spec{Name: "sample.echo", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["text"], nil }}); e != nil {
		t.Fatal(e)
	}
	wb := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	plan, _, e := wb.compilePreviewDocument(source)
	if e != nil {
		t.Fatal(e)
	}
	body := al.Inputs{"action": "sample_load_text", "formula": source, "expected_plan": plan.Hash(), "sample": raw, "port": "text", "text": content}
	call := func(origin string, want int) string {
		t.Helper()
		request, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(request))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want || calls != 0 {
			t.Fatalf("status %d want %d calls %d %s", w.Code, want, calls, w.Body)
		}
		return w.Body.String()
	}
	var result struct {
		Sample string
		Pin    string `json:"plan_hash"`
	}
	e = json.Unmarshal([]byte(call("", 200)), &result)
	encoded, _ := json.Marshal(content)
	if e != nil || result.Pin != plan.Hash() || result.Sample != strings.Replace(raw, `"old"`, string(encoded), 1) {
		t.Fatal(e, result)
	}
	parsed, e := al.Decode([]byte(result.Sample))
	if e != nil || parsed.(al.Inputs)["text"] != content {
		t.Fatal(e, parsed)
	}
	call("http://127.0.0.1:7072", 403)
	body["port"] = "n"
	call("", 422)
	body["port"] = "text"
	body["sample"] = strings.Replace(raw, `"old"`, "0", 1)
	call("", 422)
	body["sample"] = strings.Replace(raw, `"n":9223372036854775807`, `"n":"not-int64"`, 1)
	call("", 422)
	body["sample"] = strings.Replace(raw, `"\u0074ext"`, `"unregistered"`, 1)
	call("", 422)
	body["sample"] = raw
	body["expected_plan"] = strings.Repeat("0", 64)
	call("", 422)
	body["expected_plan"] = plan.Hash()
	body["text"] = strings.Repeat("a", maxSampleTextFile+1)
	call("", 413)
	body["text"] = content
	body["name"] = "private path"
	call("", 400)
}
