package apphost

import (
	"context"

	"encoding/json"
	"math"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestEnforcedRequestRecordsBothIngresses(t *testing.T) {
	var atoms al.Registry
	var calls atomic.Int32
	err := atoms.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.rows", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure},
		Apply:      func(_ context.Context, in al.Inputs) (any, error) { calls.Add(1); return in["rows"], nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	const v1 = `{"schema":1,"name":"rows","operations":{"fixture.echo@1.0.0":{"schema":1,"name":"echo","inputs":{"rows":"records"},"steps":[{"id":"echo","use":"fixture.rows@1.0.0","with":{"rows":{"ref":"inputs.rows"}}}],"outputs":{"result":{"ref":"steps.echo"}}}},"routes":[{"method":"POST","path":"/rows","use":"fixture.echo@1.0.0","format":"json","output":"result"}]}`
	const clause = `,"request_records":{"rows":{"max_items":2,"fields":{"n":"int64","tag":"string","good":"bool"}}}`
	add := func(s string) string {
		return strings.Replace(s, `"output":"result"}`, `"output":"result"`+clause+"}", 1)
	}
	raw := strings.Replace(add(v1), `"schema":1`, `"schema":2`, 1)
	orig, e := Compile([]byte(v1), atoms.Snapshot())
	if e != nil {
		t.Fatal(e)
	}
	got, e := Compile([]byte(raw), atoms.Snapshot())
	if e != nil {
		t.Fatal(e)
	}
	pin := got.Contract().Routes[0].PlanHash
	if orig.Contract().Routes[0].PlanHash != pin {
		t.Fatal("schema edit changed plan")
	}
	for _, bad := range []string{add(v1), strings.Replace(raw, `"POST"`, `"GET"`, 1),
		strings.Replace(raw, `"format":"json"`, `"format":"html"`, 1),
		strings.Replace(raw, `"request_records":{"rows"`, `"request_records":{"other"`, 1),
		strings.Replace(raw, `"max_items":2`, `"max_items":0`, 1),
		strings.Replace(raw, `"tag":"string"`, `"tag":"object"`, 1),
		strings.Replace(raw, `"request_records":{"rows":{"max_items":2,"fields":{"n":"int64","tag":"string","good":"bool"}}}`, `"request_records":null`, 1)} {
		if app, e := Compile([]byte(bad), atoms.Snapshot()); app != nil || !al.Is(e, al.Invalid) {
			t.Fatal(e, bad)
		}
	}
	http := func(raw string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/rows", strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		got.ServeHTTP(w, req)
		return w
	}
	for _, x := range []struct {
		raw  string
		code al.Code
	}{
		{`{}`, al.Invalid}, {`{"rows":null}`, al.Invalid}, {`{"rows":[null]}`, al.Invalid},
		{`{"rows":[{"n":0,"tag":"x"}]}`, al.Invalid},
		{`{"rows":[{"n":0,"tag":"x","good":true,"extra":0}]}`, al.Invalid},
		{`{"rows":[{"n":"0","tag":"x","good":true}]}`, al.Invalid},
		{`{"rows":[{"n":0,"tag":"x","good":1}]}`, al.Invalid},
		{`{"rows":[{"n":0,"tag":"x","good":true},{"n":0,"tag":"x","good":true},{"n":0,"tag":"x","good":true}]}`, al.Limit},
	} {
		v, e := al.Decode([]byte(x.raw))
		if e != nil {
			t.Fatal(e)
		}
		a, e := got.InvokeRoute(t.Context(), "POST", "/rows", pin, v.(al.Inputs))
		w := http(x.raw)
		if a != nil || !al.Is(e, x.code) || w.Code != 422 || w.Body.String() != `{"error":"`+string(x.code)+`"}`+"\n" || calls.Load() != 0 {
			t.Fatal(a, e, w.Code, w.Body.String(), calls.Load())
		}
	}
	if w := http(`[{"n":0,"tag":"x","good":true}]`); w.Code != 400 || calls.Load() != 0 {
		t.Fatal(w.Code)
	}
	props := got.Contract().Routes[0].InputSchema["properties"].(al.Inputs)
	p := props["rows"].(al.Inputs)
	if p["maxItems"] != int64(2) {
		t.Fatal(p)
	}
	delete(p, "maxItems")
	if got.Contract().Routes[0].InputSchema["properties"].(al.Inputs)["rows"].(al.Inputs)["maxItems"] != int64(2) {
		t.Fatal("export mutates runtime or later contracts")
	}
	in := al.Inputs{"rows": []map[string]any{{"n": int64(math.MinInt64), "tag": "α", "good": true}, {"n": int64(math.MaxInt64), "tag": "", "good": false}}}
	rawInput, e := json.Marshal(in)
	if e != nil {
		t.Fatal(e)
	}
	expected := strings.TrimSuffix(strings.TrimPrefix(string(rawInput), `{"rows":`), "}")
	a, e := got.InvokeRoute(t.Context(), "POST", "/rows", pin, in)
	if e != nil {
		t.Fatal(e)
	}
	v, e := json.Marshal(a["result"])
	if e != nil {
		t.Fatal(e)
	}
	w := http(string(rawInput))
	if string(v) != expected || w.Code != 200 || w.Body.String() != expected || calls.Load() != 2 {
		t.Fatal(string(v), w.Code, w.Body.String(), calls.Load())
	}
}
