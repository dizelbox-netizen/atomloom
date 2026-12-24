//go:build darwin || linux || freebsd

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// The header-only oversized request must be refused before the client
// is asked to provide a body. Other tests exercise real body uploads.
type reducerOversizeReadProbe struct {
	io.ReadCloser
	reads atomic.Int64
}

func (p *reducerOversizeReadProbe) Read(b []byte) (int, error) {
	p.reads.Add(1)
	return p.ReadCloser.Read(b)
}

func reducerCLIArgs(t *testing.T, dir string) ([]string, string, string, []byte, []byte, []byte) {
	t.Helper()
	fixture := "../../examples/durable-reducer-counter/"
	read := func(name string) []byte {
		t.Helper()
		raw, e := os.ReadFile(fixture + name)
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	// Copy exact public synthetic fixtures into the test-owned directory.
	write := func(name string, raw []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, raw, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	formula := read("flow.loom")
	p, e := textdsl.CompileWorkflowDocument(formula, al.Compiler{Atoms: std.Registry().Snapshot()})
	if e != nil {
		t.Fatal(e)
	}
	initial, first, second := read("initial.json"), read("request-first.json"), read("request-second.json")
	// Fixed test-only bearer; no real credential, no token value in command
	// arguments, child environment or startup output.
	token := []byte(strings.Repeat("b", 64))
	store := filepath.Join(dir, "store")
	args := []string{"app-serve-reducer", write("flow.loom", formula), "--store", store,
		"--initial", write("initial.json", initial), "--expect-plan", p.Hash(),
		"--expect-initial", fmt.Sprintf("%x", sha256.Sum256(initial)), "--max-receipts", "2",
		"--token-file", write("owner-token", append(bytes.Clone(token), '\n')), "--addr", "127.0.0.1:0"}
	return args, p.Hash(), store, token, first, second
}

func TestAppServeReducerCLIPrivateTokenAndPreflight(t *testing.T) {
	dir := t.TempDir()
	args, _, store, token, _, _ := reducerCLIArgs(t, dir)
	tokenPath := filepath.Join(dir, "owner-token")
	loaded, e := readReducerTokenFile(tokenPath)
	if e != nil || !bytes.Equal(loaded, token) {
		t.Fatal("valid owner-private token refused")
	}
	clear(loaded)
	if e := os.Chmod(tokenPath, 0644); e != nil {
		t.Fatal(e)
	}
	if out, e := readReducerTokenFile(tokenPath); out != nil || !al.Is(e, al.Denied) {
		t.Fatal("readable-by-others token accepted")
	}
	if e := os.Chmod(tokenPath, 0600); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(dir, "symbolic")
	if e := os.Symlink(tokenPath, link); e != nil {
		t.Fatal(e)
	}
	if out, e := readReducerTokenFile(link); out != nil || !al.Is(e, al.Denied) {
		t.Fatal("symbolic token accepted")
	}
	hard := filepath.Join(dir, "hard")
	if e := os.Link(tokenPath, hard); e != nil {
		t.Fatal(e)
	}
	if out, e := readReducerTokenFile(tokenPath); out != nil || !al.Is(e, al.Denied) {
		t.Fatal("multi-link token accepted")
	}
	if e := os.Remove(hard); e != nil {
		t.Fatal(e)
	}
	invalid := filepath.Join(dir, "invalid-token")
	if e := os.WriteFile(invalid, bytes.Repeat([]byte{'G'}, 64), 0600); e != nil {
		t.Fatal(e)
	}
	crlf := filepath.Join(dir, "wrong-newline-token")
	if e := os.WriteFile(crlf, append(bytes.Clone(token), '\r', '\n'), 0600); e != nil {
		t.Fatal(e)
	}
	if out, e := readReducerTokenFile(crlf); out != nil || !al.Is(e, al.Invalid) {
		t.Fatal("malformed CRLF token accepted")
	}
	set := func(key, value string) []string {
		t.Helper()
		out := append([]string{}, args...)
		for i := 2; i < len(out); i += 2 {
			if out[i] == key {
				out[i+1] = value
				return out
			}
		}
		t.Fatal("test flag missing", key)
		return nil
	}
	for _, tc := range []struct {
		name string
		args []string
		code al.Code
	}{
		{"wrong-plan", set("--expect-plan", strings.Repeat("0", 64)), al.Conflict},
		{"wrong-initial", set("--expect-initial", strings.Repeat("0", 64)), al.Conflict},
		{"IPv6", set("--addr", "[::1]:0"), al.Denied},
		{"nonloopback", set("--addr", "0.0.0.0:0"), al.Denied},
		{"hostname", set("--addr", "localhost:0"), al.Denied},
		{"other-loopback", set("--addr", "127.0.0.2:0"), al.Denied},
		{"bad-cap", set("--max-receipts", "33"), al.Invalid},
		{"malformed-token", set("--token-file", invalid), al.Invalid},
		{"symlink-token", set("--token-file", link), al.Denied},
		{"duplicate-flag", append(append([]string{}, args...), "--addr", "127.0.0.1:0"), al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if e := appServeReducer(ctx, tc.args, &out); !al.Is(e, tc.code) || out.Len() != 0 {
				t.Fatalf("invalid preflight %s returned %v or announcement", tc.name, e)
			}
			// Exercise the actual CLI dispatcher too for each preflight.
			if code := execute(ctx, tc.args, &out, &stderr); code != 1 || out.Len() != 0 ||
				bytes.Contains(stderr.Bytes(), token) || !strings.Contains(stderr.String(), string(tc.code)) {
				t.Fatalf("CLI preflight did not return redacted %s", tc.code)
			}
			if _, e := os.Lstat(store); !os.IsNotExist(e) {
				t.Fatal("invalid preflight initialized a Store")
			}
		})
	}
}

type reducerOwnedProcess struct {
	cmd     *exec.Cmd
	reader  *bufio.Reader
	stderr  *bytes.Buffer
	address string
	line    []byte
	closed  bool
}

func TestAppServeReducerOwnedRestart(t *testing.T) {
	const childArgs = "ATOMLOOM_TEST_APP_SERVE_REDUCER_ARGS"
	if raw := os.Getenv(childArgs); raw != "" {
		var args []string
		if e := json.Unmarshal([]byte(raw), &args); e != nil {
			os.Exit(2)
		}
		// The same production CLI dispatch in a separate owned process. No
		// token contents in argv or env; the child opens the private file.
		childCtx, childCancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := execute(childCtx, args, os.Stdout, os.Stderr)
		childCancel()
		os.Exit(code)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	args, plan, store, token, first, second := reducerCLIArgs(t, t.TempDir())
	rawArgs, e := json.Marshal(args)
	if e != nil || bytes.Contains(rawArgs, token) {
		t.Fatal("token in child arguments")
	}
	start := func() *reducerOwnedProcess {
		t.Helper()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestAppServeReducerOwnedRestart$")
		cmd.Env = append(os.Environ(), childArgs+"="+string(rawArgs))
		stderr := &bytes.Buffer{}
		cmd.Stderr = stderr
		pipe, e := cmd.StdoutPipe()
		if e != nil {
			t.Fatal(e)
		}
		if e := cmd.Start(); e != nil {
			t.Fatal(e)
		}
		p := &reducerOwnedProcess{cmd: cmd, reader: bufio.NewReader(io.LimitReader(pipe, 4096)), stderr: stderr}
		t.Cleanup(func() {
			if !p.closed {
				_ = p.cmd.Process.Kill()
				_ = p.cmd.Wait()
				p.closed = true
			}
		})
		type announced struct {
			line []byte
			err  error
		}
		ready := make(chan announced, 1)
		go func() {
			b, e := p.reader.ReadBytes('\n')
			ready <- announced{b, e}
		}()
		select {
		case a := <-ready:
			if a.err != nil || bytes.Contains(a.line, token) {
				t.Fatal("missing or unsafe local announcement")
			}
			p.line = a.line
		case <-ctx.Done():
			t.Fatal("no local address before deadline")
		}
		var fields map[string]string
		if e := json.Unmarshal(p.line, &fields); e != nil || len(fields) != 1 || fields["address"] == "" {
			t.Fatal("unexpected announcement envelope")
		}
		p.address = fields["address"]
		point, e := netip.ParseAddrPort(p.address)
		if e != nil || point.Addr() != netip.AddrFrom4([4]byte{127, 0, 0, 1}) || point.Port() == 0 {
			t.Fatal("non-local announcement")
		}
		return p
	}
	stop := func(p *reducerOwnedProcess, abrupt bool) {
		t.Helper()
		var e error
		if abrupt {
			e = p.cmd.Process.Kill()
		} else {
			e = p.cmd.Process.Signal(syscall.SIGTERM)
		}
		if e != nil {
			t.Fatal("could not terminate own reducer test child", e)
		}
		tail, _ := io.ReadAll(p.reader)
		waitErr := p.cmd.Wait()
		p.closed = true
		if !abrupt && waitErr != nil {
			t.Fatal("owned replacement did not stop gracefully", waitErr)
		}
		if len(tail) != 0 || bytes.Contains(p.stderr.Bytes(), token) || bytes.Contains(p.line, token) {
			t.Fatal("unexpected reducer stdout or credential disclosed")
		}
	}
	bearer := "Bearer " + string(token)
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true, ExpectContinueTimeout: 2 * time.Second},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       8 * time.Second}
	defer client.CloseIdleConnections()
	type reply struct {
		code int
		body []byte
	}
	request := func(p *reducerOwnedProcess, id string, body []byte, mutate func(*http.Request), discard bool) (reply, error) {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+p.address+"/api/apply", bytes.NewReader(body))
		if e != nil {
			return reply{}, e
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", bearer)
		req.Header.Set("Idempotency-Key", id)
		if mutate != nil {
			mutate(req)
		}
		resp, e := client.Do(req)
		if e != nil {
			return reply{}, e
		}
		defer resp.Body.Close()
		if discard {
			// Deliberately discard the actual returned response body. The
			// separate core crash test also covers process exit before reply.
			return reply{code: resp.StatusCode}, nil
		}
		data, e := io.ReadAll(io.LimitReader(resp.Body, 257<<10))
		// The existing outer ServeHandler may reject a wrong authority
		// before the new handler writes any security headers. Its fixed
		// code-only 403 is safe and the reducer was not entered.
		authorityRefusal := resp.StatusCode == 403 && bytes.Equal(bytes.TrimSpace(data), []byte(`{"error":"authority_denied"}`))
		if e != nil || len(data) > 256<<10 || resp.Header.Get("Cache-Control") != "no-store" && !authorityRefusal ||
			resp.Header.Get("Access-Control-Allow-Origin") != "" || bytes.Contains(data, token) {
			return reply{}, fmt.Errorf("unsafe reducer response")
		}
		return reply{resp.StatusCode, data}, nil
	}
	receipt := func(id string, body []byte, ordinal, result int64) []byte {
		return []byte(fmt.Sprintf(`{"schema":1,"request_id":%q,"request_sha256":%q,"plan_sha256":%q,"ordinal":%d,"result":%d}`,
			id, fmt.Sprintf("%x", sha256.Sum256(body)), plan, ordinal, result))
	}
	snapshot := func(expected uint64) []byte {
		t.Helper()
		s, e := al.ReadExistingFileStore(store)
		if e != nil || s.Revision != expected {
			t.Fatal("unexpected committed revision", s.Revision, expected, e)
		}
		raw, e := os.ReadFile(filepath.Join(store, "state.json"))
		if e != nil || bytes.Contains(raw, token) || bytes.Contains(raw, bytes.TrimSpace(first)) {
			t.Fatal("state file missing or contains credential/request")
		}
		return raw
	}
	p := start()
	for _, tc := range []struct {
		mutate func(*http.Request)
		code   int
	}{
		{func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		{func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64)) }, 401},
		{func(r *http.Request) { r.Header.Add("Authorization", bearer) }, 401},
		{func(r *http.Request) { r.Host = "spoof.invalid" }, 403},
		{func(r *http.Request) { r.Header.Set("Origin", "https://example.invalid") }, 403},
		{func(r *http.Request) {
			r.Header.Add("Origin", "http://"+p.address)
			r.Header.Add("Origin", "https://example.invalid")
		}, 403},
		{func(r *http.Request) { r.Header.Add("Origin", "http://"+p.address) }, 403},
		{func(r *http.Request) { r.Method = http.MethodGet }, 405},
		{func(r *http.Request) { r.URL.Path = "/api/state" }, 404},
		{func(r *http.Request) { r.Header.Add("Idempotency-Key", "other") }, 400},
		{func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
	} {
		got, e := request(p, "r1", first, tc.mutate, false)
		if e != nil || got.code != tc.code {
			t.Fatalf("expected refusal %d, got %d %v", tc.code, got.code, e)
		}
	}
	before := snapshot(0)
	var probe *reducerOversizeReadProbe
	if got, e := request(p, "big", bytes.Repeat([]byte{'x'}, 262145), func(req *http.Request) {
		req.Header.Set("Expect", "100-continue")
		probe = &reducerOversizeReadProbe{ReadCloser: req.Body}
		req.Body = probe
		req.GetBody = nil
	}, false); e != nil || got.code != 413 {
		t.Fatalf("oversized selected request not refused: status=%d err=%v", got.code, e)
	}
	if probe == nil || probe.reads.Load() != 0 {
		t.Fatal("oversized known-length request was asked to upload its body")
	}
	if !bytes.Equal(before, snapshot(0)) {
		t.Fatal("rejected requests mutated committed store")
	}
	if got, e := request(p, "r1", first, nil, true); e != nil || got.code != 200 {
		t.Fatal("first actual reducer dispatch failed")
	}
	committed := snapshot(1)
	stop(p, true)
	p = start()
	if got, e := request(p, "r1", first, nil, false); e != nil || got.code != 200 || !bytes.Equal(got.body, receipt("r1", first, 1, 2)) {
		t.Fatal("lost reply replay failed after restart")
	}
	if got, e := request(p, "r1", second, nil, false); e != nil || got.code != 409 {
		t.Fatal("changed body under committed ID accepted")
	}
	if !bytes.Equal(committed, snapshot(1)) {
		t.Fatal("restart replay or conflict changed committed bytes")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			got, e := request(p, "r2", second, nil, false)
			if e != nil || got.code != 200 || !bytes.Equal(got.body, receipt("r2", second, 2, 5)) {
				t.Error("parallel exact duplicate receipt mismatch", got.code, e)
			}
		})
	}
	wg.Wait()
	committed = snapshot(2)
	if got, e := request(p, "r3", first, nil, false); e != nil || got.code != 413 {
		t.Fatal("receipt count cap not enforced")
	}
	if got, e := request(p, "r1", first, nil, false); e != nil || got.code != 200 || !bytes.Equal(got.body, receipt("r1", first, 1, 2)) {
		t.Fatal("old receipt not replayed at full count cap")
	}
	if !bytes.Equal(committed, snapshot(2)) {
		t.Fatal("count cap or replay changed committed store")
	}
	stop(p, false)
	if !bytes.Equal(committed, snapshot(2)) {
		t.Fatal("graceful stop changed committed store")
	}
}
