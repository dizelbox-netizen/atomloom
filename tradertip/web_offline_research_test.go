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

func TestOfflineResearchStatusActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_OFFLINE_NODE"), os.Getenv("TRADERTIP_OFFLINE_SCRIPT"), os.Getenv("TRADERTIP_OFFLINE_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated offline-worker browser environment required")
	}
	var origins []map[string]string
	for _, mode := range []string{"offline_backfill", "offline_backfill_net", "offline_disk", "offline_disk_offlock", "offline_forecast", "offline_forecast_live"} {
		cfg := aistrat.DefaultConfig()
		cfg.Storage.Path = t.TempDir()
		ai := aistrat.NewAIStrategy(cfg, nil)
		ctx := context.Background()
		switch mode {
		case "offline_backfill":
			if _, err := ai.TrainBackfillContext(ctx); err != nil {
				t.Fatal(mode, err)
			}
		case "offline_backfill_net":
			if _, err := ai.TrainBackfillNetContext(ctx, .3); err != nil {
				t.Fatal(mode, err)
			}
		case "offline_disk":
			if _, err := ai.RetrainFromDiskContext(ctx, time.Time{}); err != nil {
				t.Fatal(mode, err)
			}
		case "offline_disk_offlock":
			if _, err := ai.RetrainFromDiskOffLockContext(ctx, time.Time{}); err != nil {
				t.Fatal(mode, err)
			}
		default:
			root, err := cfg.Dir("raw")
			if err != nil {
				t.Fatal(err)
			}
			prices := make([]float64, 60)
			for i := range prices {
				prices[i] = 100 + float64(i)*.001
			}
			writeDeclaredAIForecastDay(t, root, time.Now().In(mskZone).AddDate(0, 0, -2), "SBER", prices)
			if mode == "offline_forecast" {
				if _, err := ai.TrainForecastNetContext(ctx); err != nil {
					t.Fatal(mode, err)
				}
			} else if _, err := ai.RetrainForecastLiveContext(ctx); err != nil {
				t.Fatal(mode, err)
			}
		}
		d := &dashboard{ai: ai, ctx: ctx, stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}
		h := d.handler()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "read only", http.StatusMethodNotAllowed)
				return
			}
			h.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		origins = append(origins, map[string]string{"mode": mode, "origin": server.URL})
	}
	path := filepath.Join(t.TempDir(), "offline-origins.json")
	raw, _ := json.Marshal(origins)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script, path, output)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("actual offline worker browser: %v\n%s", err, data)
	}
}
