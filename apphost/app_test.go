package apphost

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

var fixture = []byte("{\"schema\":1,\"name\":\"demo\",\"operations\":{" +
	"\"demo.echo@1.0.0\":{\"schema\":1,\"name\":\"echo\",\"inputs\":{\"message\":\"string\"},\"steps\":[],\"outputs\":{\"body\":{\"ref\":\"inputs.message\"}}}," +
	"\"demo.child@1.0.0\":{\"schema\":1,\"name\":\"child\",\"inputs\":{\"message\":\"string\"},\"steps\":[{\"id\":\"echo\",\"use\":\"demo.echo@1.0.0\",\"with\":{\"message\":{\"ref\":\"inputs.message\"}}}],\"outputs\":{\"body\":{\"ref\":\"steps.echo\"}}}," +
	"\"demo.plus@1.0.0\":{\"schema\":1,\"name\":\"plus\",\"inputs\":{\"left\":\"int64\",\"right\":\"int64\"},\"steps\":[{\"id\":\"sum\",\"use\":\"integer.add@1.0.0\",\"with\":{\"left\":{\"ref\":\"inputs.left\"},\"right\":{\"ref\":\"inputs.right\"}}}],\"outputs\":{\"sum\":{\"ref\":\"steps.sum\"}}}}," +
	"\"routes\":[{\"method\":\"GET\",\"path\":\"/page\",\"use\":\"demo.echo@1.0.0\",\"format\":\"html\",\"output\":\"body\"}," +
	"{\"method\":\"POST\",\"path\":\"/echo\",\"use\":\"demo.echo@1.0.0\",\"format\":\"text\",\"output\":\"body\"}," +
	"{\"method\":\"POST\",\"path\":\"/sum\",\"use\":\"demo.plus@1.0.0\",\"format\":\"json\",\"output\":\"sum\"}]}")

func compileTest(t *testing.T) *Application {
	t.Helper()
	app, err := Compile(fixture, std.Registry().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestRoutesAndBounds(t *testing.T) {
	app := compileTest(t)
	for _, c := range []struct {
		method, path, ctype, body string
		status                    int
		content                   string
	}{
		{"GET", "/page?message=%3Ch1%3Ehello%3C%2Fh1%3E", "", "", 200, "<h1>hello</h1>"},
		{"GET", "/page?message=one&message=two", "", "", 400, ""},
		{"GET", "/page?extra=one", "", "", 400, ""},
		{"GET", "/page?message=%25", "", "", 200, "%"},
		{"GET", "/%70age?message=ok", "", "", 404, ""},
		{"POST", "/echo", "application/json", "{\"message\":\"hello\"}", 200, "hello"},
		{"POST", "/echo", "text/plain", "{\"message\":\"hello\"}", 415, ""},
		{"POST", "/echo", "application/json", "{\"message\":\"one\",\"message\":\"two\"}", 400, ""},
		{"POST", "/echo", "application/json", strings.Repeat("x", maxBody+1), 413, ""},
		{"POST", "/sum", "application/json", "{\"left\":3,\"right\":4}", 200, "7"},
		{"POST", "/sum", "application/json", "{\"left\":\"3\",\"right\":4}", 422, ""},
		{"DELETE", "/sum", "", "", 405, ""},
		{"GET", "/missing", "", "", 404, ""},
	} {
		t.Run(c.method+" "+c.path+" "+strconvStatus(c.status), func(t *testing.T) {
			r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			r.Header.Set("Content-Type", c.ctype)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if w.Code != c.status || c.content != "" && w.Body.String() != c.content {
				t.Fatalf("status %d body %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
				t.Fatal("missing CSP")
			}
			if w.Code == 405 && w.Header().Get("Allow") != "POST" {
				t.Fatal(w.Header())
			}
		})
	}
	v := app.Report()
	delete(v.Operations, "demo.echo@1.0.0")
	delete(v.Routes[0].Inputs, "message")
	if len(app.Report().Operations) != 3 || len(app.Report().Routes[0].Inputs) != 1 {
		t.Fatal("mutable report")
	}
}

func strconvStatus(n int) string { return http.StatusText(n) }

func TestRejectInvalidDefinitions(t *testing.T) {
	for _, change := range [][2]string{
		{"\"schema\":1,\"name\"", "\"schema\":1,\"schema\":1,\"name\""},
		{"\"name\":\"demo\"", "\"Name\":\"demo\""},
		{"\"path\":\"/page\"", "\"path\":\"/../page\""},
		{"\"format\":\"json\",\"output\":\"sum\"", "\"format\":\"html\",\"output\":\"sum\""},
		{"\"output\":\"sum\"", "\"output\":\"absent\""},
		{"demo.echo@1.0.0", "text.trim@1.0.0"},
		{"\"use\":\"demo.echo@1.0.0\",\"with\"", "\"use\":\"demo.child@1.0.0\",\"with\""},
	} {
		// When changing an operation key replace its references too.
		b := strings.ReplaceAll(string(fixture), change[0], change[1])
		if b == string(fixture) {
			t.Fatalf("test not applied: %s", change[0])
		}
		if _, err := Compile([]byte(b), std.Registry().Snapshot()); err == nil {
			t.Fatalf("accepted case %s", change[1])
		}
	}
	stdlib := std.Registry()
	if err := stdlib.Register(al.Func{Descriptor: al.Spec{Name: "host.call", Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int,
		Effect: al.Read, Capabilities: []string{"host.call"}}, Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("executed at compile"); return nil, nil }}); err != nil {
		t.Fatal(err)
	}
	b := strings.ReplaceAll(string(fixture), "integer.add@1.0.0", "host.call@1.0.0")
	if _, err := Compile([]byte(b), stdlib.Snapshot()); !al.Is(err, al.Denied) {
		t.Fatalf("expected denial, got %v", err)
	}
}

func TestLoopbackHTTPAndShutdown(t *testing.T) {
	app := compileTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := Listen(ctx, "0.0.0.0:0", app); err == nil {
		t.Fatal("accepted public address")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback socket unavailable: %v", err)
	}
	defer l.Close()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, l, app) }()
	client := &http.Client{Timeout: time.Second}
	address := "http://" + l.Addr().String()
	for _, c := range []struct {
		host, origin string
		want         int
	}{{"", "", 200}, {"unexpected.test", "", 403}, {"", "https://foreign.test", 403}} {
		req, err := http.NewRequest("POST", address+"/sum", strings.NewReader("{\"left\":5,\"right\":7}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = c.host
		req.Header.Set("Origin", c.origin)
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != c.want || c.want == 200 && !json.Valid(data) {
			t.Fatalf("%d %s %v", response.StatusCode, data, err)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown hung")
	}
}
