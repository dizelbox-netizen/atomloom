package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

// A real embedded dashboard and reference-data handler, with a broker that
// panics on every account or trading method. Browser submissions are intercepted
// and recorded locally; this test makes no claim about broker execution.
func TestManualBuySizingBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_BUY_NODE"), os.Getenv("TRADERTIP_BUY_DRIVER"), os.Getenv("TRADERTIP_BUY_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated buy browser driver required")
	}
	d := &dashboard{stocks: []Stock{{Ticker: "FESH"}, {Ticker: "OTHER"}}, br: &buyConstraintsBroker{lot: 10}, eng: &Engine{cfg: EngineConfig{MinPositionValue: 1000}}}
	handler := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "no mutation permitted", 405)
			return
		}
		if r.URL.Path != "/api/buy/constraints" && len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" {
			http.Error(w, "synthetic browser data required", 503)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, driver, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	raw, err := cmd.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("manual buy browser", err)
	}
}
