package main

import (
	"crypto/x509"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// All authority and credentials in this fixture live under t.TempDir.
// A single network endpoint serves two separately authorized GET steps.
type hostReadFixture struct {
	s                               *service
	root, dir, grantFile, tokenFile string
	roots                           *x509.CertPool
	grant, scope, query             al.Inputs
	calls, connections              atomic.Int64
}

func writeHostFixture(t *testing.T, path string, value any) {
	t.Helper()
	raw, ok := value.(string)
	if !ok {
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		raw = string(b)
	}
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}

func newHostReadFixture(t *testing.T, onRead func(*hostReadFixture, int64, *http.Request)) *hostReadFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "grants")
	if err = initializeHTTP(dir); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	f := &hostReadFixture{s: newService(), root: root, dir: dir, grantFile: filepath.Join(dir, key+".json"),
		tokenFile: filepath.Join(dir, "sample.token"), roots: x509.NewCertPool()}
	const path = "/items/box%2F3?kind=a&kind=b"
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := f.calls.Add(1)
		if r.Method != http.MethodGet || r.RequestURI != path || r.TLS == nil || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request, URL or cookie")
		}
		if onRead != nil {
			onRead(f, n, r)
		}
		w.Header().Set("Set-Cookie", "unused=1")
		switch r.Header.Get("Authorization") {
		case "Bearer synthetic-first":
			io.WriteString(w, "first")
		case "Bearer synthetic-second":
			io.WriteString(w, "second")
		default:
			t.Error("unexpected credential")
		}
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			f.connections.Add(1)
		}
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	f.roots.AddCert(srv.Certificate())
	f.s.httpHost = newHTTPHost(dir, f.roots)
	t.Cleanup(func() { f.s.httpHost.pool.Close() })
	target := srv.URL + path
	doc := al.New("read_status", al.Ports{"target": al.String})
	args := al.Args{"url": al.Ref("inputs.target")}
	doc.Add("before", "http.get@1.0.0", args)
	doc.Outputs["value"] = doc.Add("after", "http.get@1.0.0", args, "before")
	gets := []any{al.Inputs{"step": "before", "url": target}, al.Inputs{"step": "after", "url": target}}
	input := al.Inputs{"target": target}
	plan := postJSON(t, f.s, "/v2", al.Inputs{"action": "http_plan", "protocol": 2, "request_id": "plan",
		"document": doc, "input": al.Inputs{"input": input, "gets": gets}}, 200)["result"].(al.Inputs)
	hash := plan["plan_sha256"].(string)
	f.scope = al.Inputs{"skill": "read-status", "skill_sha256": strings.Repeat("c", 64), "binding_rev": int64(7),
		"formula": "read_status", "version": int64(3), "hash": hash, "input": input}
	f.grant = al.Inputs{"scope": f.scope, "gets": gets, "expires": time.Now().Add(time.Hour).Unix(), "credential": "sample"}
	writeHostFixture(t, f.tokenFile, "synthetic-first")
	writeHostFixture(t, f.grantFile, f.grant)
	f.query = al.Inputs{"protocol": 2, "request_id": "inspect", "action": "http_check", "key": key,
		"document": doc, "expect_plan": hash, "input": al.Inputs{"scope": f.scope}}
	return f
}

func (f *hostReadFixture) check(t *testing.T) string {
	t.Helper()
	before, conns := f.calls.Load(), f.connections.Load()
	got := postJSON(t, f.s, "/v2", f.query, 200)["result"].(al.Inputs)
	rev, _ := got["revision"].(string)
	raw, _ := json.Marshal(got)
	if got["mode"] != "http_check" || got["write"] != false || got["hash"] != f.query["expect_plan"] ||
		!planPin.MatchString(rev) || got["expires"] != f.grant["expires"] || len(got["steps"].([]any)) != 2 ||
		len(got) != 6 || strings.Contains(string(raw), "synthetic-") || strings.Contains(string(raw), "https://") ||
		f.calls.Load() != before || f.connections.Load() != conns {
		t.Fatal("unexpected preflight response or network access", got)
	}
	return rev
}

