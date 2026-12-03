package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/durablefile"
	"tradertip/internal/execution"
	"tradertip/internal/strategy"
)

func TestAIStatusActualHandlersAndBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_STATUS_BROWSER_NODE"), os.Getenv("TRADERTIP_STATUS_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_STATUS_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser driver required")
	}
	root := t.TempDir()
	br := &workflowTestBroker{cash: 10000}
	eng := newExecutionTestEngine(EngineConfig{Manual: true, MaxShare: .1}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetStatePath(filepath.Join(root, "engine.json"))
	ai, _, dayA, dayB := enabledModulesAI(t, filepath.Join(root, "ai"), nil)
	if result := ai.LabelAllAndRetrain(); result.Error != "" || !result.ModelUpdated {
		t.Fatal(result)
	}
	eng.SetAI(ai)
	stocks := []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}, {Ticker: "GAZP", Name: "Synthetic GAZP"}}
	source := workflowTestSource{}
	indicator := mandatoryChoiceIndicator{strategy.Buy}
	quotes, _ := fetchAllQuotes(context.Background(), source, indicator, stocks, 1, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	d := &dashboard{eng: eng, br: br, jn: eng.jn, pf: &Portfolio{Deposit: 10000, path: filepath.Join(root, "portfolio.json")},
		ai: ai, account: "synthetic-ai-status", ctx: context.Background(), stocks: stocks, quotes: quotes, client: source, histClient: source, ind: indicator, interval: 1, history: 2, histCache: map[string]histEntry{}}
	h := d.handler()
	var fixtureMu sync.Mutex
	var saved []byte
	artifact := ""
	changes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fixture/corrupt" || r.URL.Path == "/fixture/repair" {
			if r.Method != http.MethodPost {
				http.Error(w, "POST fixture only", 405)
				return
			}
			fixtureMu.Lock()
			defer fixtureMu.Unlock()
			var err error
			if r.URL.Path == "/fixture/corrupt" {
				if saved != nil {
					http.Error(w, "already corrupted", 409)
					return
				}
				artifact, err = ai.ModelArtifactPath()
				if err == nil {
					saved, err = os.ReadFile(artifact)
				}
				if err == nil {
					ai.CloseDay(time.Now().In(mskZone))
					err = os.WriteFile(artifact, []byte("synthetic corrupt weights"), 0600)
				}
				if err == nil {
					ai.Open()
					if ai.Info().StorageError == "" || ai.Trained() {
						err = fmt.Errorf("actual storage failure was not detected")
					}
				}
			} else {
				if saved == nil {
					http.Error(w, "not corrupted", 409)
					return
				}
				err = durablefile.Write(artifact, saved, 0600)
				if err == nil {
					ai.CloseDay(time.Now().In(mskZone))
					ai.Open()
					if !ai.Trained() || ai.Info().StorageError != "" {
						err = fmt.Errorf("verified repair did not restore the model")
					} else {
						saved = nil
					}
				}
			}
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			changes++
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(ai.Info())
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "production mutations forbidden in status fixture", 405)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output, dayA.Format("2006-01-02"), dayB.Format("2006-01-02"))
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	result, err := command.CombinedOutput()
	t.Log(string(result))
	if err != nil {
		t.Fatal("AI status browser", err)
	}
	fixtureMu.Lock()
	defer fixtureMu.Unlock()
	if changes != 4 || saved != nil || !ai.Trained() || ai.Info().StorageError != "" {
		t.Fatal("fixture did not complete both real fault/repair cycles", changes, ai.Info())
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	if br.requests != 0 {
		t.Fatal("status browsing submitted a fixture order", br.requests)
	}
}
