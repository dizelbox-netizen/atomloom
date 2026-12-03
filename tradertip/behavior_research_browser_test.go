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

func TestBehaviorResearchActualBrowser(t *testing.T) {
	node, script, out := os.Getenv("TRADERTIP_BE_NODE"), os.Getenv("TRADERTIP_BE_BROWSER"), os.Getenv("TRADERTIP_BE_OUTPUT")
	if node == "" || script == "" || out == "" {
		t.Skip("explicit isolated behavior browser required")
	}
	paths, result := behaviorCustomStudyFixture(t)
	archive := filepath.Join(paths.Data, "behavior", "research-drafts", result.Draft.ID+".json")
	original, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	value, _ := json.Marshal(result)
	if err := os.WriteFile(paths.lastPath(), value, 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{behPaths: &paths, tuneDataDir: paths.Data}
	base := d.handler()
	var mu sync.Mutex
	mode := "valid"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/__fixture/behavior" {
			mu.Lock()
			defer mu.Unlock()
			mode = r.URL.Query().Get("value")
			if err := os.WriteFile(archive, original, 0600); err != nil {
				http.Error(w, "fixture archive", 500)
				return
			}
			copy := *result
			receipt := *result.Draft
			copy.Draft = &receipt
			raw := value
			switch mode {
			case "valid", "hang":
			case "legacy":
				raw = []byte(`{"studied":1,"fromRaw":0,"rules":3,"builtAt":"old"}`)
			case "missing":
				if err := os.Remove(paths.lastPath()); err != nil {
					http.Error(w, "fixture summary", 500)
					return
				}
				w.WriteHeader(204)
				return
			case "damaged":
				raw = []byte("broken")
			case "authority":
				copy.Draft.ExecutionAuthorized = true
				raw, _ = json.Marshal(copy)
			case "summary":
				copy.Rules++
				raw, _ = json.Marshal(copy)
			case "archive":
				if err := os.Remove(archive); err != nil {
					http.Error(w, "fixture remove", 500)
					return
				}
			default:
				http.Error(w, "fixture mode", 400)
				return
			}
			if err := os.WriteFile(paths.lastPath(), raw, 0600); err != nil {
				http.Error(w, "fixture save", 500)
				return
			}
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/api/behavior/state" {
			mu.Lock()
			current := mode
			mu.Unlock()
			if current == "hang" {
				<-r.Context().Done()
				return
			}
			mu.Lock()
			d.apiBehaviorStateHandler(w, r)
			mu.Unlock()
			return
		}
		base.ServeHTTP(w, r)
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
	var receipt struct {
		Status string
		Checks []string
	}
	raw, err := os.ReadFile(filepath.Join(out, "result.json"))
	if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Status != "PASS_BEHAVIOR_RESEARCH_BROWSER" || len(receipt.Checks) < 10 {
		t.Fatal("browser proof incomplete", err)
	}
}