func (f *hostReadFixture) execute(rev string) al.Inputs {
	q := maps.Clone(f.query)
	q["request_id"], q["action"], q["run"] = "run-request", "http_execute", "test-run"
	q["input"] = al.Inputs{"scope": f.scope, "revision": rev}
	return q
}

func (f *hostReadFixture) reject(t *testing.T, q al.Inputs) {
	t.Helper()
	before, conns := f.calls.Load(), f.connections.Load()
	reply := postJSON(t, f.s, "/v2", q, 422)
	raw, _ := json.Marshal(reply)
	if reply["state"] != "failed" || reply["result"] != nil || reply["error"] == nil || strings.Contains(string(raw), "synthetic-") ||
		strings.Contains(string(raw), f.dir) || before != f.calls.Load() || conns != f.connections.Load() {
		t.Fatal("rejected request leaked authority or reached the network", reply)
	}
}

func TestPrivateHTTPProtocol(t *testing.T) {
	f := newHostReadFixture(t, nil)
	live := f.execute(f.check(t))
	for _, base := range []al.Inputs{f.query, live} {
		q := maps.Clone(base)
		q["protocol"] = 1
		postJSON(t, f.s, "/v1", q, 422)
		f.reject(t, q)
		postJSON(t, f.s, "/v1", base, 422)
		postJSON(t, newService(), "/v2", base, 422)
		for _, field := range []string{"protocol", "request_id", "key", "document", "input", "expect_plan", "action"} {
			q = maps.Clone(base)
			delete(q, field)
			f.reject(t, q)
		}
		for _, field := range []string{"config", "connectors", "answers", "statuses", "checkpoint", "Expect_Plan", "Key", "grant", "bearer", "transport", "url"} {
			q = maps.Clone(base)
			q[field] = nil
			f.reject(t, q)
		}
		for _, field := range []string{"key", "expect_plan"} {
			for _, bad := range []any{"../elsewhere", strings.Repeat("A", 64), strings.Repeat("a", 63), false, nil} {
				q = maps.Clone(base)
				q[field] = bad
				f.reject(t, q)
			}
		}
		for _, field := range []string{"gets", "post", "operation", "bearer", "credential", "headers", "live"} {
			q = maps.Clone(base)
			in := maps.Clone(base["input"].(al.Inputs))
			in[field] = nil
			q["input"] = in
			f.reject(t, q)
		}
	}
	q := maps.Clone(f.query)
	q["run"] = nil
	f.reject(t, q)
	q = maps.Clone(f.query)
	q["input"] = live["input"]
	f.reject(t, q)
	for _, bad := range []any{"", nil, "invalid run", strings.Repeat("a", 97)} {
		q = maps.Clone(live)
		q["run"] = bad
		f.reject(t, q)
	}
	q = maps.Clone(live)
	delete(q, "run")
	f.reject(t, q)
	q = maps.Clone(live)
	q["input"] = f.query["input"]
	f.reject(t, q)
	if f.calls.Load() != 0 || f.connections.Load() != 0 || len(f.s.runs) != 0 {
		t.Fatal("protocol violation reached the transport")
	}
}

func TestPrivateHTTPScopeAndPin(t *testing.T) {
	f := newHostReadFixture(t, nil)
	live := f.execute(f.check(t))
	for _, base := range []al.Inputs{f.query, live} {
		for name, bad := range (al.Inputs{"skill": "other", "skill_sha256": strings.Repeat("b", 64), "binding_rev": 8, "version": 1,
			"formula": "other", "hash": strings.Repeat("0", 64), "input": al.Inputs{"target": "https://example.invalid/"}, "extra": true}) {
			q := maps.Clone(base)
			fields := maps.Clone(q["input"].(al.Inputs))
			scope := maps.Clone(f.scope)
			scope[name] = bad
			fields["scope"] = scope
			q["input"] = fields
			f.reject(t, q)
		}
		q := maps.Clone(base)
		q["expect_plan"] = strings.Repeat("0", 64)
		f.reject(t, q)
		// Same name, input and step IDs but different output wiring.
		changed := al.New("read_status", al.Ports{"target": al.String})
		args := al.Args{"url": al.Ref("inputs.target")}
		changed.Outputs["value"] = changed.Add("before", "http.get@1.0.0", args)
		changed.Add("after", "http.get@1.0.0", args, "before")
		q = maps.Clone(base)
		q["document"] = changed
		f.reject(t, q)
	}
	// Even a matching on-disk grant cannot change the compiled port types.
	f.scope["input"] = al.Inputs{"target": false}
	writeHostFixture(t, f.grantFile, f.grant)
	f.reject(t, f.query)
}

