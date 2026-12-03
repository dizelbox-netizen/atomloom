package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"
)

func TestExecutionControlsActualBrowserOrigin(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_EC_NODE"), os.Getenv("TRADERTIP_EC_BROWSER"), os.Getenv("TRADERTIP_EC_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser required")
	}
	eng := &Engine{manual: true}
	h := (&dashboard{eng: eng}).handler()
	type observedRequest struct {
		Path, Origin, FetchSite string
		Status                  int
	}
	var mu sync.Mutex
	requests := []observedRequest{}
	page := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><link rel="icon" href="data:,"><title>Isolated origin test</title><p>SYNTHETIC TEST — NO BROKER</p>`))
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__probe" {
			page(w, r)
			return
		}
		if r.URL.Path == "/__state" {
			mu.Lock()
			defer mu.Unlock()
			_ = json.NewEncoder(w).Encode(struct {
				Manual, Short bool
				Requests      []observedRequest
			}{eng.Manual(), eng.ShortEnabled(), append([]observedRequest{}, requests...)})
			return
		}
		if r.Method == http.MethodPost {
			recorder := httptest.NewRecorder()
			h.ServeHTTP(recorder, r)
			mu.Lock()
			requests = append(requests, observedRequest{r.URL.Path, r.Header.Get("Origin"), r.Header.Get("Sec-Fetch-Site"), recorder.Code})
			mu.Unlock()
			for k, values := range recorder.Header() {
				w.Header()[k] = values
			}
			w.WriteHeader(recorder.Code)
			_, _ = w.Write(recorder.Body.Bytes())
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	foreign := httptest.NewServer(http.HandlerFunc(page))
	defer foreign.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, foreign.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("browser origin check:", err)
	}
	mu.Lock()
	defer mu.Unlock()
	blocked := 0
	for _, request := range requests {
		if request.Origin == foreign.URL {
			if request.Status != http.StatusForbidden || request.FetchSite != "same-site" {
				t.Fatal("browser origin did not reach the common guard", request)
			}
			blocked++
		}
	}
	if blocked != 3 || !eng.Manual() || eng.ShortEnabled() {
		t.Fatal("browser attack changed execution controls", blocked)
	}
}
