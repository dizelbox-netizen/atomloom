package apphost

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const guardedObjectManifest = `{"schema":5,"name":"warehouse","operations":{"local.review@1.0.0":{"schema":1,"name":"review","inputs":{"request":"object"},"steps":[{"id":"result","use":"fixture.copy_request@1.0.0","with":{"request":{"ref":"inputs.request"}}}],"outputs":{"result":{"ref":"steps.result"}}}},"routes":[{"method":"POST","path":"/review","use":"local.review@1.0.0","format":"json","output":"result","request_object":{"request":{"fields":{"warehouse":{"kind":"string","nullable":false},"note":{"kind":"string","nullable":true},"items":{"kind":"records","max_items":2,"fields":{"id":"int64","tag":"string"}}}}}}]}`

func TestRequestObjectClosedAdmission(t *testing.T) {
	var reg al.Registry
	calls := 0
	err := reg.Register(al.Func{Descriptor: al.Spec{Name: "fixture.copy_request", Version: "1.0.0", Inputs: al.Ports{"request": al.Object}, Output: al.Object, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["request"], nil }})
	if err != nil {
		t.Fatal(err)
	}
	app, e := Compile([]byte(guardedObjectManifest), reg.Snapshot())
	if e != nil {
		t.Fatal(e)
	}
	plan := app.Report().Routes[0].Plan
	good := `{"request":{"warehouse":"east","note":null,"items":[{"id":9223372036854775807,"tag":"synthetic"}]}}`
	decode := func(x string) al.Inputs {
		t.Helper()
		v, e := al.Decode([]byte(x))
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	wire := func(src string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "http://127.0.0.1/review", strings.NewReader(src))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	if e := app.CheckPOSTRequest(t.Context(), "/review", plan, decode(good)); e != nil || calls != 0 {
		t.Fatal(e, calls)
	}
	if e := app.CheckPOSTRequest(t.Context(), "/review", strings.Repeat("0", 64), decode(good)); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	for _, bad := range []string{
		strings.Replace(good, `"note":null,`, "", 1),
		strings.Replace(good, `"note":null`, `"note":false`, 1),
		strings.Replace(good, `"note":null`, `"note":null,"unexpected":0`, 1),
		strings.Replace(good, `"id":9223372036854775807`, `"id":"9223372036854775807"`, 1),
		strings.Replace(good, `"tag":"synthetic"`, `"tag":"synthetic","extra":0`, 1),
		strings.Replace(good, `{"id":9223372036854775807,"tag":"synthetic"}`, `{"id":1,"tag":"a"},{"id":2,"tag":"b"},{"id":3,"tag":"c"}`, 1),
	} {
		in := decode(bad)
		if e := app.CheckPOSTRequest(t.Context(), "/review", plan, in); e == nil {
			t.Fatal("preflight admitted bad nested input")
		}
		if got, e := app.InvokeRoute(t.Context(), "POST", "/review", plan, in); got != nil || e == nil {
			t.Fatal(got, e)
		}
		wire(bad, 422)
	}
	if calls != 0 {
		t.Fatal(calls)
	}
	if got, e := app.InvokeRoute(t.Context(), "POST", "/review", plan, decode(good)); e != nil || got["result"].(al.Inputs)["items"].([]any)[0].(al.Inputs)["id"] != int64(9223372036854775807) {
		t.Fatal(got, e)
	}
	if got := wire(good, 200); !strings.Contains(got, "9223372036854775807") || calls != 2 {
		t.Fatal(got, calls)
	}
	property := app.Contract().Routes[0].InputSchema["properties"].(al.Inputs)["request"].(al.Inputs)
	raw, _ := json.Marshal(property)
	if !strings.Contains(string(raw), `"required":["items","note","warehouse"]`) || !strings.Contains(string(raw), `"maxItems":2`) {
		t.Fatal(string(raw))
	}
	for _, bad := range []string{
		strings.Replace(guardedObjectManifest, `"schema":5`, `"schema":4`, 1),
		strings.Replace(guardedObjectManifest, `"request_object":{"request":`, `"request_object":{"unknown":`, 1),
		strings.Replace(guardedObjectManifest, `"nullable":true`, `"nullable":null`, 1),
		strings.Replace(guardedObjectManifest, `"max_items":2`, `"max_items":257`, 1),
		strings.Replace(guardedObjectManifest, `"format":"json"`, `"format":"text"`, 1),
	} {
		if _, e := Compile([]byte(bad), reg.Snapshot()); e == nil {
			t.Fatal("invalid guard compiled")
		}
	}
}
