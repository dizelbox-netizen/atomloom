package webdata

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func pooledRead(ctx context.Context, p *HTTPPool, url, bearer string) (HTTPResult, error) {
	return p.RunHTTPSequence(ctx, std.Registry(), []byte(directHTTP), al.Inputs{"target": url},
		HTTPSequenceOptions{Gets: []HTTPGet{{"fetch", url}}, Bearer: bearer})
}

func TestHTTPPoolScope(t *testing.T) {
	var conns, calls atomic.Int64
	closed := make(chan struct{}, 16)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.TLS == nil || r.Method != http.MethodGet || r.Header.Get("Cookie") != "" || r.RequestURI != "/read%2Fkey?a=1&b=2" {
			t.Error("unexpected request or cookie")
		}
		w.Header().Set("Set-Cookie", "ignore=1")
		switch r.Header.Get("Authorization") {
		case "Bearer synthetic-one":
			io.WriteString(w, "one")
		case "Bearer synthetic-two":
			io.WriteString(w, "two")
		case "":
			io.WriteString(w, "anonymous")
		default:
			t.Error("wrong credential")
		}
	})
	server := func() *httptest.Server {
		srv := httptest.NewUnstartedServer(handler)
		srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				conns.Add(1)
			case http.StateClosed:
				closed <- struct{}{}
			}
		}
		srv.StartTLS()
		t.Cleanup(srv.Close)
		return srv
	}
	a, b := server(), server()
	roots := x509.NewCertPool()
	roots.AddCert(a.Certificate())
	roots.AddCert(b.Certificate())
	p := NewHTTPPool(roots)
	defer p.Close()
	check := func(srv *httptest.Server, token, want string, count int64) {
		t.Helper()
		result, err := pooledRead(t.Context(), p, srv.URL+"/read%2Fkey?a=1&b=2", token)
		if err != nil || result.Outputs["body"] != want || conns.Load() != count {
			t.Fatal(result, err, conns.Load())
		}
	}
	waitClosed := func() {
		t.Helper()
		select {
		case <-closed:
		case <-time.After(3 * time.Second):
			t.Fatal("transport stayed open")
		}
	}
	check(a, "synthetic-one", "one", 1)
	check(a, "synthetic-one", "one", 1)
	tr := p.state.client.Transport.(*http.Transport)
	if tr.MaxConnsPerHost != 1 || tr.MaxIdleConns != 1 || tr.MaxIdleConnsPerHost != 1 ||
		tr.IdleConnTimeout != 30*time.Second || tr.Proxy != nil || tr.TLSClientConfig.InsecureSkipVerify ||
		tr.TLSClientConfig.ServerName != "" || tr.TLSClientConfig.RootCAs == roots || p.state.client.Jar != nil {
		t.Fatal("unsafe transport settings")
	}
	check(a, "synthetic-two", "two", 2)
	waitClosed()
	check(a, "", "anonymous", 3)
	waitClosed()
	check(b, "", "anonymous", 4)
	waitClosed()
	check(a, "", "anonymous", 5)
	waitClosed()
	p.Invalidate()
	waitClosed()
	check(a, "", "anonymous", 6)
	copyOfHandle := *p
	if err := copyOfHandle.Close(); err != nil {
		t.Fatal(err)
	}
	waitClosed()
	p.Invalidate()
	if _, err := pooledRead(t.Context(), p, a.URL, ""); !al.Is(err, al.Denied) || calls.Load() != 7 {
		t.Fatal(err, calls.Load())
	}
	wire, err := json.Marshal(p)
	if err != nil || string(wire) != "{}" {
		t.Fatal("pool state exposed")
	}
}

