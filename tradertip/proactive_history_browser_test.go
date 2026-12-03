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

	"tradertip/internal/proactive"
)

func TestProactiveHistoryActualBrowser(t *testing.T) {
	node, script, out := os.Getenv("TRADERTIP_PH_NODE"), os.Getenv("TRADERTIP_PH_BROWSER"), os.Getenv("TRADERTIP_PH_OUTPUT")
	if node == "" || script == "" || out == "" {
		t.Skip("explicit isolated history browser required")
	}
	root := t.TempDir()
	owned := filepath.Join(root, "selected-account/proactive/branches.jsonl")
	shared := filepath.Join(root, "proactive/branches.jsonl")
	settingsPath := filepath.Join(root, "tune/proactive.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{owned, shared} {
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(shared, historyFixtureLine("999"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(owned, historyFixtureLine("-7"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := proactive.DefaultCfg()
	cfg.RegistryPath = owned
	controller := proactive.New(cfg)
	controller.BeginSession("2026-01-12")
	isolated := proactive.NewIsolated(cfg)
	isolated.BeginSession("2026-01-12")
	_, broker := inspectionEngine(t)
	base := (&dashboard{tuneDataDir: root}).handler()
	var mu sync.Mutex
	mode := "own"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/__fixture/mode" {
			mu.Lock()
			defer mu.Unlock()
			mode = r.URL.Query().Get("value")
			if err := os.Remove(settingsPath); err != nil && !os.IsNotExist(err) {
				http.Error(w, "fixture settings reset", 500)
				return
			}
			if mode == "settings-valid" || mode == "settings-bad" || mode == "settings-duplicate" || mode == "settings-runtime-bad" {
				value := `{"soft_size_mul":0.25}`
				if mode == "settings-bad" || mode == "settings-runtime-bad" {
					value = "{bad"
				}
				if mode == "settings-duplicate" {
					value = `{"soft_size_mul":0.25,"soft_size_mul":1}`
				}
				if err := os.WriteFile(settingsPath, []byte(value), 0600); err != nil {
					http.Error(w, "fixture settings", 500)
					return
				}
			}
			if err := os.Remove(owned + ".pending"); err != nil && !os.IsNotExist(err) {
				http.Error(w, "fixture marker reset", 500)
				return
			}
			raw := historyFixtureLine("-7")
			switch mode {
			case "missing":
				os.Remove(owned)
			case "malformed":
				raw = append(raw, []byte("broken\n")...)
			case "truncated":
				raw = raw[:len(raw)-1]
			case "empty":
				raw = []byte{}
			case "duplicate":
				raw = append(historyFixtureLine("0.1"), historyFixtureLine("0.1")...)
				raw = append(raw, historyFixtureLine("0.2")...)
			case "directions":
				raw = append(raw, []byte(`{"date":"2026-01-12","ticker":"SBER","branch":"historical","kind":"pullbackLevel","dir":-1,"pnl":2}`+"\n")...)
			case "pending":
				if err := os.WriteFile(owned+".pending", []byte("interrupted fixture\n"), 0600); err != nil {
					http.Error(w, "fixture marker", 500)
					return
				}
			case "own", "no-account", "isolated", "authority", "offline", "hang", "settings-valid", "settings-bad", "settings-duplicate", "settings-missing", "settings-runtime-bad":
			default:
				http.Error(w, "fixture mode", 400)
				return
			}
			if mode != "missing" {
				if err := os.WriteFile(owned, raw, 0600); err != nil {
					http.Error(w, "fixture write", 500)
					return
				}
			}
			w.WriteHeader(204)
			return
		}
		if r.URL.Path != "/api/proactive/state" {
			base.ServeHTTP(w, r)
			return
		}
		mu.Lock()
		current := mode
		if current == "offline" {
			mu.Unlock()
			http.Error(w, "fixture unavailable", 503)
			return
		}
		if current == "hang" {
			mu.Unlock()
			<-r.Context().Done()
			return
		}
		d := &dashboard{tuneDataDir: root, account: "selected-account", br: broker, eng: &Engine{cfg: EngineConfig{Proactive: controller}}}
		if current == "settings-valid" || current == "settings-bad" || current == "settings-duplicate" || current == "settings-missing" {
			d.eng = nil
		}
		if current == "no-account" {
			d.account = ""
			d.eng = nil
		}
		if current == "isolated" {
			d.eng = &Engine{cfg: EngineConfig{Proactive: isolated}}
		}
		if current == "authority" {
			recorder := httptest.NewRecorder()
			d.apiProactiveStateHandler(recorder, r)
			var value map[string]any
			json.Unmarshal(recorder.Body.Bytes(), &value)
			value["registryEvidence"].(map[string]any)["executionAuthorized"] = true
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(value)
		} else {
			d.apiProactiveStateHandler(w, r)
		}
		mu.Unlock()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, out)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	log, err := command.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Status string
		Checks []string
	}
	raw, err := os.ReadFile(filepath.Join(out, "result.json"))
	if err != nil || json.Unmarshal(raw, &result) != nil || result.Status != "PASS_PROACTIVE_HISTORY_BROWSER" || len(result.Checks) < 12 {
		t.Fatal("incomplete history browser", err)
	}
	if broker.reads != 0 || len(broker.requests) != 0 {
		t.Fatal("history browser touched broker")
	}
}
