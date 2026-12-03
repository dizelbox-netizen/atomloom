package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/aistrat"
)

func TestAIWorkStatusHTTPReadOnlyAndNoHistoryReads(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	a := aistrat.NewAIStrategy(cfg, nil)
	d := &dashboard{ai: a, ctx: context.Background()}
	get := func() aistrat.WorkStatus {
		t.Helper()
		w := httptest.NewRecorder()
		d.apiAIStrategyHandler(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=status", nil))
		var out struct {
			Enabled bool               `json:"enabled"`
			CatchUp aistrat.WorkStatus `json:"catchup"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Enabled || !out.CatchUp.ReadOnly {
			t.Fatal(w.Body.String())
		}
		return out.CatchUp
	}
	if status := get(); status.State != "not_started" {
		t.Fatal(status)
	}
	if _, err := os.Stat(filepath.Join(cfg.BaseDir(), "raw")); !os.IsNotExist(err) {
		t.Fatal("status scanned/created raw history")
	}
	root := filepath.Join(cfg.BaseDir(), "catchup-work")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	progress := []byte(`{"version":1,"configSHA256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","classifierModelID":"","forecastInputID":"","forecastStoreID":"","shapeInputID":"","forecastPending":true,"shapesPending":true,"lastError":"<img src=x onerror=alert(1)>","lastPhase":"forecast","usage":{"bytes":1048576,"files":2,"rows":30},"resourceDeferred":true,"remainingDays":4,"updatedAt":"2026-11-13T10:00:00Z"}`)
	p := filepath.Join(root, "progress.json")
	if err := os.WriteFile(p, progress, 0600); err != nil {
		t.Fatal(err)
	}
	if status := get(); status.State != "deferred" || status.RemainingDays != 4 || status.Usage.Bytes != 1048576 {
		t.Fatal(status)
	}
	after, _ := os.ReadFile(p)
	if string(after) != string(progress) {
		t.Fatal("HTTP GET mutated job")
	}
	if err := os.WriteFile(p, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if status := get(); status.State != "unavailable" {
		t.Fatal(status)
	}
}

func TestAIWorkStatusBrowser(t *testing.T) {
	node, driver, out := os.Getenv("TRADERTIP_AI_WORK_NODE"), os.Getenv("TRADERTIP_AI_WORK_SCRIPT"), os.Getenv("TRADERTIP_AI_WORK_OUTPUT")
	if node == "" || driver == "" || out == "" {
		t.Skip("explicit isolated AI-work browser driver required")
	}
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	root := filepath.Join(cfg.BaseDir(), "catchup-work")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	progress := map[string]any{"version": 1, "configSHA256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "classifierModelID": "", "forecastInputID": "", "forecastStoreID": "", "shapeInputID": "", "forecastPending": true, "shapesPending": true, "lastError": "<img src=x onerror=alert(1)>", "lastPhase": "forecast", "usage": map[string]any{"bytes": 1048576, "files": 2, "rows": 30}, "resourceDeferred": true, "remainingDays": 4, "updatedAt": "2026-11-13T10:00:00Z"}
	raw, _ := json.Marshal(progress)
	path := filepath.Join(root, "progress.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{ai: ai, ctx: context.Background(), histCache: map[string]histEntry{}}
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read-only fixture", 405)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, driver, server.URL, out)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal("AI work browser", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(raw) {
		t.Fatal("browser changed job progress")
	}
}
