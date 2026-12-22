package webdata

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

const directHTTP = `loom 1;
formula inspect;
input target: string;
let fetch = http.get@1.0.0(url = $inputs.target);
output body = $steps.fetch;`

const assertedHTTP = `{
  "schema":1, "name":"inspect", "inputs":{"target":"string","blocked":"bool"},
  "steps":[
    {"id":"clean","use":"text.trim@1.0.0","with":{"text":{"ref":"steps.fetch"}}},
    {"id":"fetch","use":"http.get@1.0.0","control":{"op":"assert"},"with":{"url":{"ref":"inputs.target"},"when":{"ref":"steps.ready"}}},
    {"id":"ready","use":"logic.not@1.0.0","with":{"a":{"ref":"inputs.blocked"}}}
  ],"outputs":{"body":{"ref":"steps.clean"}}
}`

func localHTTPFixture(t *testing.T, handler http.HandlerFunc) (string, *x509.CertPool) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return srv.URL, roots
}

func TestRunHTTPSharedPlanAndGuard(t *testing.T) {
	const token = "synthetic.-_~+/42=="
	const target = "/one%2Ftwo?x=1&x=2"
	var calls atomic.Int64
	base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.RequestURI != target || r.Header.Get("Authorization") != "Bearer "+token ||
			len(r.Header.Values("Authorization")) != 1 || r.Header.Get("Cookie") != "" {
			t.Error("unexpected HTTPS request")
		}
		w.Write([]byte("  answer  "))
	})
	if readerTransport().Proxy != nil {
		t.Fatal("reader must not use an environment proxy")
	}
	url := base + target
	in := al.Inputs{"target": url, "blocked": false}
	opts := HTTPOptions{AllowGET: url, Bearer: token}
	registry := std.Registry()
	live, err := runHTTP(t.Context(), registry, []byte(assertedHTTP), in, opts, roots)
	if err != nil || live.Outputs["body"] != "answer" || !slices.Equal(live.Steps, []string{"ready", "fetch", "clean"}) || calls.Load() != 1 {
		t.Fatal(live, err, calls.Load())
	}
	receipt, err := json.Marshal([]any{opts, live})
	if err != nil || bytes.Contains(receipt, []byte(token)) {
		t.Fatal("serialized credential")
	}
	legacy := std.Registry()
	if err := legacy.Register(NewReader(nil).Atom()); err != nil {
		t.Fatal(err)
	}
	compiler := al.Compiler{Atoms: legacy.Snapshot(), Allow: map[al.Effect]bool{al.Read: true}}
	p, err := compiler.CompileJSON([]byte(assertedHTTP))
	if err != nil || live.PlanHash != p.Hash() {
		t.Fatal("Reader.Atom descriptor drift", err)
	}
	replay, err := RunHTTP(t.Context(), std.Registry(), []byte(assertedHTTP), in, HTTPOptions{AllowGET: url, Replay: []byte("  answer  ")})
	if err != nil || !reflect.DeepEqual(live, replay) || calls.Load() != 1 {
		t.Fatal(replay, err, calls.Load())
	}
	// Even the original registry and guard cannot reuse a completed run.
	compiler.Atoms = registry.Snapshot()
	old, err := compiler.CompileJSON([]byte(assertedHTTP))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Execute(t.Context(), in, al.Limits{Guard: singleGETGuard(old.Hash(), "fetch", url)}); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	for _, mode := range []HTTPOptions{{AllowGET: url}, {AllowGET: url, Replay: []byte{}}} {
		for _, data := range []al.Inputs{
			{"target": url + "&x=3", "blocked": false}, {"target": base + "/one/two?x=1&x=2", "blocked": false},
			{"target": url, "blocked": true}, {"target": url, "blocked": "false"},
		} {
			got, err := runHTTP(t.Context(), std.Registry(), []byte(assertedHTTP), data, mode, roots)
			if err == nil || got.Outputs != nil {
				t.Fatal(got, err)
			}
		}
	}
	if calls.Load() != 1 {
		t.Fatal("unauthorized request reached the server", calls.Load())
	}
}

