package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func TestLabelingCapacityPartialDayStatusBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_CAPACITY_BROWSER_NODE"), os.Getenv("TRADERTIP_CAPACITY_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_CAPACITY_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated capacity browser environment required")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), func(line string) {
		if strings.Contains(line, "full relabel staged ticker") {
			cancel()
		}
	})
	oldest := time.Now().In(mskZone).AddDate(0, 0, -17)
	enabledModulesRaw(t, filepath.Join(cfg.BaseDir(), "raw"), oldest, "GAZP", 400)
	d := &dashboard{ai: ai, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}
	handler := d.handler()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/ai-strategy/retrain", nil).WithContext(ctx))
	var result aistrat.LabelAllAndRetrainResult
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ProcessedDays != 0 || result.ProcessedFiles != 1 || result.TotalFiles != 7 || !result.StagingSaved || result.DatasetUpdated || result.Error != "context canceled" {
		t.Fatal("partial ticker fixture", w.Body.String())
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read only", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	command := exec.Command(node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	bytes, err := command.CombinedOutput()
	t.Log(string(bytes))
	if err != nil {
		t.Fatal("partial-day browser", err)
	}
}