func TestHTTPPoolTrustAndExactPermission(t *testing.T) {
	var calls atomic.Int64
	var localhost atomic.Bool
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/unexpected", http.StatusFound)
			return
		}
		io.WriteString(w, r.Header.Get("Authorization"))
	}))
	srv.TLS = &tls.Config{GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if hello.ServerName == "localhost" {
			localhost.Store(true)
		}
		return nil, nil
	}}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	untrusted := NewHTTPPool(roots)
	defer untrusted.Close()
	roots.AddCert(srv.Certificate())
	if _, err := pooledRead(t.Context(), untrusted, srv.URL, ""); err == nil || calls.Load() != 0 {
		t.Fatal("mutable trust roots")
	}
	p := NewHTTPPool(roots)
	defer p.Close()
	if srv.Certificate().VerifyHostname("localhost") != nil {
		wrongName := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
		if wrongName == srv.URL {
			wrongName = strings.Replace(srv.URL, "[::1]", "localhost", 1)
		}
		if _, err := pooledRead(t.Context(), p, wrongName, ""); err == nil || calls.Load() != 0 || !localhost.Load() {
			t.Fatal("TLS server name mismatch was ignored", err)
		}
	}
	if _, err := pooledRead(t.Context(), p, strings.Replace(srv.URL, "https:", "http:", 1), ""); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	_, err := p.RunHTTPSequence(t.Context(), std.Registry(), []byte(directHTTP), al.Inputs{"target": srv.URL + "/different"},
		HTTPSequenceOptions{Gets: []HTTPGet{{"fetch", srv.URL + "/approved"}}})
	if !al.Is(err, al.Denied) || calls.Load() != 0 {
		t.Fatal("URL substitution", err, calls.Load())
	}
	if _, err = pooledRead(t.Context(), p, srv.URL+"/redirect", ""); err == nil || calls.Load() != 1 {
		t.Fatal("redirect followed", err)
	}
	if got, err := pooledRead(t.Context(), p, srv.URL+"/echo", "synthetic"); !al.Is(err, al.Denied) || got.Outputs != nil || calls.Load() != 2 {
		t.Fatal("credential echoed", err)
	}
}

func TestHTTPPoolDoesNotRepeatGET(t *testing.T) {
	var calls atomic.Int64
	base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 2 {
			c, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			c.Close()
			return
		}
		io.WriteString(w, "ok")
	})
	p := NewHTTPPool(roots)
	defer p.Close()
	if _, err := pooledRead(t.Context(), p, base, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := pooledRead(t.Context(), p, base, ""); !al.Is(err, al.Unavailable) || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
	if _, err := pooledRead(t.Context(), p, base, ""); err != nil || calls.Load() != 3 {
		t.Fatal(err, calls.Load())
	}
}

func TestHTTPPoolActionRecovery(t *testing.T) {
	for _, mode := range []string{"posted", "disconnect", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			var posts, conns atomic.Int64
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /state":
					io.WriteString(w, "pending")
				case "POST /submit":
					posts.Add(1)
					if mode == "disconnect" {
						c, _, err := w.(http.Hijacker).Hijack()
						if err != nil {
							t.Error(err)
							return
						}
						c.Close()
						return
					}
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Error("unexpected request")
				}
			}))
			srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
				if state == http.StateNew {
					conns.Add(1)
				}
			}
			srv.StartTLS()
			defer srv.Close()
			roots := x509.NewCertPool()
			roots.AddCert(srv.Certificate())
			p := NewHTTPPool(roots)
			defer p.Close()
			in, opts := actionExample(srv.URL)
			opts.Replay = nil
			preview, err := PlanHTTPAction(std.Registry(), []byte(actionDoc), in, opts)
			if err != nil {
				t.Fatal(err)
			}
			opts.PlanHash, opts.Operation, opts.Store = preview.PlanHash, "operation-1", &al.Memory{}
			run := func(ctx context.Context) (HTTPActionResult, error) {
				return p.RunHTTPAction(ctx, std.Registry(), []byte(actionDoc), in, opts)
			}
			if _, err = pooledRead(t.Context(), p, srv.URL+"/state", ""); err != nil {
				t.Fatal(err)
			}
			var steps []string
			got, err := run(WithHTTPOnStep(t.Context(), func(id string, done, total int) {
				steps = append(steps, id)
				if done != len(steps) || total != len(preview.Steps) {
					t.Error("bad progress")
				}
				if mode == "revoked" && id == "needed" {
					p.Invalidate()
				}
			}))
			wantPosts := int64(1)
			switch mode {
			case "posted":
				if err != nil || got.Delivery != "attempted" || conns.Load() != 1 {
					t.Fatal(got, err, conns.Load())
				}
			case "disconnect":
				if err != nil || got.Delivery != "unknown" {
					t.Fatal(got, err)
				}
			case "revoked":
				wantPosts = 0
				if !al.Is(err, al.Canceled) || !slices.Equal(steps, []string{"before", "needed"}) {
					t.Fatal(got, err, steps)
				}
			}
			if mode != "revoked" && !slices.Equal(steps, preview.Steps) {
				t.Fatal(steps)
			}
			p.Invalidate()
			opts.Bearer = "new-synthetic"
			again, err := run(t.Context())
			if err != nil || posts.Load() != wantPosts || again.Outputs["verified"] != false {
				t.Fatal(again, err, posts.Load())
			}
			opts.Operation = "operation-2"
			if _, err := run(t.Context()); err != nil || posts.Load() != wantPosts+1 {
				t.Fatal(err, posts.Load())
			}
		})
	}
}

