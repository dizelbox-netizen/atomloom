package webdata

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func browserAPI(t *testing.T, origin string) ([]byte, al.Inputs) {
	t.Helper()
	doc, err := os.ReadFile("../examples/browser-action/api-formula.json")
	if err != nil {
		t.Fatal(err)
	}
	return doc, al.Inputs{"url": origin + "/item", "api": origin + "/api/item", "label": "Finish", "revision": "rev-1"}
}

const openItem = `{"revision":"rev-1","state":"open"}`
const doneItem = `{"revision":"rev-1","state":"done"}`

func TestBrowserProfileAndPlannerShareOperations(t *testing.T) {
	ops := BrowserOperations()
	if len(ops) != len(BrowserSpecs()) {
		t.Fatal(ops)
	}
	for _, spec := range BrowserSpecs() {
		if ops[spec.Key()] == "" {
			t.Fatal(spec.Key())
		}
	}
	doc, input := browserAPI(t, "https://example.invalid")
	ops[getKey] = "click"
	plan, err := PlanBrowser(sequenceRegistry(t), doc, input)
	if err != nil || len(plan.Actions) != 5 {
		t.Fatal(plan, err)
	}
	for _, action := range plan.Actions {
		if action.Op != BrowserOperations()[action.Atom] || action.Atom == getKey && action.Op != "get" {
			t.Fatal(action)
		}
	}
}

func TestBrowserAPIDecisionAndObservation(t *testing.T) {
	doc, input := browserAPI(t, "https://example.invalid")
	r := sequenceRegistry(t)
	for _, tc := range []struct {
		before, after          string
		ready, click, verified bool
	}{
		{openItem, doneItem, true, true, true},
		{openItem, openItem, true, true, false},
		{openItem, doneItem, false, false, true},
		{doneItem, doneItem, true, false, true},
		{strings.Replace(openItem, "rev-1", "rev-2", 1), doneItem, true, false, true},
		{openItem, strings.Replace(doneItem, "rev-1", "rev-2", 1), true, true, false},
	} {
		opts, err := BrowserReplay(al.Inputs{"before": tc.before, "after": tc.after, "ready": tc.ready})
		if err != nil {
			t.Fatal(err)
		}
		got, err := RunBrowser(WithHTTPAuthorization(t.Context(), nil), r, doc, input, opts)
		if err != nil || got.Outputs["verified"] != tc.verified || (got.Delivery == "simulated") != tc.click ||
			got.Checks["enabled"] != tc.click || got.Checks["after_ok"] != tc.verified || len(got.Steps) != 18 {
			t.Fatal(tc, got, err)
		}
	}
	for _, values := range []al.Inputs{
		{"before": true, "after": doneItem, "ready": true},
		{"before": openItem, "ready": true},
		{"before": openItem, "after": doneItem, "ready": "true"},
		{"before": openItem, "after": doneItem, "ready": true, "submit": false},
		{"before": openItem, "after": doneItem, "ready": 1},
		{"before": strings.Repeat("a", 1<<20+1), "after": doneItem, "ready": true},
	} {
		opts, err := BrowserReplay(values)
		if err == nil {
			_, err = RunBrowser(t.Context(), r, doc, input, opts)
		}
		if err == nil {
			t.Fatal("accepted invalid replay")
		}
	}
}

func TestBrowserAPIRequiresProofAndExactPermission(t *testing.T) {
	doc, input := browserAPI(t, "https://example.invalid")
	r := sequenceRegistry(t)
	p, err := PlanBrowser(r, doc, input)
	if err != nil || len(p.Actions) != 5 || p.Actions[1].Op != "get" || p.Actions[4].Op != "get" {
		t.Fatal(p, err)
	}
	for _, api := range []string{
		"https://other.invalid/api/item", "https://example.invalid:8443/api/item", "http://example.invalid/api/item",
		"https://user@example.invalid/api/item", "https://example.invalid/api/item#part", "/api/item",
	} {
		input["api"] = api
		if _, err := PlanBrowser(r, doc, input); err == nil {
			t.Fatal(api)
		}
	}
	input["api"] = "https://example.invalid/api/item"
	for _, edit := range [][2]string{
		{"steps.before_ok", "steps.ready"},
		{"steps.after_ok", "steps.before_ok"},
		{"steps.after_ok", "steps.ready"},
		{"steps.submit", "steps.after"},
		{"inputs.api", "steps.page"},
	} {
		changed := strings.Replace(string(doc), edit[0], edit[1], 1)
		if _, err := PlanBrowser(r, []byte(changed), input); err == nil || changed == string(doc) {
			t.Fatal(edit)
		}
	}
	opts := BrowserOptions{Operation: "one", Scope: p.Scope, Store: &al.Memory{},
		Driver:    browserFake(func(cmd BrowserCommand) (bool, error) { t.Fatal("unexpected access", cmd); return false, nil }),
		Authorize: func(context.Context, BrowserAction) error { t.Fatal("unexpected dispatch"); return nil }}
	if _, err := RunBrowser(t.Context(), r, doc, input, opts); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	opts.AllowGET = true
	opts.HTTPReplay = map[string]string{"after": doneItem, "before": openItem}
	if _, err := RunBrowser(t.Context(), r, doc, input, opts); !al.Is(err, al.Invalid) {
		t.Fatal(err)
	}
	opts.HTTPReplay = nil
	input["api"] = "https://example.invalid/changed"
	if _, err := RunBrowser(t.Context(), r, doc, input, opts); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
}

