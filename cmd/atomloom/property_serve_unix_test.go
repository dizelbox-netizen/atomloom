//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

type propertyServeReady chan string

func (r propertyServeReady) Write(b []byte) (int, error) {
	r <- string(b)
	return len(b), nil
}

func propertyServeFixture(t *testing.T) (string, string, string) {
	t.Helper()
	board := filepath.Join("..", "..", "examples", "regional-listings-board")
	manifest, lock := filepath.Join(board, "app.json"), filepath.Join(board, "app.lock.json")
	bytes, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	return manifest, lock, appShadowSHA(bytes)
}

func TestPropertyServeRealLoopbackRefreshesCurrentCommittedView(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	root := t.TempDir()
	dir, scan := filepath.Join(root, "registry"), filepath.Join(root, "scan.json")
	atoms := std.Registry().Snapshot()
	update := func(t *testing.T, next al.Inputs) {
		t.Helper()
		file := propertyTestWrite(t, scan, next)
		if _, err := propertyRegistryCommand(ctx, atoms, []string{"property-import", "--store", dir, "--scan", file}); err != nil {
			t.Fatal(err)
		}
	}
	at := int64(9007199254740993)
	const ref = "https://example.invalid/fixture-ref"
	a := propertyTestListing("local-a", "active", 9007199254740993)
	a["title"], a["photo_ref"], a["listing_ref"] = "Проверка <img src=x>", ref, ref
	b := propertyTestListing("local-b", "active", 77)
	update(t, propertyTestScan(at, true, a, b))
	manifest, lock, pin := propertyServeFixture(t)
	args := []string{"property-serve", "--store", dir, "--app", manifest, "--lock", lock, pin, "--addr", "127.0.0.1:0"}
	writer := make(propertyServeReady, 1)
	done := make(chan error, 1)
	go func() { done <- propertyServe(ctx, atoms, args, writer) }()
	var line string
	select {
	case line = <-writer:
	case err := <-done:
		t.Fatalf("server exited before ready: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	rawURL, ok := strings.CutPrefix(strings.TrimSpace(line), "AtomLoom Property: http://")
	if !ok || !strings.HasPrefix(rawURL, "127.0.0.1:") || !strings.HasSuffix(rawURL, "/") {
		t.Fatalf("readiness URL not the assigned numeric loopback: %q", line)
	}
	base := "http://" + strings.TrimSuffix(rawURL, "/")
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport, Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	request := func(method, path, body, host, origin, site string) (int, http.Header, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.Header, string(payload)
	}
	checkSafeHeaders := func(h http.Header) {
		t.Helper()
		if h.Get("Content-Security-Policy") != propertyServeCSP || h.Get("Cache-Control") != "no-store" ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" ||
			h.Get("Cross-Origin-Resource-Policy") != "same-origin" || h.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("browser sandbox/privacy headers missing: %+v", h)
		}
	}
	stateFile := filepath.Join(dir, "state.json")
	readState := func() []byte {
		t.Helper()
		b, err := os.ReadFile(stateFile)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := readState()
	status, h, page := request("GET", "/", "", "", "", "none")
	checkSafeHeaders(h)
	if status != 200 || h.Get("Content-Type") != "text/html; charset=utf-8" ||
		!strings.Contains(page, "9007199254740993") || !strings.Contains(page, "Проверка &lt;img src=x&gt;") ||
		strings.Contains(page, "<img") || strings.Contains(page, ref) || strings.Contains(page, "Север") {
		t.Fatalf("wrong first committed page: status=%d body=%s", status, page)
	}
	for _, tc := range []struct {
		method, path, body, host, origin, site string
		status                                 int
	}{
		{"GET", "/report", "", "", "", "", 404},
		{"GET", "/api/status", "", "", "", "", 404},
		{"GET", "/?", "", "", "", "", 404},
		{"GET", "/?query=unused", "", "", "", "", 404},
		{"GET", "/%2f", "", "", "", "", 404},
		{"POST", "/", "anything", "", "", "", 405},
		{"HEAD", "/", "", "", "", "", 405},
		{"GET", "/", "untrusted", "", "", "", 400},
		{"GET", "/", "", "not-the-authority.invalid", "", "", 403},
		{"GET", "/", "", "", "https://not-local.invalid", "", 403},
		{"GET", "/", "", "", "", "cross-site", 403},
	} {
		status, _, text := request(tc.method, tc.path, tc.body, tc.host, tc.origin, tc.site)
		if status != tc.status || strings.Contains(text, "local-a") || strings.Contains(text, dir) {
			t.Fatalf("unexpected public surface (%s %s): status=%d body=%s", tc.method, tc.path, status, text)
		}
	}
	if !bytes.Equal(before, readState()) {
		t.Fatal("local view mutated registry")
	}

	a = propertyTestListing("local-a", "active", 9223372036854775807)
	update(t, propertyTestScan(at+1, true, a))
	afterUpdate := readState()
	status, h, page = request("GET", "/", "", "", "", "same-origin")
	checkSafeHeaders(h)
	if status != 200 || !strings.Contains(page, "9223372036854775807") ||
		!strings.Contains(page, "<td>missing</td>") || strings.Contains(page, "9007199254740993") ||
		strings.Contains(page, "<td>new</td>") || !bytes.Equal(afterUpdate, readState()) {
		t.Fatalf("refresh did not use only the newly committed state/events: status=%d body=%s", status, page)
	}

	// Simulate an unavailable local snapshot without any browser mutation.
	if err := os.Rename(stateFile, filepath.Join(dir, "test-held-state.json")); err != nil {
		t.Fatal(err)
	}
	status, h, text := request("GET", "/", "", "", "", "")
	checkSafeHeaders(h)
	if status != 503 || text != "{\"error\":\"source_unavailable\"}\n" {
		t.Fatalf("failed read exposed snapshot/path or preset: status=%d body=%s", status, text)
	}
	if _, err := os.Stat(stateFile); !os.IsNotExist(err) {
		t.Fatalf("view recreated unavailable state: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("local server shutdown: %v", err)
	}
}

func TestPropertyServePreflightBeforeListenerAndRenderer(t *testing.T) {
	ctx := context.Background()
	atoms := std.Registry().Snapshot()
	root := t.TempDir()
	missing := filepath.Join(root, "missing-registry")
	manifest, lock, pin := propertyServeFixture(t)
	base := []string{"property-serve", "--store", missing, "--app", manifest, "--lock", lock, pin, "--addr", "127.0.0.1:0"}
	tweak := func(index int, value string) []string {
		args := slices.Clone(base)
		args[index] = value
		return args
	}
	modifyManifest := func(name, old, next string) []string {
		t.Helper()
		raw, err := os.ReadFile(manifest)
		if err != nil {
			t.Fatal(err)
		}
		altered := strings.Replace(string(raw), old, next, 1)
		if string(raw) == altered {
			t.Fatal("fixture mutation did not apply")
		}
		source := filepath.Join(root, name+".json")
		if err := os.WriteFile(source, []byte(altered), 0600); err != nil {
			t.Fatal(err)
		}
		lock, err := appLockCommand(ctx, atoms, []string{"app-lock", source})
		if err != nil {
			t.Fatal(err)
		}
		path := propertyTestWrite(t, filepath.Join(root, name+".lock.json"), lock)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		args := tweak(4, source)
		args[6], args[7] = path, appShadowSHA(b)
		return args
	}
	for _, tc := range []struct {
		name string
		args []string
		code al.Code
	}{
		{"ordinary host", tweak(9, "localhost:0"), al.Invalid},
		{"public address", tweak(9, "192.0.2.1:0"), al.Invalid},
		{"wildcard address", tweak(9, "0.0.0.0:0"), al.Invalid},
		{"wrong lock pin", tweak(7, strings.Repeat("0", 64)), al.Conflict},
		{"wrong app route", modifyManifest("route", `"path": "/report"`, `"path": "/elsewhere"`), al.Conflict},
		{"locked arbitrary HTML", modifyManifest("literal", `"ref": "steps.page"`, `"value": "<a href=\"https://example.invalid\">arbitrary</a>"`), al.Denied},
		{"wrapped HTML renderer", modifyManifest("wrap", `"id": "page",`, `"id": "page", "control":{"op":"timeout","timeout_ms":10},`), al.Denied},
		{"missing valid store", base, al.Unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			err := propertyServeWithListener(ctx, atoms, tc.args, &stdout,
				func(context.Context, string) (net.Listener, error) {
					t.Fatal("invalid preflight opened a listener")
					return nil, fmt.Errorf("unexpected open")
				}, func(context.Context, net.Listener, http.Handler) error {
					t.Fatal("invalid preflight ran a service")
					return fmt.Errorf("unexpected serve")
				})
			if !al.Is(err, tc.code) || stdout.Len() != 0 {
				t.Fatalf("want %s before listener/startup report: out=%q (%v)", tc.code, stdout.String(), err)
			}
			if _, err := os.Lstat(missing); !os.IsNotExist(err) {
				t.Fatalf("invalid preflight initialized store: %v", err)
			}
		})
	}
}
