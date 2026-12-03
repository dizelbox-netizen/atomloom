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

	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/simarchive"
	"tradertip/internal/tune"
)

func TestSimulationPublicationActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_AP1_BROWSER_NODE"), os.Getenv("TRADERTIP_AP1_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_AP1_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated AP1 browser driver required")
	}
	raw, stocks, p := basketRequestFixture(t)
	testBasketResearchSession(t, raw)
	p.Cost = execution.CostModel{CommissionPct: .001}
	start := stocks[0].Candles[0].Begin.In(rawMSK)
	from := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, rawMSK)
	p.EvaluationWindow = &backtest.BasketEvaluationWindow{From: from, Until: from.AddDate(0, 0, 1)}
	settled := runBasketExperiment(basketRequestControl{}, stocks, p)
	if settled == nil || settled.Full.InputError != "" || settled.Attempt == nil || !settled.Attempt.Recorded {
		t.Fatal("registered browser control unavailable")
	}
	all, h, _ := simAccountingBuild(t, settled, stocks, p.Initial)
	empty := runBasketExperiment(simAccountingSignal{BuyAt: 999}, stocks, p)
	if empty == nil || empty.Full.InputError != "" || empty.Attempt == nil || !empty.Attempt.Recorded {
		t.Fatal("registered zero control unavailable")
	}
	zero, hZero, _ := simAccountingBuild(t, empty, stocks, p.Initial)
	if len(all) != 1 || len(zero) != 0 {
		t.Fatal("browser controls do not exercise completed/zero outcomes")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "tune")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sim-history.json"), []byte(`{"from":"2026-01-01","to":"2026-01-12","trades":99,"pnl":99999}`), 0600); err != nil {
		t.Fatal(err)
	}
	d := newDashboard(nil, nil, nil, nil, nil, nil, nil, "test", 5, 60, 30, 20, 5, .01, false, true, 0, 0, "127.0.0.1:0")
	d.SetTune(nil, root, tune.Bases{})
	handler := d.handler()
	var mu sync.Mutex
	offline := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/__fixture/selection" {
			if r.Method != http.MethodPost {
				http.Error(w, "fixture POST only", 405)
				return
			}
			var err error
			switch r.URL.Query().Get("mode") {
			case "publish":
				offline = false
				err = publishTuneSimulationArtifacts(root, all, h)
			case "zero":
				offline = false
				err = publishTuneSimulationArtifacts(root, zero, hZero)
			case "corrupt":
				err = os.WriteFile(filepath.Join(dir, simarchive.Directory, "selected.json"), []byte(`{`), 0600)
			case "offline":
				offline = true
			default:
				http.Error(w, "unknown fixture mode", 400)
				return
			}
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(204)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "mutations forbidden", 405)
			return
		}
		if offline && r.URL.Path == "/api/tune/state" {
			http.Error(w, "synthetic API unavailable", 503)
			return
		}
		switch r.URL.Path {
		case "/api/tune/state", "/api/tune/journal", "/api/tune/grid", "/api/tune/opt", "/auto-tune":
			handler.ServeHTTP(w, r)
		default:
			if len(r.URL.Path) > 8 && r.URL.Path[:8] == "/assets/" {
				handler.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	log, err := command.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal("actual AP1 browser failed", err)
	}
	result, err := os.ReadFile(filepath.Join(output, "result.json"))
	var receipt struct {
		Status    string   `json:"status"`
		Checks    []string `json:"checks"`
		Mutations []string `json:"mutations"`
	}
	if err != nil || json.Unmarshal(result, &receipt) != nil || receipt.Status != "PASSED" || len(receipt.Checks) < 12 || len(receipt.Mutations) != 0 {
		t.Fatal("browser receipt incomplete", err, string(result))
	}
}