func TestHTTPPoolAuthorization(t *testing.T) {
	var revoked atomic.Bool
	var reads, writes atomic.Int64
	base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writes.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		reads.Add(1)
		revoked.Store(true)
		io.WriteString(w, "pending")
	})
	p := NewHTTPPool(roots)
	defer p.Close()
	in, opts := actionExample(base)
	replay := opts
	opts.Replay = nil
	plan, err := PlanHTTPAction(std.Registry(), []byte(actionDoc), in, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.PlanHash, opts.Store, opts.Operation = plan.PlanHash, &al.Memory{}, "scope-1"
	var authorized []string
	ctx := WithHTTPAuthorization(t.Context(), func(ctx context.Context, step string) error {
		authorized = append(authorized, step)
		if revoked.Load() {
			return io.ErrClosedPipe
		}
		return nil
	})
	got, err := p.RunHTTPAction(ctx, std.Registry(), []byte(actionDoc), in, opts)
	if !al.Is(err, al.Denied) || strings.Contains(err.Error(), io.ErrClosedPipe.Error()) || got.Delivery != "" ||
		reads.Load() != 1 || writes.Load() != 0 || !slices.Equal(authorized, []string{"before", "commit"}) {
		t.Fatal(got, err, authorized, reads.Load(), writes.Load())
	}
	// Even a freshly allowed recheck of the consumed operation cannot POST.
	authorized = nil
	allow := WithHTTPAuthorization(t.Context(), func(_ context.Context, step string) error {
		authorized = append(authorized, step)
		return nil
	})
	again, err := p.RunHTTPAction(allow, std.Registry(), []byte(actionDoc), in, opts)
	if err != nil || again.Delivery != "unknown" || writes.Load() != 0 || !slices.Equal(authorized, []string{"before", "after"}) {
		t.Fatal(again, err, authorized)
	}
	authorized = nil
	opts.Operation = "scope-2"
	fresh, err := p.RunHTTPAction(allow, std.Registry(), []byte(actionDoc), in, opts)
	if err != nil || fresh.Delivery != "attempted" || writes.Load() != 1 || !slices.Equal(authorized, []string{"before", "commit", "after"}) {
		t.Fatal(fresh, err, authorized)
	}
	authorized = nil
	if _, err = pooledRead(ctx, p, base, ""); !al.Is(err, al.Denied) || !slices.Equal(authorized, []string{"fetch"}) {
		t.Fatal(err, authorized)
	}
	if _, err = pooledRead(WithHTTPAuthorization(allow, nil), p, base, ""); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	// A positive inner check cannot replace a denial by the outer host.
	if _, err = pooledRead(WithHTTPAuthorization(ctx, func(context.Context, string) error { return nil }), p, base, ""); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	authorized = nil
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	replayed, err := p.RunHTTPAction(ctx, std.Registry(), []byte(actionDoc), in, replay)
	if err != nil || replayed.Delivery != "simulated" || len(authorized) != 0 || reads.Load() != 5 || writes.Load() != 1 {
		t.Fatal(replayed, err, authorized, reads.Load(), writes.Load())
	}
}

