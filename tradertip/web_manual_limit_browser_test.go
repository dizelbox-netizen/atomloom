package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"tradertip/internal/broker"
)

// Synthetic account reads provide exact known amounts and a real engine-signed
// position reference. The mutation uses the production handler/risk/intent path.
// No real broker, credentials, market history or existing trader is accessible.
type cancelableLimitBrowserBroker struct {
	explicitLimitBroker
	canceled   map[string]bool
	cancelFill int
}

func (b *cancelableLimitBrowserBroker) CancelOrderContext(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.cancels++
	b.canceled[id] = true
	return nil
}

func (b *cancelableLimitBrowserBroker) OrderStateContext(ctx context.Context, id string) (*broker.OrderState, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	status := broker.StatusWorking
	if b.canceled[id] {
		status = statusCanceled
		if b.cancelFill > 0 {
			if b.cancelFill == 4 {
				status = statusFilled
			}
			fee := .1 * float64(b.cancelFill)
			return &broker.OrderState{Status: status, FilledShares: b.cancelFill, Price: 120, Commission: &fee}, nil
		}
	}
	return &broker.OrderState{Status: status, Commission: new(float64)}, nil
}

func TestManualExplicitLimitPortfolioBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_MANUAL_LIMIT_NODE"), os.Getenv("TRADERTIP_MANUAL_LIMIT_SCRIPT"), os.Getenv("TRADERTIP_MANUAL_LIMIT_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated manual-limit browser driver required")
	}
	cancelFill := 0
	if raw := os.Getenv("TRADERTIP_MANUAL_LIMIT_CANCEL_FILL"); raw != "" {
		var err error
		cancelFill, err = strconv.Atoi(raw)
		if err != nil || cancelFill < 0 || cancelFill > 4 {
			t.Fatal("invalid synthetic cancellation fill")
		}
	}
	f := newPositionFlowFixture(t)
	b := &cancelableLimitBrowserBroker{explicitLimitBroker: explicitLimitBroker{passive: true, fakeBroker: fakeBroker{balance: 19000}}, canceled: map[string]bool{}, cancelFill: cancelFill}
	e := f.d.eng
	e.br, e.pending, e.cfg.LivePrice = b, nil, true
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	f.d.br = &broker.Tinkoff{} // marker only; all account GETs below are explicit synthetic reads
	handler := f.d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/portfolio" {
			snapshot := broker.AccountSnapshot{AccountID: "synthetic-limit", RetrievedAt: time.Now(), Valuation: "broker_market", Equity: 20000,
				Cash: 19000, AvailableCash: 19000, Positions: []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}}
			refs := e.publishPositionReferences(snapshot, e.positionPublicationBasis(), time.Now())
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"positionReferences": refs, "retrievedAt": snapshot.RetrievedAt,
				"validUntil": snapshot.RetrievedAt.Add(broker.AccountSnapshotTTL), "valuation": snapshot.Valuation,
				"deposit": 20000, "freeCapital": 19000, "positions": []Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}, "live": true, "sandbox": true, "name": "SYNTHETIC LIMIT FIXTURE"})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/broker" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"account": "synthetic-limit", "launchAccount": "synthetic-limit", "name": "SYNTHETIC LIMIT FIXTURE", "balance": 20000})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && (r.URL.Path == "/api/positions/reduce" || r.URL.Path == "/api/orders/cancel")) {
			http.Error(w, "fixture method denied", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, driver, server.URL, output, strconv.Itoa(cancelFill))
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	if tooling := os.Getenv("TRADERTIP_MANUAL_LIMIT_TOOLS"); tooling != "" {
		cmd.Env = append(cmd.Env, "TRADERTIP_MANUAL_LIMIT_TOOLS="+tooling)
	}
	raw, err := cmd.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("manual-limit browser", err)
	}
	if len(b.sent) != 1 || b.sent[0].Price != 120 || b.sent[0].Shares != 4 || b.sent[0].IsBuy || b.cancels != 1 || e.ledger["SBER"].qty != 10-cancelFill {
		t.Fatal("browser intent changed price, size, direction, protection or position", b.sent)
	}
}
