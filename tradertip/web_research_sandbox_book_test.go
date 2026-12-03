package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type researchBookFixture struct {
	statusBroker
	calls int
	err   error
}

func (b *researchBookFixture) SandboxBookContext(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
	b.calls++
	if ticker != "FESH" {
		return broker.SandboxBookRead{}, errors.New("fixture received an unexpected instrument")
	}
	if _, ok := ctx.Deadline(); !ok {
		return broker.SandboxBookRead{}, errors.New("fixture received no deadline")
	}
	at := time.Now().UTC()
	return broker.SandboxBookRead{Ticker: ticker, Lot: 1, TickNanoRub: 10000000, Document: broker.EvidenceDocument{
		Kind: broker.OrderBookEvidenceMethod, RequestedAt: at, ReceivedAt: at,
		Request:  json.RawMessage(`{"instrumentId":"A","depth":1}`),
		Response: json.RawMessage(`{"figi":"A","depth":1}`),
	}}, b.err
}

func TestResearchSandboxBookScopeAndResponse(t *testing.T) {
	b := &researchBookFixture{}
	d := &dashboard{eng: &Engine{}, br: b, stocks: []Stock{{Ticker: "FESH"}}}
	probe := func(method, suffix, peer string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/research/sandbox-book"+suffix, nil)
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		if method == http.MethodGet {
			d.handler().ServeHTTP(w, r)
		} else {
			d.apiResearchSandboxBookHandler(w, r)
		}
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
		}
		return w
	}
	const loopback = "127.0.0.1:34567"
	probe(http.MethodPost, "?ticker=FESH", loopback, http.StatusMethodNotAllowed)
	probe(http.MethodGet, "?ticker=FESH", "192.0.2.1:45678", http.StatusForbidden)
	probe(http.MethodGet, "?ticker=OUTSIDE", loopback, http.StatusBadRequest)
	probe(http.MethodGet, "?ticker=FESH&ticker=FESH", loopback, http.StatusBadRequest)
	b.live = true
	probe(http.MethodGet, "?ticker=FESH", loopback, http.StatusServiceUnavailable)
	b.live = false
	d.sandboxBookReadMu.Lock()
	probe(http.MethodGet, "?ticker=FESH", loopback, http.StatusTooManyRequests)
	d.sandboxBookReadMu.Unlock()
	if b.calls != 0 {
		t.Fatal("invalid inputs reached a broker")
	}
	w := probe(http.MethodGet, "?ticker=FESH", loopback, http.StatusOK)
	var output struct {
		Schema                        string
		ReadOnly, ExecutionAuthorized bool
		Book                          broker.SandboxBookRead
	}
	if err := json.Unmarshal(w.Body.Bytes(), &output); err != nil || b.calls != 1 || !output.ReadOnly ||
		output.ExecutionAuthorized || output.Schema != "sandbox-book-observation-v1" || output.Book.Ticker != "FESH" ||
		string(output.Book.Document.Response) != `{"figi":"A","depth":1}` {
		t.Fatalf("invalid research response: %s, %v", w.Body.String(), err)
	}
	b.err = errors.New("private fixture error")
	w = probe(http.MethodGet, "?ticker=FESH", loopback, http.StatusServiceUnavailable)
	if strings.Contains(w.Body.String(), b.err.Error()) {
		t.Fatal("broker error escaped the read boundary")
	}
}