func TestPrivateHTTPReadAndRotation(t *testing.T) {
	f := newHostReadFixture(t, nil)
	if f.connections.Load() != 0 || f.calls.Load() != 0 {
		t.Fatal("planning contacted the service")
	}
	first := f.check(t)
	if f.check(t) != first {
		t.Fatal("unchanged grant revision drifted")
	}
	run := func(rev, body string, calls, conns int64) {
		t.Helper()
		q := f.execute(rev)
		got := postJSON(t, f.s, "/v2", q, 200)["result"].(al.Inputs)
		raw, _ := json.Marshal(got)
		if got["mode"] != "http_execute" || got["revision"] != rev || got["run"] != q["run"] || got["write"] != false ||
			got["outputs"].(al.Inputs)["value"] != body || got["hash"] != q["expect_plan"] || strings.Contains(string(raw), "synthetic-") ||
			f.calls.Load() != calls || f.connections.Load() != conns || len(f.s.runs) != 0 {
			t.Fatal(got, f.calls.Load(), f.connections.Load())
		}
	}
	run(first, "first", 2, 1)
	run(first, "first", 4, 1)
	writeHostFixture(t, f.tokenFile, "synthetic-second")
	f.reject(t, f.execute(first))
	second := f.check(t)
	if second == first {
		t.Fatal("token rotation kept the same revision")
	}
	run(second, "second", 6, 2)
	f.grant["expires"] = time.Now().Add(2 * time.Hour).Unix()
	writeHostFixture(t, f.grantFile, f.grant)
	f.reject(t, f.execute(second))
	third := f.check(t)
	if third == second {
		t.Fatal("updated permission kept the same revision")
	}
	run(third, "second", 8, 3)
	f.s.httpHost.pool.Close()
	f.s.httpHost = newHTTPHost(f.dir, f.roots)
	f.reject(t, f.execute(third))
	current := f.check(t)
	if current == third {
		t.Fatal("revision survived a host restart")
	}
	f.grant["expires"] = time.Now().Add(-time.Second).Unix()
	writeHostFixture(t, f.grantFile, f.grant)
	f.reject(t, f.query)
	f.reject(t, f.execute(current))
}

func TestPrivateHTTPFileBoundary(t *testing.T) {
	for _, kind := range []string{"grant", "token"} {
		for _, change := range []string{"permissions", "symlink", "hardlink", "missing", "too-large"} {
			t.Run(kind+"-"+change, func(t *testing.T) {
				f := newHostReadFixture(t, nil)
				live := f.execute(f.check(t))
				file, limit := f.grantFile, al.MaxBytes
				if kind == "token" {
					file, limit = f.tokenFile, webdata.MaxHTTPBearerBytes
				}
				var err error
				switch change {
				case "permissions":
					err = os.Chmod(file, 0644)
				case "symlink":
					if err = os.Rename(file, file+".copy"); err == nil {
						err = os.Symlink(file+".copy", file)
					}
				case "hardlink":
					err = os.Link(file, file+".copy")
				case "missing":
					err = os.Rename(file, file+".copy")
				case "too-large":
					writeHostFixture(t, file, strings.Repeat("x", limit+1))
				}
				if err != nil {
					t.Fatal(err)
				}
				f.reject(t, f.query)
				f.reject(t, live)
			})
		}
	}
	for _, change := range []string{"directory", "parent", "link", "parent-link", "relative"} {
		t.Run(change, func(t *testing.T) {
			f := newHostReadFixture(t, nil)
			live := f.execute(f.check(t))
			var err error
			switch change {
			case "directory":
				err = os.Chmod(f.dir, 0755)
			case "parent":
				err = os.Chmod(f.root, 0755)
			case "link":
				f.s.httpHost.dir = filepath.Join(f.root, "alias")
				err = os.Symlink(f.dir, f.s.httpHost.dir)
			case "parent-link":
				alias := filepath.Join(f.root, "parent")
				err = os.Symlink(f.root, alias)
				f.s.httpHost.dir = filepath.Join(alias, "grants")
			case "relative":
				f.s.httpHost.dir = "grants"
			}
			if err != nil {
				t.Fatal(err)
			}
			f.reject(t, f.query)
			f.reject(t, live)
		})
	}
}

