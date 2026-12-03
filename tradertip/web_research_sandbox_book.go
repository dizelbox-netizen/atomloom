package main

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"time"

	"tradertip/internal/broker"
)

const sandboxBookReadTimeout = 4 * time.Second

type researchSandboxBookReader interface {
	SandboxBookContext(context.Context, string) (broker.SandboxBookRead, error)
}

func (d *dashboard) apiResearchSandboxBookHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !peer.Addr().Unmap().IsLoopback() {
		http.Error(w, "local connection required", http.StatusForbidden)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	tickers := query["ticker"]
	if err != nil || len(query) != 1 || len(tickers) != 1 ||
		!slices.ContainsFunc(d.tradingStocks(), func(stock Stock) bool { return stock.Ticker == tickers[0] }) {
		http.Error(w, "ticker from the working list required", http.StatusBadRequest)
		return
	}
	reader, ok := d.br.(researchSandboxBookReader)
	if d.eng == nil || !ok || executionEnvironment(d.br) != "SANDBOX" {
		http.Error(w, "Sandbox order book unavailable", http.StatusServiceUnavailable)
		return
	}
	if !d.sandboxBookReadMu.TryLock() {
		http.Error(w, "Sandbox order book read already in progress", http.StatusTooManyRequests)
		return
	}
	defer d.sandboxBookReadMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), sandboxBookReadTimeout)
	defer cancel()
	book, err := reader.SandboxBookContext(ctx, tickers[0])
	if err != nil || ctx.Err() != nil || book.Ticker != tickers[0] {
		http.Error(w, "Sandbox order book read failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, struct {
		Schema              string                 `json:"schema"`
		ReadOnly            bool                   `json:"readOnly"`
		ExecutionAuthorized bool                   `json:"executionAuthorized"`
		Book                broker.SandboxBookRead `json:"book"`
	}{"sandbox-book-observation-v1", true, false, book})
}