func TestBrowserAPIRevocationAndRecovery(t *testing.T) {
	var calls, connections, clicks atomic.Int64
	var state atomic.Bool
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" || req.URL.Path != "/api/item" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "Bearer synthetic-api" {
			t.Error("unexpected request")
			w.WriteHeader(400)
			return
		}
		calls.Add(1)
		w.Header().Set("Set-Cookie", "ignored=1")
		if state.Load() {
			io.WriteString(w, doneItem)
		} else {
			io.WriteString(w, openItem)
		}
	}))
	server.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			connections.Add(1)
		}
	}
	server.StartTLS()
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	pool := NewHTTPPool(roots)
	defer pool.Close()
	doc, input := browserAPI(t, server.URL)
	r := sequenceRegistry(t)
	p, err := PlanBrowser(r, doc, input)
	if err != nil {
		t.Fatal(err)
	}
	var allowed []string
	opts := BrowserOptions{AllowGET: true, Bearer: "synthetic-api", Store: &al.Memory{}, Scope: p.Scope, Operation: "denied",
		Authorize: func(_ context.Context, a BrowserAction) error { allowed = append(allowed, a.Step); return nil },
		Driver: browserFake(func(cmd BrowserCommand) (bool, error) {
			if cmd.Op == "get" || cmd.URL != input["url"] {
				t.Fatal(cmd)
			}
			if cmd.Op == "click" {
				clicks.Add(1)
				return false, errors.New("lost ack")
			}
			return true, nil
		})}
	ctx := WithHTTPAuthorization(t.Context(), nil)
	if _, err := pool.RunBrowser(ctx, r, doc, input, opts); !al.Is(err, al.Denied) || calls.Load() != 0 || clicks.Load() != 0 {
		t.Fatal(err, calls.Load(), clicks.Load())
	}
	opts.Operation = "lost"
	allowed = nil
	ctx = WithHTTPAuthorization(t.Context(), func(_ context.Context, step string) error {
		if step == "after" {
			return errors.New("permission revoked")
		}
		return nil
	})
	got, err := pool.RunBrowser(ctx, r, doc, input, opts)
	if !al.Is(err, al.Denied) || got.Delivery != "unknown" || got.Outputs != nil || calls.Load() != 1 || clicks.Load() != 1 ||
		!reflect.DeepEqual(allowed, []string{"page", "before", "ready", "submit", "after"}) {
		t.Fatal(got, err, allowed, calls.Load(), clicks.Load())
	}
	for _, confirmed := range []bool{false, true} {
		state.Store(confirmed)
		got, err = pool.RunBrowser(t.Context(), r, doc, input, opts)
		if err != nil || got.Outputs["verified"] != confirmed || got.Delivery != "unknown" || !got.Recheck || got.Checks != nil || clicks.Load() != 1 {
			t.Fatal(got, err)
		}
	}
	if calls.Load() != 5 || connections.Load() != 1 {
		t.Fatal(calls.Load(), connections.Load())
	}
}

func TestBrowserAPIRejectsUnsafeResponses(t *testing.T) {
	for _, failure := range []string{"redirect", "echo", "oversize", "encoding", "malformed"} {
		t.Run(failure, func(t *testing.T) {
			var calls atomic.Int64
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if calls.Add(1) != 1 {
					t.Error("retried")
					w.WriteHeader(500)
					return
				}
				switch failure {
				case "redirect":
					http.Redirect(w, req, "/elsewhere", 302)
				case "echo":
					fmt.Fprint(w, req.Header.Get("Authorization"))
				case "oversize":
					io.WriteString(w, strings.Repeat("x", 1<<20+1))
				case "encoding":
					w.Header().Set("Content-Encoding", "br")
					io.WriteString(w, openItem)
				case "malformed":
					io.WriteString(w, "broken")
				}
			}))
			defer server.Close()
			doc, input := browserAPI(t, server.URL)
			r := sequenceRegistry(t)
			p, err := PlanBrowser(r, doc, input)
			if err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			pool := NewHTTPPool(roots)
			defer pool.Close()
			opts := BrowserOptions{AllowGET: true, Bearer: "silent-marker", Store: &al.Memory{}, Scope: p.Scope, Operation: "check",
				Authorize: func(context.Context, BrowserAction) error { return nil },
				Driver: browserFake(func(cmd BrowserCommand) (bool, error) {
					if cmd.Op != "open" {
						t.Fatal(cmd)
					}
					return true, nil
				})}
			got, err := pool.RunBrowser(t.Context(), r, doc, input, opts)
			if err == nil || got.Outputs != nil || got.Delivery != "" || calls.Load() != 1 || strings.Contains(err.Error(), "silent-marker") {
				t.Fatal(got, err)
			}
		})
	}
}