func TestPrivateHTTPGrantValidation(t *testing.T) {
	f := newHostReadFixture(t, nil)
	live := f.execute(f.check(t))
	for key, bad := range (al.Inputs{
		"expires": "never", "bearer": "synthetic-first", "operation": "unbound", "credential": "../sample",
		"gets": []any{al.Inputs{"step": "before", "url": "http://example.invalid/"}}, "unknown": true,
	}) {
		g := maps.Clone(f.grant)
		g[key] = bad
		writeHostFixture(t, f.grantFile, g)
		f.reject(t, f.query)
		f.reject(t, live)
	}
	writeHostFixture(t, f.grantFile, f.grant)
	for _, bad := range []string{"", "synthetic-first\n", "bad token", "invalid=middle"} {
		writeHostFixture(t, f.tokenFile, bad)
		f.reject(t, f.query)
		f.reject(t, live)
	}
	writeHostFixture(t, f.tokenFile, "synthetic-first")
	// Compiling a flat plan does not evaluate atom arguments. The dispatch
	// guard must still enforce the exact grant at the first request.
	f.grant["gets"].([]any)[0].(al.Inputs)["url"] = f.scope["input"].(al.Inputs)["target"].(string) + "&changed=1"
	writeHostFixture(t, f.grantFile, f.grant)
	f.reject(t, f.execute(f.check(t)))
}

func TestPrivateHTTPRevocationDuringExecution(t *testing.T) {
	for _, point := range []int64{1, 2} {
		t.Run([]string{"", "before-second-read", "before-return"}[point], func(t *testing.T) {
			f := newHostReadFixture(t, func(f *hostReadFixture, n int64, _ *http.Request) {
				if n == point {
					if err := os.WriteFile(f.tokenFile, []byte("synthetic-second"), 0600); err != nil {
						t.Error(err)
					}
				}
			})
			rev := f.check(t)
			response := postJSON(t, f.s, "/v2", f.execute(rev), 422)
			if response["result"] != nil || response["error"].(al.Inputs)["code"] != string(al.Denied) ||
				f.calls.Load() != point || len(f.s.runs) != 0 {
				t.Fatal(response, f.calls.Load())
			}
			f.reject(t, f.execute(rev))
		})
	}
}

func TestPrivateHTTPStatusAndCancel(t *testing.T) {
	second := make(chan struct{})
	f := newHostReadFixture(t, func(_ *hostReadFixture, n int64, r *http.Request) {
		if n != 2 {
			return
		}
		close(second)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("request was not canceled")
		}
	})
	live := f.execute(f.check(t))
	raw, err := json.Marshal(live)
	if err != nil {
		t.Fatal(err)
	}
	var q request
	if err = parseV2(raw, &q); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, e := f.s.handle(t.Context(), q)
		done <- e
	}()
	select {
	case <-second:
	case err := <-done:
		t.Fatal("run ended before the second read", err)
	case <-time.After(5 * time.Second):
		t.Fatal("second read did not start")
	}
	status := al.Inputs{"protocol": 2, "request_id": "progress", "action": "status", "run": live["run"]}
	got := postJSON(t, f.s, "/v2", status, 200)["result"].(al.Inputs)
	if got["status"] != "running" || got["completed"] != int64(1) || got["total"] != int64(2) || got["step"] != "before" {
		t.Fatal(got)
	}
	if dup := postJSON(t, f.s, "/v2", live, 422); dup["error"].(al.Inputs)["code"] != string(al.Conflict) {
		t.Fatal(dup)
	}
	status["action"] = "cancel"
	postJSON(t, f.s, "/v2", status, 200)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled run succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop")
	}
	status["action"] = "status"
	if got := postJSON(t, f.s, "/v2", status, 200)["result"].(al.Inputs); got["status"] != "inactive" || f.calls.Load() != 2 {
		t.Fatal(got, f.calls.Load())
	}
}
