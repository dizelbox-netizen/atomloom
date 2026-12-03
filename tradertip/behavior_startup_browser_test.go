package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestBehaviorStartupActualBrowser(t *testing.T) {
	node, script, out := os.Getenv("TRADERTIP_BS_NODE"), os.Getenv("TRADERTIP_BS_BROWSER"), os.Getenv("TRADERTIP_BS_OUTPUT")
	if node == "" || script == "" || out == "" {
		t.Skip("explicit isolated startup browser required")
	}
	root, at := startupBehaviorFixture(t)
	loaded := newStartupBehaviorConfiguration(root, true, at)
	loaded.Evidence()
	if err := os.WriteFile(filepath.Join(root, "behavior", "stock-behavior.json"), []byte("disk changed after observed startup"), 0600); err != nil {
		t.Fatal(err)
	}
	missing := newStartupBehaviorConfiguration(t.TempDir(), true, time.Now())
	missing.Evidence()
	invalid := newStartupBehaviorConfiguration(root, true, time.Now())
	invalid.Evidence()
	disabled := newStartupBehaviorConfiguration(root, false, time.Now())
	disabled.Evidence()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	loaded.Apply(e)
	base := (&dashboard{}).handler()
	var mu sync.Mutex
	mode := "loaded"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/__fixture/startup" {
			mu.Lock()
			mode = r.URL.Query().Get("value")
			mu.Unlock()
			w.WriteHeader(204)
			return
		}
		if r.URL.Path != "/api/behavior/runtime" {
			base.ServeHTTP(w, r)
			return
		}
		mu.Lock()
		current := mode
		mu.Unlock()
		if current == "offline" {
			http.Error(w, "fixture unavailable", 503)
			return
		}
		if current == "hang" || current == "hang-body" {
			if current == "hang-body" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"RESEARCH_ONLY",`))
				w.(http.Flusher).Flush()
			}
			<-r.Context().Done()
			return
		}
		d := &dashboard{eng: e, behStartup: loaded}
		switch current {
		case "missing":
			d.behStartup = missing
			d.eng = nil
		case "invalid":
			d.behStartup = invalid
			d.eng = nil
		case "disabled":
			d.behStartup = disabled
			d.eng = nil
		case "no-engine":
			d.eng = nil
		case "loaded", "authority", "future":
		default:
			http.Error(w, "fixture mode", 400)
			return
		}
		recorder := httptest.NewRecorder()
		d.apiBehaviorRuntimeHandler(recorder, r)
		if current == "authority" || current == "future" {
			var doc map[string]any
			if json.Unmarshal(recorder.Body.Bytes(), &doc) != nil {
				http.Error(w, "fixture body", 500)
				return
			}
			source := doc["source"].(map[string]any)
			if current == "authority" {
				source["executionAuthorized"] = true
			} else {
				source["observedAt"] = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(doc)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(recorder.Code)
		w.Write(recorder.Body.Bytes())
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, out)
	command.Env = []string{
		"PATH=/opt/homebrew/bin:/usr/bin:/bin",
		"TRADERTIP_BS_PLAYWRIGHT=" + os.Getenv("TRADERTIP_BS_PLAYWRIGHT"),
		"TRADERTIP_BS_CHROME=" + os.Getenv("TRADERTIP_BS_CHROME"),
	}
	log, err := command.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Status string
		Checks []string
	}
	raw, err := os.ReadFile(filepath.Join(out, "result.json"))
	if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Status != "PASS_BEHAVIOR_STARTUP_BROWSER" || len(receipt.Checks) < 10 {
		t.Fatal("startup browser proof incomplete", err)
	}
}
