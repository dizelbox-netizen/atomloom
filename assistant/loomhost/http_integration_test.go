package main

import (
	"bufio"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Test-only entrypoint used by tests/test_loom_http_skill.py. Neither the
// synthetic TLS roots nor the control channel exist in the installed host.
func TestHTTPSkillFixture(t *testing.T) {
	dir := os.Getenv("LOOM_TEST_PRIVATE_DIR")
	if dir == "" {
		t.Skip("requires the Python acceptance harness")
	}
	if !privateHTTPDir(dir) {
		t.Fatal("invalid fixture")
	}
	grants := filepath.Join(dir, "http-host")
	if err := initializeHTTP(grants); err != nil {
		t.Fatal(err)
	}
	var lock sync.Mutex
	var calls []string
	var ports []string
	state := "pending"
	peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		defer lock.Unlock()
		call := r.Method + " " + r.URL.Path
		calls = append(calls, call)
		ports = append(ports, r.RemoteAddr)
		if r.Header.Get("Authorization") != "Bearer synthetic-token" {
			http.Error(w, "wrong credential", 401)
			return
		}
		switch call {
		case "GET /state":
			io.WriteString(w, state)
		case "GET /one", "GET /two":
			io.WriteString(w, r.URL.Path)
		case "POST /submit", "POST /disconnect", "POST /unchanged":
			raw, err := io.ReadAll(r.Body)
			if err != nil || string(raw) != "{\"next\":\"done\"}" || r.Header.Get("Content-Type") != "application/json" {
				http.Error(w, "invalid body", 400)
				return
			}
			if call != "POST /unchanged" {
				state = "done"
			}
			if call == "POST /disconnect" {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					conn.Close()
				}
				return
			}
			w.WriteHeader(204)
		default:
			http.Error(w, "unexpected request", 404)
		}
	}))
	defer peer.Close()
	roots := x509.NewCertPool()
	roots.AddCert(peer.Certificate())
	var srv *http.Server
	var host *httpHost
	start := func() {
		listener, err := listen(filepath.Join(dir, "live.sock"))
		if err != nil {
			t.Fatal(err)
		}
		service := newService()
		host = newHTTPHost(grants, roots)
		service.httpHost = host
		srv = &http.Server{Handler: service}
		go srv.Serve(listener)
	}
	stop := func() { srv.Close(); host.pool.Close() }
	start()
	defer stop()
	fmt.Println(peer.URL)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		switch in.Text() {
		case "restart":
			stop()
			start()
		case "pending":
			lock.Lock()
			state = "pending"
			lock.Unlock()
		case "calls":
		default:
			return
		}
		lock.Lock()
		json.NewEncoder(os.Stdout).Encode(map[string]any{"calls": calls, "ports": ports})
		lock.Unlock()
	}
}
