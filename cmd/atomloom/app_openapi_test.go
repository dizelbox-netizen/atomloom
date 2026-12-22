package main

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestAppOpenAPICLI(t *testing.T) {
	manifest := []byte(`{"schema":1,"name":"wire-fixture","operations":{
"fixture.amount@1.0.0":{"schema":1,"name":"exact_money","inputs":{"amount":"money"},"steps":[],"outputs":{"result":{"ref":"inputs.amount"}}},
"fixture.count@1.0.0":{"schema":1,"name":"exact_count","inputs":{"count":"int64"},"steps":[],"outputs":{"result":{"ref":"inputs.count"}}}},
"routes":[{"method":"GET","path":"/count","use":"fixture.count@1.0.0","format":"json","output":"result"},
{"method":"POST","path":"/amount","use":"fixture.amount@1.0.0","format":"json","output":"result"}]}`)
	dir := t.TempDir()
	source := filepath.Join(dir, "app.json")
	lock := filepath.Join(dir, "lock.json")
	if e := os.WriteFile(source, manifest, 0600); e != nil {
		t.Fatal(e)
	}
	call := func(want al.Code, args ...string) []byte {
		t.Helper()
		var out, err bytes.Buffer
		rc := execute(t.Context(), args, &out, &err)
		if want == "" {
			if rc != 0 || err.Len() != 0 {
				t.Fatalf("unexpected CLI error %d %s", rc, err.String())
			}
		} else if rc != 1 || out.Len() != 0 || !bytes.Contains(err.Bytes(), []byte(`"code":"`+string(want)+`"`)) {
			t.Fatalf("want %s: %d, %s, %s", want, rc, out.String(), err.String())
		}
		return out.Bytes()
	}
	l := call("", "app-lock", source)
	if e := os.WriteFile(lock, l, 0600); e != nil {
		t.Fatal(e)
	}
	pin := appShadowSHA(l)
	raw := call("", "app-openapi", source, "--lock", lock, "--lock-sha256", pin)
	if !bytes.Equal(raw, call("", "app-openapi", source, "--lock", lock, "--lock-sha256", pin)) {
		t.Fatal("nondeterministic OpenAPI")
	}
	call(al.Conflict, "app-openapi", source, "--lock", lock, "--lock-sha256", strings.Repeat("0", 64))
	for _, token := range []string{`"minimum":-9223372036854775808`, `"maximum":9223372036854775807`, `"format":"int64"`, `"pattern":"^[A-Z]{3}$"`, `"required":["currency","minor"]`} {
		if !bytes.Contains(raw, []byte(token)) {
			t.Fatalf("missing exact schema token %s", token)
		}
	}
	value, e := al.Decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	paths := value.(al.Inputs)["paths"].(al.Inputs)
	get := paths["/count"].(al.Inputs)["get"].(al.Inputs)
	if get["requestBody"] != nil || get["parameters"].([]any)[0].(al.Inputs)["in"] != "query" {
		t.Fatal("wrong GET encoding")
	}
	post := paths["/amount"].(al.Inputs)["post"].(al.Inputs)
	if post["parameters"] != nil || post["requestBody"].(al.Inputs)["required"] != true {
		t.Fatal("wrong POST encoding")
	}
	reg := std.Registry()
	if e = webdata.Register(reg); e != nil {
		t.Fatal(e)
	}
	s := reg.Snapshot()
	ops, e := (al.Compiler{Atoms: s}).Invoke(t.Context(), "openapi.operations@1.0.0", al.Inputs{"text": string(raw)}, al.Limits{})
	if e != nil || len(ops.([]any)) != 2 {
		t.Fatalf("OpenAPI inventory failed: %v %v", ops, e)
	}
	app, e := apphost.Compile(manifest, s)
	if e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("POST", "/amount", strings.NewReader(`{"amount":{"currency":"USD","minor":9223372036854775807}}`))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, r)
	if rec.Code != 200 || string(rec.Body.Bytes()) != `{"currency":"USD","minor":9223372036854775807}` {
		t.Fatalf("expected raw HTTP Money port, got %d %s", rec.Code, rec.Body.String())
	}
	if e = os.WriteFile(source, append(bytes.Clone(manifest), ' '), 0600); e != nil {
		t.Fatal(e)
	}
	call(al.Conflict, "app-openapi", source, "--lock", lock, "--lock-sha256", pin)
}

func TestAppOpenAPIOperationIDs(t *testing.T) {
	header := `{"schema":1,"name":"operation-fixture","operations":{"fixture.echo@1.0.0":{"schema":1,"name":"same","inputs":{"n":"int64"},"steps":[],"outputs":{"result":{"ref":"inputs.n"}}}},"routes":[`
	routes := []string{
		`{"method":"GET","path":"/count/a","use":"fixture.echo@1.0.0","format":"json","output":"result"}`,
		`{"method":"POST","path":"/count_a","use":"fixture.echo@1.0.0","format":"json","output":"result"}`,
		`{"method":"GET","path":"/count_a","use":"fixture.echo@1.0.0","format":"json","output":"result"}`,
	}
	dir := t.TempDir()
	source, lock := filepath.Join(dir, "app.json"), filepath.Join(dir, "lock.json")
	call := func(want al.Code, args ...string) []byte {
		t.Helper()
		var out, err bytes.Buffer
		rc := execute(t.Context(), args, &out, &err)
		if want == "" {
			if rc != 0 || err.Len() != 0 {
				t.Fatalf("CLI failed: %d %s", rc, err.String())
			}
		} else if rc != 1 || out.Len() != 0 || !strings.Contains(err.String(), `"code":"`+string(want)+`"`) {
			t.Fatalf("expected %s: %d %s %s", want, rc, out.String(), err.String())
		}
		return out.Bytes()
	}
	build := func(routes []string) []byte {
		t.Helper()
		if e := os.WriteFile(source, []byte(header+strings.Join(routes, ",")+` ]}`), 0600); e != nil {
			t.Fatal(e)
		}
		raw := call("", "app-lock", source)
		if e := os.WriteFile(lock, raw, 0600); e != nil {
			t.Fatal(e)
		}
		return raw
	}
	raw := build(routes)
	args := []string{"app-openapi", source, "--lock", lock, "--lock-sha256", appShadowSHA(raw)}
	plain := call("", args...)
	if bytes.Contains(plain, []byte("operationId")) {
		t.Fatal("default exporter changed")
	}
	out := call("", append(args, "--operation-ids")...)
	for _, id := range []string{
		"get_count_a_0de5775de595bcc8b16d5b2f45cab317",
		"get_count_a_bae5473fdf48c8cd1e247a69d6c61699",
		"post_count_a_b3b1c3ad9f3e8db5ab535879b29e7ff6",
	} {
		if bytes.Count(out, []byte(id)) != 1 {
			t.Fatalf("missing unique operation ID %s", id)
		}
	}
	reordered := build([]string{routes[2], routes[0], routes[1]})
	call(al.Conflict, append(args, "--operation-ids")...)
	args[5] = appShadowSHA(reordered)
	if next := call("", append(args, "--operation-ids")...); !bytes.Equal(out, next) {
		t.Fatal("route ordering changed the export")
	}
	if def := call("", args...); !bytes.Equal(plain, def) {
		t.Fatal("route ordering changed the default export")
	}
	if got := appOpenAPIOperationID("POST", "/"+strings.Repeat("x", 199)); len(got) != 64 {
		t.Fatalf("wrong length: %d", len(got))
	}
}
