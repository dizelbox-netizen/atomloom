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

func TestDatasetWriterActualStatusBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_DATASET_BROWSER_NODE"), os.Getenv("TRADERTIP_DATASET_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_DATASET_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated maintenance browser environment required")
	}
	var fixtures []map[string]string
	for _, mode := range []string{"dataset_append", "dataset_replace"} {
		ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), nil)
		var err error
		analyzer := aistrat.NewDayAnalyzer(cfg, nil, nil)
		if mode == "dataset_append" {
			_, err = analyzer.AppendToDatasetContext(context.Background(), nil)
		} else {
			_, err = analyzer.WriteAllToDatasetContext(context.Background(), nil)
		}
		if err != nil {
			t.Fatal(mode, err)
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
		t.Cleanup(server.Close)
		fixtures = append(fixtures, map[string]string{"origin": server.URL, "mode": mode})
	}
	input := filepath.Join(t.TempDir(), "fixtures.json")
	raw, err := json.Marshal(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, input, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	bytes, err := command.CombinedOutput()
	t.Log(string(bytes))
	if err != nil {
		t.Fatal("maintenance browser", err)
	}
}
