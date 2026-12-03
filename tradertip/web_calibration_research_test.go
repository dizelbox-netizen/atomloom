package main

import (
	"context"
	"encoding/json"
	"errors"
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

func TestCalibrationWorkerActualStatusBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_CALIBRATION_NODE"), os.Getenv("TRADERTIP_CALIBRATION_SCRIPT"), os.Getenv("TRADERTIP_CALIBRATION_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated calibration browser environment required")
	}
	var origins []map[string]string
	for _, fixture := range []string{"network", "shape", "shape-canceled"} {
		kind := strings.Split(fixture, "-")[0]
		cfg := aistrat.DefaultConfig()
		cfg.Storage.Path = t.TempDir()
		cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
		cfg.Shape.BiasStrength = 1
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		ai := aistrat.NewAIStrategy(cfg, func(line string) {
			if fixture == "shape-canceled" && strings.Contains(line, "calibration publication committed") {
				cancel()
			}
		})
		root, err := cfg.Dir("raw")
		if err != nil {
			t.Fatal(err)
		}
		prices := make([]float64, 60)
		for i := range prices {
			prices[i] = 100 + float64(i)*.001
		}
		days := 10
		if kind == "network" {
			days = 40
		}
		for i := days; i >= 1; i-- {
			writeDeclaredAIForecastDay(t, root, time.Now().In(mskZone).AddDate(0, 0, -i), "SBER", prices)
		}
		var saved string
		if kind == "network" {
			report, callErr := ai.WalkForwardForecastContext(ctx, root, 60, 2, 10, 5)
			err = callErr
			if report != nil {
				saved = report.SavedCalib
			}
		} else {
			report, callErr := ai.WalkForwardShapeContext(ctx, root, 6, 2)
			err = callErr
			if report != nil {
				saved = report.SavedCalib
			}
		}
		state := "completed"
		if fixture == "shape-canceled" {
			state = "canceled"
			if !errors.Is(err, context.Canceled) {
				t.Fatal("partial fixture lost cancellation", err)
			}
		} else if err != nil {
			t.Fatal(fixture, err)
		}
		if saved == "" {
			t.Fatal("actual calibration fixture did not commit")
		}
		d := &dashboard{ai: ai, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}
		handler := d.handler()
		// Status reads must retain the declared partial outcome without input copies.
		if fixture == "shape-canceled" {
			inputs := filepath.Join(cfg.BaseDir(), "research-inputs")
			backup := filepath.Join(t.TempDir(), "saved-inputs")
			if err := os.Rename(inputs, backup); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=status", nil))
			var body struct {
				Research aistrat.DailyResearchStatus `json:"daily_research"`
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Research.CalibrationPublished != "shape" || body.Research.State != "canceled" || body.Research.HistoryVerified || body.Research.ExecutionAuthorized || body.Research.LiveApproved {
				t.Fatal("bounded declared status lost partial outcome or invented authority", w.Code, w.Body.String())
			}
			if _, err := os.Stat(inputs); !os.IsNotExist(err) {
				t.Fatal("read recreated input archive", err)
			}
			if err := os.Rename(backup, inputs); err != nil {
				t.Fatal(err)
			}
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "read only", 405)
				return
			}
			handler.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		origins = append(origins, map[string]string{"kind": kind, "state": state, "origin": server.URL})
	}
	path := filepath.Join(t.TempDir(), "calibration-origins.json")
	raw, _ := json.Marshal(origins)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script, path, output)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("actual calibration browser: %v\n%s", err, output)
	}
}
