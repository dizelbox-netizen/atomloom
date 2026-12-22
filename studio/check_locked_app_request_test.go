package studio

import (
	"context"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/applock"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioCheckLockedAppRequestWithoutDispatch(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, e := os.ReadFile("../examples/app-request-object/" + name)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	const plan = "f8dcade942f6219d1ee4aef4e08a640e0031f5b37734ae98db531b9fa6ec2bb6"
	const lockSHA = "89fc239d44d81cddb357b0515e08bb4d67618d9dac7809158b585d11a7503c84"
	manifest, lock, input := read("app.json"), read("app.lock.json"), read("input.json")
	var standard, counting al.Registry
	if e := std.Register(&standard); e != nil {
		t.Fatal(e)
	}
	descriptor, ok := standard.Snapshot().Lookup("object.get_records@1.0.0")
	if !ok {
		t.Fatal("missing review fixture atom")
	}
	var calls atomic.Int32
	if e := counting.Register(al.Func{Descriptor: descriptor,
		Apply: func(context.Context, al.Inputs) (any, error) {
			calls.Add(1)
			return nil, al.Reject(al.Failed)
		},
	}); e != nil {
		t.Fatal(e)
	}
	wb := local{snapshot: counting.Snapshot(), slots: make(chan struct{}, 1)}
	base := al.Inputs{
		"action": "check_locked_app_request", "manifest": manifest, "lock": lock, "lock_sha256": lockSHA,
		"method": "POST", "path": "/review", "expect_plan": plan, "sample_json": input,
	}
	const origin = "http://127.0.0.1:7071"
	send := func(url string, origins []string, m al.Inputs, canceled bool, status int, expected string) {
		t.Helper()
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", origin+url, strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		for _, v := range origins {
			req.Header.Add("Origin", v)
		}
		if canceled {
			ctx, cancel := context.WithCancel(req.Context())
			cancel()
			req = req.WithContext(ctx)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" ||
			w.Body.String() != expected || calls.Load() != 0 {
			t.Fatalf("status %d, body %q, calls %d; want %d %q, zero calls", w.Code, w.Body.String(), calls.Load(), status, expected)
		}
	}
	errorBody := func(code string) string { return `{"error":{"code":"` + code + `","node":"","stage":"atom"}}` + "\n" }
	origins := []string{origin}
	const url = "/api/authoring"
	send(url, origins, base, false, 200, `{"method":"POST","path":"/review","plan_sha256":"`+plan+`","status":"admitted"}`)
	send(url, origins, base, true, 422, errorBody("canceled"))
	send(url, nil, base, false, 403, errorBody("policy_denied"))
	send(url, []string{origin, origin}, base, false, 403, errorBody("policy_denied"))
	send(url+"?", origins, base, false, 400, errorBody("invalid_input"))
	send(url+"?a=1", origins, base, false, 404, "404 page not found\n")
	send("/api/%61uthoring", origins, base, false, 404, "404 page not found\n")
	for _, tc := range []struct {
		name   string
		set    al.Inputs
		status int
		code   string
	}{
		{"GET", al.Inputs{"method": "GET"}, 400, "invalid_input"},
		{"extra", al.Inputs{"execute": true}, 400, "invalid_input"},
		{"unknown route", al.Inputs{"path": "/other"}, 422, "policy_denied"},
		{"lock pin", al.Inputs{"lock_sha256": strings.Repeat("0", 64)}, 422, "conflict"},
		{"stale schema", al.Inputs{"manifest": strings.Replace(manifest, `"max_items":2`, `"max_items":3`, 1)}, 422, "conflict"},
		{"plan before parsing", al.Inputs{"expect_plan": strings.Repeat("0", 64), "sample_json": "sentinel-not-json"}, 422, "conflict"},
		{"duplicate sample", al.Inputs{"sample_json": `{"duplicate":1,"duplicate":2}`}, 422, "invalid_input"},
		{"missing nullable", al.Inputs{"sample_json": strings.Replace(input, `"note":null,`, "", 1)}, 422, "invalid_input"},
		{"overflow", al.Inputs{"sample_json": strings.Replace(input, "9223372036854775807", "9223372036854775808", 1)}, 422, "invalid_input"},
		{"cap", al.Inputs{"sample_json": strings.Repeat("s", applock.MaxBytes+1)}, 413, "limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := maps.Clone(base)
			maps.Copy(m, tc.set)
			send(url, origins, m, false, tc.status, errorBody(tc.code))
		})
	}
}