func TestRunHTTPResponseBoundary(t *testing.T) {
	const secret = "synthetic.bearer"
	var calls atomic.Int64
	base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/ok":
			if r.Header.Get("Authorization") != "" {
				t.Error("bearer carried into anonymous request")
			}
			w.Write([]byte("ok"))
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusTemporaryRedirect)
		case "/denied":
			http.Error(w, secret, http.StatusForbidden)
		case "/echo":
			w.Write([]byte(r.Header.Get("Authorization")))
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			zip := gzip.NewWriter(w)
			zip.Write(bytes.Repeat([]byte("x"), (1<<20)+1))
			zip.Close()
		case "/other":
			w.Header().Set("Content-Encoding", "br")
			w.Write([]byte("body"))
		case "/binary":
			w.Write([]byte{0xff})
		default:
			t.Error("unexpected request")
		}
	})
	for _, tc := range []struct {
		path string
		code al.Code
	}{
		{"/redirect", al.Unavailable}, {"/denied", al.Unavailable}, {"/echo", al.Denied}, {"/gzip", al.Limit},
		{"/other", al.Unavailable}, {"/binary", al.Invalid}, {"/ok", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			prior := calls.Load()
			opts := HTTPOptions{AllowGET: base + tc.path, Bearer: secret}
			if tc.path == "/ok" {
				opts.Bearer = ""
			}
			got, err := runHTTP(t.Context(), std.Registry(), []byte(directHTTP), al.Inputs{"target": opts.AllowGET}, opts, roots)
			if calls.Load() != prior+1 {
				t.Fatalf("wanted one HTTP request, got %d", calls.Load()-prior)
			}
			if tc.code == "" {
				if err != nil || got.Outputs["body"] != "ok" {
					t.Fatal(got, err)
				}
			} else if !al.Is(err, tc.code) || got.Outputs != nil || strings.Contains(err.Error(), secret) {
				t.Fatal(tc.path, err)
			}
		})
	}
}

func TestRunHTTPRejectBeforeDispatch(t *testing.T) {
	var calls atomic.Int64
	base, roots := localHTTPFixture(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	opts := HTTPOptions{AllowGET: base}
	in := al.Inputs{"target": base}
	const fetch = "let fetch = http.get@1.0.0(url = $inputs.target);"
	for _, source := range []string{
		"loom 1; formula empty; input target: string; output result = $inputs.target;",
		strings.Replace(directHTTP, fetch, fetch+" let two = http.get@1.0.0(url = $inputs.target);", 1),
		strings.Replace(assertedHTTP, `"op":"assert"`, `"op":"if","cases":{"else":"http.get@1.0.0"}`, 1),
		strings.Replace(directHTTP, fetch, fetch+" let extra = synthetic.read@1.0.0(url = $inputs.target);", 1),
	} {
		r := std.Registry()
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: "synthetic.read", Version: "1.0.0", Effect: al.Read,
			Inputs: al.Ports{"url": al.String}, Output: al.String, Capabilities: []string{"synthetic.read"}},
			Apply: func(context.Context, al.Inputs) (any, error) { calls.Add(1); return "bad", nil }}); err != nil {
			t.Fatal(err)
		}
		got, err := runHTTP(t.Context(), r, []byte(source), in, opts, roots)
		if !al.Is(err, al.Denied) || got.Outputs != nil {
			t.Fatal(got, err)
		}
	}
	for _, value := range []string{"", "http://example.invalid", base + "#", base + "#fragment", base + "\r\nHeader: x", base + "/%zz", base + "/bad path",
		"https://user:pass@example.invalid/", "https://user@example.invalid/", "https://[::1%25local]/", "https://bad:0/", "https:///path", "https:example.invalid"} {
		// The invalid cases use an offline payload as a second safety boundary.
		_, err := RunHTTP(t.Context(), std.Registry(), []byte(directHTTP), al.Inputs{"target": value}, HTTPOptions{AllowGET: value, Replay: []byte("x")})
		if !al.Is(err, al.Denied) {
			t.Fatal("invalid URL accepted", value, err)
		}
	}
	for _, opt := range []HTTPOptions{
		{AllowGET: base, Bearer: "header\nsecond"}, {AllowGET: base, Bearer: "abc def"}, {AllowGET: base, Bearer: "="},
		{AllowGET: base, Bearer: "token", Replay: []byte{}}, {AllowGET: base, Bearer: strings.Repeat("x", MaxHTTPBearerBytes+1)},
		{AllowGET: base, Replay: []byte{0xff}}, {AllowGET: base, Replay: make([]byte, (1<<20)+1)},
	} {
		if _, err := runHTTP(t.Context(), std.Registry(), []byte(directHTTP), in, opt, roots); err == nil {
			t.Error("invalid options accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := RunHTTP(ctx, std.Registry(), []byte(directHTTP), in, opts); !al.Is(err, al.Canceled) {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatalf("rejected input made %d requests", calls.Load())
	}
}
