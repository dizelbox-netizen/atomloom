package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/internal/applock"
)

func TestStudioInspectLockedAppRouteOnlyExactContract(t *testing.T) {
	var calls atomic.Int32
	var atoms al.Registry
	e := atoms.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.counting", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "secret": al.String}, Output: al.Records, Effect: al.Pure},
		Apply:      func(ctx context.Context, in al.Inputs) (any, error) { calls.Add(1); return in["rows"], nil },
	})
	if e != nil {
		t.Fatal(e)
	}
	const sentinel = "synthetic-literal-not-in-contract"
	const manifest = `{"schema":3,"name":"demo","operations":{"fixture.echo@1.0.0":{"schema":1,"name":"echo","inputs":{"rows":"records"},"steps":[{"id":"real_step","use":"fixture.counting@1.0.0","with":{"rows":{"ref":"inputs.rows"},"secret":{"value":"` + sentinel + `"}}}],"outputs":{"result":{"ref":"steps.real_step"}}}},"routes":[{"method":"POST","path":"/rows","use":"fixture.echo@1.0.0","format":"json","output":"result","request_records":{"rows":{"max_items":1,"fields":{"n":"int64"}}},"response_records":{"max_items":2,"fields":{"ok":"bool","n":"int64"}}}]}`
	app, e := apphost.Compile([]byte(manifest), atoms.Snapshot())
	if e != nil {
		t.Fatal(e)
	}
	lk, e := applock.FromReport([]byte(manifest), nil, app.Report())
	if e != nil {
		t.Fatal(e)
	}
	marshal := func(v any) string {
		t.Helper()
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	pin := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	raw := marshal(lk) + "\n"
	base := al.Inputs{"action": "inspect_locked_app_route", "manifest": manifest, "lock": raw, "lock_sha256": pin(raw), "method": "POST", "path": "/rows"}
	wb := local{snapshot: atoms.Snapshot(), slots: make(chan struct{}, 1)}
	send := func(want int, path string, origin []string, m al.Inputs) string {
		t.Helper()
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, bytes.NewBufferString(marshal(m)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		for _, value := range origin {
			req.Header.Add("Origin", value)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), sentinel) || calls.Load() != 0 {
			t.Fatalf("unexpected status/body/dispatch: %d %s %d", w.Code, w.Body.String(), calls.Load())
		}
		return w.Body.String()
	}
	origin := []string{"http://127.0.0.1:7071"}
	body := send(200, "/api/authoring", origin, base)
	c := app.Contract().Routes[0]
	expected := al.Inputs{"contract_version": 1, "name": "demo", "method": "POST", "path": "/rows", "plan_sha256": c.PlanHash, "output_name": "result", "request_encoding": "json_body", "response_media_type": "application/json", "input_schema_json": marshal(c.InputSchema), "output_schema_json": marshal(c.OutputSchema)}
	if body != marshal(expected) || !strings.Contains(body, "-9223372036854775808") || !strings.Contains(body, "9223372036854775807") {
		t.Fatal(body)
	}
	send(403, "/api/authoring", nil, base)
	send(403, "/api/authoring", []string{"null"}, base)
	send(403, "/api/authoring", []string{"http://127.0.0.1:7072"}, base)
	send(403, "/api/authoring", []string{origin[0], origin[0]}, base)
	send(400, "/api/authoring?", origin, base)
	for _, tc := range []struct {
		k      string
		v      any
		status int
		code   string
	}{
		{"sample", sentinel, 400, "invalid_input"},
		{"path", "//rows", 400, "invalid_input"},
		{"method", "PUT", 400, "invalid_input"},
		{"path", "/unknown", 422, "policy_denied"},
		{"method", "GET", 422, "policy_denied"},
		{"manifest", manifest + " ", 422, "conflict"},
		{"lock", raw + " ", 422, "conflict"},
		{"lock_sha256", strings.Repeat("0", 64), 422, "conflict"},
		{"manifest", strings.Repeat("x", applock.MaxBytes+1), 413, "limit"},
		{"lock", strings.Repeat("x", applock.MaxBytes+1), 413, "limit"},
	} {
		m := maps.Clone(base)
		m[tc.k] = tc.v
		if got := send(tc.status, "/api/authoring", origin, m); !strings.Contains(got, `"code":"`+tc.code+`"`) {
			t.Fatal(got)
		}
	}
	m := maps.Clone(base)
	m["lock"] = `{"schema":1,"schema":1}`
	m["lock_sha256"] = pin(m["lock"].(string))
	send(422, "/api/authoring", origin, m)
	lk.PackSHA256 = []string{strings.Repeat("1", 64)}
	m["lock"] = marshal(lk)
	m["lock_sha256"] = pin(m["lock"].(string))
	if got := send(422, "/api/authoring", origin, m); !strings.Contains(got, `"code":"policy_denied"`) {
		t.Fatal(got)
	}
	lk.PackSHA256 = []string{}
	lk.Routes[0].Output = "not_result" // Valid lock structure but not the actual compiled route.
	m["lock"] = marshal(lk)
	m["lock_sha256"] = pin(m["lock"].(string))
	if got := send(422, "/api/authoring", origin, m); !strings.Contains(got, `"code":"conflict"`) {
		t.Fatal(got)
	}
}
