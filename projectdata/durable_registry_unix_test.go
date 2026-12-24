//go:build darwin || linux || freebsd

package projectdata

import (
	"bytes"
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDurableRegistryActualRestartOfflineAndExactRehydrate(t *testing.T) {
	serverRoot, a, b := projectRoot(t), projectRoot(t), projectRoot(t)
	if e := os.Chmod(serverRoot, 0700); e != nil {
		t.Fatal(e)
	}
	p, e := Open(a, true)
	if e != nil {
		t.Fatal(e)
	}
	q, e := Open(b, true)
	if e != nil {
		t.Fatal(e)
	}
	r, e := OpenDurableRegistry(serverRoot, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Register(t.Context(), "owner-a", "same label", p); e != nil {
		t.Fatal(e)
	}
	if e = r.Register(t.Context(), "owner-b", "same label", q); e != nil {
		t.Fatal(e)
	}
	id, other := p.ID(), q.ID()
	if id == other {
		t.Fatal("same ID")
	}
	c := plan(t, p, CreateKey)
	execute(t, c, guard(t, p, CreateKey, "dataset", "write"), al.Inputs{"name": "dataset", "format": "text", "content": "synthetic private data"})
	// Inspect is a live read, not an implicit cached-summary update.
	x, e := r.Inspect(t.Context(), "owner-a", id)
	if e != nil || x["status"] != "online" || x["metadata_current"] != true || x["metadata"].(al.Inputs)["objects"] != int64(1) {
		t.Fatal(x, e)
	}
	if e = r.Close(); e != nil {
		t.Fatal(e)
	}
	p.Close()
	q.Close()
	r, e = OpenDurableRegistry(serverRoot, false)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { r.Close() }()
	x, e = r.Inspect(t.Context(), "owner-a", id)
	if e != nil || x["status"] != "offline" || x["metadata_current"] != false || x["metadata"].(al.Inputs)["objects"] != int64(0) {
		t.Fatal("stale cached summary", x, e)
	}
	if h, e := r.History(t.Context(), "owner-a", id, 5); e != nil || h["status"] != "offline" || h["receipts"] != nil {
		t.Fatal(h, e)
	}
	if _, e = r.Inspect(t.Context(), "owner-b", id); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if _, e = r.Inspect(t.Context(), "owner-a", strings.Repeat("0", 64)); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if e = r.Rehydrate(t.Context(), "owner-a", id, b); !al.Is(e, al.Denied) {
		t.Fatal("same name wrong path", e)
	}
	if e = os.Rename(filepath.Join(a, "data"), filepath.Join(a, "retired")); e != nil {
		t.Fatal(e)
	}
	if e = r.Rehydrate(t.Context(), "owner-a", id, a); !al.Is(e, al.Unavailable) {
		t.Fatal("missing registered path", e)
	}
	if _, e = os.Stat(filepath.Join(a, "data")); !os.IsNotExist(e) {
		t.Fatal("auto recreated")
	}
	if e = os.Mkdir(filepath.Join(a, "data"), 0700); e != nil {
		t.Fatal(e)
	}
	// A different, even empty, directory at the same path cannot be adopted.
	if e = r.Rehydrate(t.Context(), "owner-a", id, a); !al.Is(e, al.Unavailable) {
		t.Fatal("same path replacement", e)
	}
	if dir, e := os.ReadDir(filepath.Join(a, "data")); e != nil || len(dir) != 0 {
		t.Fatal("unexpected write", dir, e)
	}
	if e = os.Remove(filepath.Join(a, "data")); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(filepath.Join(a, "retired"), filepath.Join(a, "data")); e != nil {
		t.Fatal(e)
	}
	if e = r.Rehydrate(t.Context(), "owner-a", id, a); e != nil {
		t.Fatal(e)
	}
	if x, e := r.Inspect(t.Context(), "owner-a", id); e != nil || x["metadata_current"] != true || x["metadata"].(al.Inputs)["objects"] != int64(1) {
		t.Fatal(x, e)
	}
	if h, e := r.History(t.Context(), "owner-a", id, 5); e != nil || h["status"] != "online" || len(h["receipts"].([]any)) != 1 {
		t.Fatal(h, e)
	}
	if got, e := r.List(t.Context(), "owner-b"); e != nil || len(got) != 1 || got[0].(al.Inputs)["project_id"] != other || got[0].(al.Inputs)["status"] != "offline" {
		t.Fatal(got, e)
	}
	if e = r.Close(); e != nil {
		t.Fatal(e)
	}
	// Rehydrate persisted actual summary and did not mutate another project.
	r, e = OpenDurableRegistry(serverRoot, false)
	if e != nil {
		t.Fatal(e)
	}
	if x, e := r.Inspect(t.Context(), "owner-a", id); e != nil || x["status"] != "offline" || x["metadata"].(al.Inputs)["objects"] != int64(1) {
		t.Fatal(x, e)
	}
	if e = r.Rehydrate(t.Context(), "owner-a", id, a); e != nil {
		t.Fatal(e)
	}
	mounted := r.online[id].p
	if got := execute(t, plan(t, mounted, ReadKey), guard(t, mounted, ReadKey, "dataset", "read-after-restart"), al.Inputs{"name": "dataset"}); got["content"] != "synthetic private data" {
		t.Fatal(got)
	}
}
func TestDurableRegistryCopyRefusesAndNoRootScan(t *testing.T) {
	srv, root, copyRoot := projectRoot(t), projectRoot(t), projectRoot(t)
	if e := os.Chmod(srv, 0700); e != nil {
		t.Fatal(e)
	}
	p, e := Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	r, e := OpenDurableRegistry(srv, true)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = r.Register(t.Context(), "owner", "A", p); e != nil {
		t.Fatal(e)
	}
	// A copied store with the exact persisted ID still has distinct physical root.
	dst := filepath.Join(copyRoot, "data")
	if e = os.Mkdir(dst, 0700); e != nil {
		t.Fatal(e)
	}
	for _, n := range []string{"state.json", "store.lock"} {
		b, e := os.ReadFile(filepath.Join(root, "data", n))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dst, n), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	q, e := Open(copyRoot, false)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	if q.ID() != p.ID() {
		t.Fatal("test copy wrong")
	}
	if e = r.Register(t.Context(), "owner", "B", q); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if e = r.Rehydrate(t.Context(), "owner", p.ID(), copyRoot); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	// Registry restart reads only its own data even with the registered path
	// removed; no incidental root inspection/creation.
	id := p.ID()
	p.Close()
	r.Close()
	if e = os.Rename(root, root+"-gone"); e != nil {
		t.Fatal(e)
	}
	r, e = OpenDurableRegistry(srv, false)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if x, e := r.Inspect(t.Context(), "owner", id); e != nil || x["status"] != "offline" {
		t.Fatal(x, e)
	}
	if _, e = os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("registry restart touched project")
	}
	if e = r.Rehydrate(t.Context(), "owner", id, root); !al.Is(e, al.Unavailable) {
		t.Fatal(e)
	}
	// Return moved directory to test cleanup.
	if e = os.Rename(root+"-gone", root); e != nil {
		t.Fatal(e)
	}
}
func TestDurableRegistryActualHTTPMetadataOnly(t *testing.T) {
	srv, root := projectRoot(t), projectRoot(t)
	if e := os.Chmod(srv, 0700); e != nil {
		t.Fatal(e)
	}
	p, e := Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	r, e := OpenDurableRegistry(srv, true)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = r.Register(t.Context(), "owner", "Lab", p); e != nil {
		t.Fatal(e)
	}
	execute(t, plan(t, p, CreateKey), guard(t, p, CreateKey, "secret", "write"), al.Inputs{"name": "secret", "format": "text", "content": "synthetic-private-value"})
	server := httptest.NewUnstartedServer(nil)
	host := server.Listener.Addr().String()
	h, e := MetadataHTTP(r, host, func(q *http.Request) (string, bool) {
		switch q.Header.Get("Authorization") {
		case "synthetic-owner-token":
			return "owner", true
		case "synthetic-foreign-token":
			return "foreign", true
		}
		return "", false
	})
	if e != nil {
		t.Fatal(e)
	}
	server.Config.Handler = h
	server.Start()
	defer server.Close()
	send := func(body, auth, origin, path string, status int) string {
		t.Helper()
		q, e := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Origin", origin)
		q.Header.Set("Authorization", auth)
		resp, e := server.Client().Do(q)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		raw, e := io.ReadAll(resp.Body)
		if e != nil || resp.StatusCode != status {
			t.Fatalf("%d %s %v", resp.StatusCode, raw, e)
		}
		text := string(raw)
		for _, bad := range []string{root, srv, "synthetic-private-value", "input_sha256", "local_approved_root"} {
			if strings.Contains(text, bad) {
				t.Fatal("leak", bad)
			}
		}
		return text
	}
	org := server.URL
	if got := send(`{"action":"list"}`, "synthetic-owner-token", org, RegistryPath, 200); !strings.Contains(got, p.ID()) || !strings.Contains(got, `"objects":1`) {
		t.Fatal(got)
	}
	inspect := `{"action":"inspect","project_id":"` + p.ID() + `"}`
	send(inspect, "synthetic-foreign-token", org, RegistryPath, 403)
	send(inspect, "", org, RegistryPath, 403)
	send(inspect, "synthetic-owner-token", "http://untrusted.invalid", RegistryPath, 403)
	send(inspect, "synthetic-owner-token", org, RegistryPath+"?path=x", 403)
	send(`{"action":"register","path":"/tmp"}`, "synthetic-owner-token", org, RegistryPath, 422)
	send(`{"action":"list","action":"list"}`, "synthetic-owner-token", org, RegistryPath, 422)
	if got := send(`{"action":"history","project_id":"`+p.ID()+`","limit":1}`, "synthetic-owner-token", org, RegistryPath, 200); !strings.Contains(got, `"status":"online"`) || !strings.Contains(got, `"status":"stored"`) {
		t.Fatal(got)
	}
	send(strings.Repeat("x", 4097), "synthetic-owner-token", org, RegistryPath, 413)
	chunk, e := http.NewRequest(http.MethodPost, server.URL+RegistryPath, io.NopCloser(strings.NewReader(`{"action":"list"}`)))
	if e != nil {
		t.Fatal(e)
	}
	chunk.Header.Set("Content-Type", "application/json")
	chunk.Header.Set("Origin", org)
	chunk.Header.Set("Authorization", "synthetic-owner-token")
	chunk.ContentLength = -1
	cx, e := server.Client().Do(chunk)
	if e != nil {
		t.Fatal(e)
	}
	cx.Body.Close()
	if cx.StatusCode != 413 {
		t.Fatal("chunked", cx.StatusCode)
	}

	if _, e = MetadataHTTP(r, "0.0.0.0:8080", func(*http.Request) (string, bool) { return "owner", true }); !al.Is(e, al.Denied) {
		t.Fatal("wildcard listener", e)
	}
}

func TestDurableRegistrySameDirectoryForeignMarker(t *testing.T) {
	srv, pRoot, foreignSrv, foreignProject := projectRoot(t), projectRoot(t), projectRoot(t), projectRoot(t)
	for _, x := range []string{srv, foreignSrv} {
		if e := os.Chmod(x, 0700); e != nil {
			t.Fatal(e)
		}
	}
	p, e := Open(pRoot, true)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	q, e := Open(foreignProject, true)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	r, e := OpenDurableRegistry(srv, true)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	other, e := OpenDurableRegistry(foreignSrv, true)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if e = r.Register(t.Context(), "owner", "Lab", p); e != nil {
		t.Fatal(e)
	}
	if e = other.Register(t.Context(), "owner", "Other", q); e != nil {
		t.Fatal(e)
	}
	// Copy an exact independently valid foreign state into unchanged directory.
	raw, e := os.ReadFile(filepath.Join(foreignSrv, "storage-registry", "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(srv, "storage-registry", "state.json")
	tmp := target + ".test-replacement"
	if e = os.WriteFile(tmp, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(tmp, target); e != nil {
		t.Fatal(e)
	}
	if _, e = r.List(t.Context(), "owner"); !al.Is(e, al.Conflict) {
		t.Fatal("foreign restored marker exposed", e)
	}
	if e = r.Refresh(t.Context(), "owner", p.ID()); !al.Is(e, al.Conflict) {
		t.Fatal("foreign restored marker mutated", e)
	}
	actual, e := os.ReadFile(target)
	if e != nil || string(actual) != string(raw) {
		t.Fatal("foreign valid state changed", e)
	}
}

func TestRegistryV2DirectPeerAndBoundServer(t *testing.T) {
	srv, root := projectRoot(t), projectRoot(t)
	if e := os.Chmod(srv, 0700); e != nil {
		t.Fatal(e)
	}
	p, e := Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	r, e := OpenDurableRegistry(srv, true)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = r.Register(t.Context(), "owner", "Mine", p); e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	auth := func(q *http.Request) (string, bool) { calls.Add(1); return "owner", true }
	h, e := MetadataHTTP(r, "127.0.0.1:12345", auth)
	if e != nil {
		t.Fatal(e)
	}
	for _, peer := range []string{"192.0.2.1:123", "[2001:db8::1]:123", "127.0.0.1", "localhost:123", "127.0.0.1:0", ""} {
		q := httptest.NewRequest(http.MethodPost, "/api/project-data/storages", strings.NewReader(`{"action":"list"}`))
		q.Host = "127.0.0.1:12345"
		q.RemoteAddr = peer
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Origin", "http://127.0.0.1:12345")
		q.Header.Set("X-Forwarded-For", "127.0.0.1")
		q.Header.Set("Forwarded", "for=127.0.0.1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		if w.Code != 403 || calls.Load() != 0 || w.Body.String() != `{"error":"refused"}` {
			t.Fatal(peer, w.Code, w.Body.String(), calls.Load())
		}
	}
	l, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- ServeMetadata(ctx, l, r, auth) }()
	host := l.Addr().String()
	url := "http://" + host
	q, e := http.NewRequest(http.MethodPost, url+RegistryPath, strings.NewReader(`{"action":"list"}`))
	if e != nil {
		t.Fatal(e)
	}
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Origin", url)
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, e := c.Do(q)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := io.ReadAll(resp.Body)
	resp.Body.Close()
	if e != nil || resp.StatusCode != 200 || !strings.Contains(string(raw), p.ID()) || calls.Load() != 1 {
		t.Fatal(resp.StatusCode, string(raw), calls.Load(), e)
	}
	cancel()
	select {
	case e = <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("not stopped")
	}
	if _, e = c.Do(q); e == nil {
		t.Fatal("still serving")
	}
}
func TestRegistryV2ForeignProjectStateOfflineAndNoRehydrate(t *testing.T) {
	srv, a, b := projectRoot(t), projectRoot(t), projectRoot(t)
	if e := os.Chmod(srv, 0700); e != nil {
		t.Fatal(e)
	}
	p, e := Open(a, true)
	if e != nil {
		t.Fatal(e)
	}
	foreign, e := Open(b, true)
	if e != nil {
		t.Fatal(e)
	}
	defer foreign.Close()
	r, e := OpenDurableRegistry(srv, true)
	if e != nil {
		t.Fatal(e)
	}
	id := p.ID()
	if e = r.Register(t.Context(), "owner", "Mine", p); e != nil {
		t.Fatal(e)
	}
	execute(t, plan(t, foreign, CreateKey), guard(t, foreign, CreateKey, "secret", "foreign"), al.Inputs{"name": "secret", "format": "text", "content": "foreign data"})
	raw, e := os.ReadFile(filepath.Join(foreign.data, "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(p.data, "state.json")
	if e = os.WriteFile(target, raw, 0600); e != nil {
		t.Fatal(e)
	}
	x, e := r.Inspect(t.Context(), "owner", id)
	if e != nil || x["status"] != "offline" || x["metadata_current"] != false || x["metadata"].(al.Inputs)["objects"] != int64(0) {
		t.Fatal(x, e)
	}
	h, e := r.History(t.Context(), "owner", id, 8)
	if e != nil || h["status"] != "offline" || h["receipts"] != nil {
		t.Fatal(h, e)
	}
	if e = r.Refresh(t.Context(), "owner", id); !al.Is(e, al.Conflict) {
		t.Fatal("refresh accepted", e)
	}
	if e = r.Close(); e != nil {
		t.Fatal(e)
	}
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	r, e = OpenDurableRegistry(srv, false)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = r.Rehydrate(t.Context(), "owner", id, a); !al.Is(e, al.Conflict) {
		t.Fatal("rehydrate accepted", e)
	}
	got, e := os.ReadFile(target)
	if e != nil || !bytes.Equal(raw, got) {
		t.Fatal("foreign data changed", e)
	}
	x, e = r.Inspect(t.Context(), "owner", id)
	if e != nil || x["status"] != "offline" || x["metadata_current"] != false {
		t.Fatal(x, e)
	}
}
