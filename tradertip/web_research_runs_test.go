package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestResearchRunLedgerEmbeddedAssetsAreReadOnly(t *testing.T) {
	h := researchConsoleHandler(researchConsoleDashboard(t.TempDir()))
	for _, path := range []string{"/assets/portfolio_runs.json", "/assets/portfolio_runs.csv", "/assets/research_runs.js"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatal("run ledger asset unavailable", path, w.Code)
		}
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatal("ledger mutation route accepted", path)
		}
	}
}

func TestResearchRunLedgerActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_RUN_LEDGER_NODE"), os.Getenv("TRADERTIP_RUN_LEDGER_BROWSER"), os.Getenv("TRADERTIP_RUN_LEDGER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated run-ledger browser required")
	}
	handler := researchConsoleHandler(researchConsoleDashboard(t.TempDir()))
	var mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/mode" {
			values := map[string]int32{"ok": 0, "offline": 1, "hang": 2, "changed": 3, "csv": 4}
			value, ok := values[r.URL.Query().Get("value")]
			if !ok {
				http.Error(w, "unknown fixture mode", 400)
				return
			}
			mode.Store(value)
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/assets/portfolio_runs.json" {
			switch mode.Load() {
			case 1:
				http.Error(w, "fixture unavailable", 503)
				return
			case 2:
				<-r.Context().Done()
				return
			case 3:
				_, _ = w.Write([]byte(`{"decision":"BUY","rows":[]}`))
				return
			}
		}
		if r.URL.Path == "/assets/portfolio_runs.csv" && mode.Load() == 4 {
			_, _ = w.Write([]byte("changed,export\n"))
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	log, err := command.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatal("actual run-ledger browser", err)
	}
	raw, err := os.ReadFile(filepath.Join(output, "result.json"))
	var receipt struct {
		Status string   `json:"status"`
		Checks []string `json:"checks"`
	}
	if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Status != "PASS_RUN_LEDGER_BROWSER" || len(receipt.Checks) < 12 {
		t.Fatal("incomplete run-ledger receipt", err)
	}
}