func TestHTTPPoolReplayProgress(t *testing.T) {
	p := NewHTTPPool(nil)
	p.Close()
	input, opts := sequenceFixture("https://example.invalid")
	opts.Replay = []HTTPReply{{"before_read", "old"}, {"after_read", "new"}}
	var steps []string
	ctx := WithHTTPOnStep(WithHTTPAuthorization(t.Context(), nil), func(id string, done, total int) {
		steps = append(steps, id)
		if done != len(steps) || total != 5 {
			t.Error("unexpected progress")
		}
	})
	got, err := p.RunHTTPSequence(ctx, sequenceRegistry(t), []byte(sequenceFormula), input, opts)
	if err != nil || !slices.Equal(steps, got.Steps) || !slices.Equal(steps, []string{"key", "target", "before_read", "after_read", "same"}) {
		t.Fatal(got, err, steps)
	}
	steps = nil
	bad := strings.Replace(sequenceFormula, "when true", "when false", 1)
	if _, err = p.RunHTTPSequence(ctx, sequenceRegistry(t), []byte(bad), input, opts); err == nil || !slices.Equal(steps, []string{"key", "target", "before_read"}) {
		t.Fatal(err, steps)
	}
	opts.Replay = []HTTPReply{}
	if _, err = p.RunHTTPSequence(ctx, sequenceRegistry(t), []byte(sequenceFormula), input, opts); !al.Is(err, al.Invalid) {
		t.Fatal(err)
	}
}

func TestHTTPPoolBoundedCancellation(t *testing.T) {
	for _, closePool := range []bool{false, true} {
		name := "invalidate"
		if closePool {
			name = "close"
		}
		t.Run(name, func(t *testing.T) {
			started := make(chan struct{})
			var calls atomic.Int64
			base, roots := localHTTPFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					close(started)
					select {
					case <-r.Context().Done():
					case <-time.After(5 * time.Second):
						t.Error("active request survived cancellation")
					}
					return
				}
				io.WriteString(w, "ok")
			})
			p := NewHTTPPool(roots)
			defer p.Close()
			await := func(want int) {
				t.Helper()
				until := time.Now().Add(5 * time.Second)
				for {
					p.state.mu.Lock()
					n := p.state.admitted
					p.state.mu.Unlock()
					if n == want {
						return
					}
					if time.Now().After(until) {
						t.Fatalf("admitted %d, want %d", n, want)
					}
					time.Sleep(time.Millisecond)
				}
			}
			read := func(ctx context.Context) <-chan error {
				ch := make(chan error, 1)
				go func() {
					_, err := pooledRead(ctx, p, base, "")
					ch <- err
				}()
				return ch
			}
			active := read(t.Context())
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("first request did not start")
			}
			waitCtx, cancel := context.WithCancel(t.Context())
			pending := read(waitCtx)
			await(2)
			cancel()
			if err := <-pending; !al.Is(err, al.Canceled) {
				t.Fatal(err)
			}
			var waiters []<-chan error
			for i := 1; i < MaxHTTPPoolRuns; i++ {
				waiters = append(waiters, read(t.Context()))
			}
			await(MaxHTTPPoolRuns)
			if _, err := pooledRead(t.Context(), p, base, ""); !al.Is(err, al.Limit) {
				t.Fatal(err)
			}
			if closePool {
				p.Close()
			} else {
				p.Invalidate()
			}
			if err := <-active; err == nil {
				t.Fatal("active request completed")
			}
			for _, w := range waiters {
				if err := <-w; !al.Is(err, al.Canceled) {
					t.Fatal(err)
				}
			}
			await(0)
			if calls.Load() != 1 {
				t.Fatal("queued request escaped", calls.Load())
			}
			_, err := pooledRead(t.Context(), p, base, "")
			if closePool && !al.Is(err, al.Denied) || !closePool && err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestHTTPPoolConcurrentRuns(t *testing.T) {
	var calls, connections atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, "ok")
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			connections.Add(1)
		}
	}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	p := NewHTTPPool(roots)
	defer p.Close()
	var completed atomic.Int64
	ctx := WithHTTPOnStep(t.Context(), func(string, int, int) { completed.Add(1) })
	results := make(chan error, MaxHTTPPoolRuns)
	for range MaxHTTPPoolRuns {
		go func() {
			_, err := pooledRead(ctx, p, srv.URL, "")
			results <- err
		}()
	}
	for range MaxHTTPPoolRuns {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != MaxHTTPPoolRuns || completed.Load() != MaxHTTPPoolRuns || connections.Load() != 1 {
		t.Fatal(calls.Load(), completed.Load(), connections.Load())
	}
}
