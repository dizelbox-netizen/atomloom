package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestOrderHistoryDashboardBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_ORDER_HISTORY_NODE"), os.Getenv("TRADERTIP_ORDER_HISTORY_SCRIPT"), os.Getenv("TRADERTIP_ORDER_HISTORY_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated order-history browser driver required")
	}
	full := evidenceRecord("native-full", 4, 4, 73.9, 295.6, .1478, .1478)
	full.Buy, full.Order.Buy = false, false
	full.Ticker, full.Order.Ticker, full.Order.RequestedShares = "<img src=x onerror=alert(1)>", "<img src=x onerror=alert(1)>", 4
	full.Reason = "<img src=reason> подтверждённый выход"
	unknown := evidenceRecord("native-unknown", 3, 3, 100, 300, 0, 0)
	unknown.FeeSource = "estimated"
	current := evidenceRecord("native-current", 4, 4, 100, 400, 1, 1)
	decision, err := trades.SealEntryDecision(trades.EntryDecision{
		Ticker: current.Ticker, Buy: current.Buy, ReferencePrice: current.Price,
		At: current.At.Add(-time.Second), Strategy: "объёмы",
	})
	if err != nil {
		t.Fatal(err)
	}
	current.Order.EntryDecision = decision
	current.Order.ProactBranch, current.Order.ProactMul = "разворот", .75
	e, br, _ := orderHistoryFixture(t, full, unknown, current)
	e.pending = []*PendingOrder{{ID: "working-fixture", Ticker: "A", Shares: 10, Price: 101, OrderID: "native-current", Status: statusPartial, Filled: 4, Created: time.Now()}}
	f := newPositionFlowFixture(t)
	f.d.eng = e
	handler := f.d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read-only fixture", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, driver, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	if tooling := os.Getenv("TRADERTIP_ORDER_HISTORY_TOOLS"); tooling != "" {
		cmd.Env = append(cmd.Env, "TRADERTIP_ORDER_HISTORY_TOOLS="+tooling)
	}
	raw, err := cmd.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("order-history browser", err)
	}
	if br.buys+br.sells+br.cancels != 0 || len(e.pending) != 1 {
		t.Fatal("browser history changed execution")
	}
}
