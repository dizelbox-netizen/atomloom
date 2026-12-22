package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

type appCheckFailReader struct{}

func (appCheckFailReader) Read([]byte) (int, error) {
	return 0, errors.New("synthetic readonly request sentinel")
}

func TestAppCheckRequestLockedAdmission(t *testing.T) {
	const manifest = `{"schema":2,"name":"admission","operations":{"local.review@1.0.0":{"schema":1,"name":"review","inputs":{"rows":"records"},"steps":[{"id":"check","use":"fixture.safety@1.0.0","with":{"rows":{"ref":"inputs.rows"}}}],"outputs":{"result":{"ref":"steps.check"}}}},"routes":[{"method":"POST","path":"/review","format":"json","use":"local.review@1.0.0","output":"result","request_records":{"rows":{"fields":{"tag":"string","n":"int64"},"max_items":2}}}]}`
	const input = `{"rows":[{"tag":"synthetic request sentinel","n":9223372036854775807},{"tag":"last","n":-9223372036854775808}]}`
	var r al.Registry
	calls := 0
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.safety", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure},
		Apply: func(_ context.Context, i al.Inputs) (any, error) {
			calls++
			rows := i["rows"].([]any)
			if len(rows) != 2 || rows[0].(al.Inputs)["n"] != int64(math.MaxInt64) || rows[1].(al.Inputs)["n"] != int64(math.MinInt64) {
				t.Fatal("actual admission did not preserve integers")
			}
			return nil, al.Reject(al.Invalid)
		}}); e != nil {
		t.Fatal(e)
	}
	s := r.Snapshot()
	temp := t.TempDir()
	appPath, lockPath := filepath.Join(temp, "app.json"), filepath.Join(temp, "lock.json")
	if e := os.WriteFile(appPath, []byte(manifest), 0600); e != nil {
		t.Fatal(e)
	}
	lock, e := appLockCommand(t.Context(), s, []string{"app-lock", appPath})
	if e != nil {
		t.Fatal(e)
	}
	lockRaw, e := json.Marshal(lock)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(lockPath, lockRaw, 0600); e != nil {
		t.Fatal(e)
	}
	p := lock.(appLock).Routes[0].PlanSHA256
	args := []string{"app-check-request", appPath, "POST", "/review", "--lock", lockPath, "--lock-sha256", appShadowSHA(lockRaw), "--expect-plan", p}
	out, e := appInvokeCommand(t.Context(), s, args, strings.NewReader(input))
	expected := `{"status":"admitted","method":"POST","path":"/review","plan_sha256":"` + p + `"}`
	encoded, _ := json.Marshal(out)
	if e != nil || string(encoded) != expected || calls != 0 {
		t.Fatalf("bad receipt/raw projection %s: %v", encoded, e)
	}
	for i, want := range map[int]al.Code{2: al.Invalid, 3: al.Denied, 7: al.Conflict, 9: al.Conflict} {
		copyArgs := append([]string(nil), args...)
		switch i {
		case 2:
			copyArgs[i] = "GET"
		case 3:
			copyArgs[i] = "/unknown"
		default:
			copyArgs[i] = strings.Repeat("0", 64)
		}
		if out, e := appInvokeCommand(t.Context(), s, copyArgs, appInvokeUnread{t}); out != nil || !al.Is(e, want) {
			t.Fatalf("wrong preflight rejection %d: %v", i, e)
		}
	}
	if e := os.WriteFile(appPath, []byte(manifest+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if out, e := appInvokeCommand(t.Context(), s, args, appInvokeUnread{t}); out != nil || !al.Is(e, al.Conflict) {
		t.Fatal("edited manifest accepted", e)
	}
	if e := os.WriteFile(appPath, []byte(manifest), 0600); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, e := appInvokeCommand(ctx, s, args, appInvokeUnread{t}); out != nil || !al.Is(e, al.Canceled) {
		t.Fatal("canceled request not gated", e)
	}
	if out, e := appInvokeCommand(t.Context(), s, args, appCheckFailReader{}); out != nil || !al.Is(e, al.Unavailable) || strings.Contains(e.Error(), "sentinel") {
		t.Fatal("reader failure leaked", e)
	}
	app, e := apphost.Compile([]byte(manifest), s)
	if e != nil {
		t.Fatal(e)
	}
	httpRun := func(raw string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/review", strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}
	for _, example := range []struct {
		json   string
		code   al.Code
		status int
	}{
		{`{"rows":[],"rows":[]}`, al.Invalid, 400},
		{`{"rows":[{"tag":"a","n":"9223372036854775807"}]}`, al.Invalid, 422},
		{`{"rows":[{"tag":"a","n":9223372036854775808}]}`, al.Invalid, 400},
		{`{"rows":[{"tag":"a","n":-9223372036854775809}]}`, al.Invalid, 400},
		{`{"rows":[{"tag":"a","n":1,"extra":true}]}`, al.Invalid, 422},
		{`{"rows":[{"n":1}]}`, al.Invalid, 422},
		{`{"rows":[null]}`, al.Invalid, 422},
		{`{"rows":[{"tag":"a","n":0},{"tag":"b","n":0},{"tag":"c","n":0}]}`, al.Limit, 422},
		{`{"rows":[],"extra":true}`, al.Invalid, 422},
		{strings.Repeat(" ", appInvokeInputBytes+1), al.Limit, 413},
	} {
		if out, e := appInvokeCommand(t.Context(), s, args, strings.NewReader(example.json)); out != nil || !al.Is(e, example.code) {
			t.Fatalf("wrong admission result for expected %s: %v", example.code, e)
		}
		if got := httpRun(example.json); got.Code != example.status {
			t.Fatalf("HTTP ingress disagrees: %v", got.Code)
		}
		if calls != 0 {
			t.Fatal("malformed input dispatched")
		}
	}
	if got := httpRun(input); got.Code != 422 || calls != 1 {
		t.Fatal("actual handler must reject only after admission")
	}
	invoke := append([]string(nil), args...)
	invoke[0] = "app-invoke"
	if out, e := appInvokeCommand(t.Context(), s, invoke, strings.NewReader(input)); out != nil || !al.Is(e, al.Invalid) || calls != 2 {
		t.Fatal("direct invoke parity failed")
	}
}
