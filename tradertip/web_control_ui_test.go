package main

// Actual embedded dashboard and mode handlers, isolated from all broker orders.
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

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestExecutionControlUIActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_CU_NODE"), os.Getenv("TRADERTIP_CU_BROWSER"), os.Getenv("TRADERTIP_CU_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser required")
	}
	root := t.TempDir()
	br := &workflowTestBroker{cash: 10000}
	journal := broker.NewJournal("")
	eng := newRuntimeEngine(filepath.Join(root, "engine.json"), EngineConfig{Manual: true, MaxShare: .1}, br, journal, nil, execution.CostModel{}, false)
	store, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	eng.SetTrades(store)
	source := workflowTestSource{}
	indicator := mandatoryChoiceIndicator{strategy.Hold}
	stocks := []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}
	quotes, _ := fetchAllQuotes(context.Background(), source, indicator, stocks, 1, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	d := &dashboard{eng: eng, br: br, jn: journal, pf: &Portfolio{Deposit: 10000, path: filepath.Join(root, "portfolio.json")},
		tr: store, allTr: store, account: "fixture", ctx: context.Background(), tuneDataDir: filepath.Join(root, "tune"),
		stocks: stocks, quotes: quotes, client: source, histClient: source, ind: indicator, interval: 1, history: 2, histCache: map[string]histEntry{}}
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/__control-state" {
			_ = json.NewEncoder(w).Encode(struct{ Manual, Short bool }{eng.Manual(), eng.ShortEnabled()})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && (r.URL.Path == "/api/mode" || r.URL.Path == "/api/short")) {
			http.Error(w, "fixture permits only mode controls", http.StatusMethodNotAllowed)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("execution-control UI browser:", err)
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	if br.requests != 0 || br.quantity != 0 || br.cash != 10000 {
		t.Fatal("control UI fixture submitted an order or changed capital")
	}
}
