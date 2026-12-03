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

func TestRelabelRetirementActualStatusBrowser(t *testing.T) {
	config, node, script, output := os.Getenv("TRADERTIP_LRR_BROWSER_CONFIG"), os.Getenv("TRADERTIP_LRR_BROWSER_NODE"), os.Getenv("TRADERTIP_LRR_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_LRR_BROWSER_OUTPUT")
	if config == "" || node == "" || script == "" || output == "" {
		t.Skip("explicit isolated legacy-retirement browser fixture required")
	}
	cfg, err := aistrat.Load(config)
	if err != nil {
		t.Fatal(err)
	}
	ai := aistrat.NewAIStrategy(cfg, nil)
	status := ai.LatestResearchStatus(context.Background())
	if status.Mode != "relabel_retire" || status.State != "completed" {
		t.Fatal("fixture has no real retirement terminal", status)
	}
	d := &dashboard{ai: ai, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}
	handler := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read only", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	input := filepath.Join(t.TempDir(), "fixtures.json")
	raw, _ := json.Marshal([]map[string]string{{"origin": server.URL, "mode": "relabel_retire"}})
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, input, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	bytes, err := cmd.CombinedOutput()
	t.Log(string(bytes))
	if err != nil {
		t.Fatal("retirement browser", err)
	}
}
