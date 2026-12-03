package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func positionReferenceForTest(t *testing.T, e *Engine, ticker string, at time.Time) string {
	t.Helper()
	basis := e.positionPublicationBasis()
	b := basis[ticker]
	s := validSnapshotBroker().snapshot
	s.RetrievedAt = at
	s.Positions = []broker.Position{{Ticker: ticker, Qty: b.Quantity, AvgPrice: b.Average}}
	// Simulate issuance at the source time, then exercise acceptance at real now.
	view := e.publishPositionReferences(s, basis, at)[ticker]
	if view.Reference == "" {
		t.Fatalf("fixture reference not published: %+v", view)
	}
	return view.Reference
}

func positionReferenceFill(t *testing.T, e *Engine, buy bool, qty int) {
	t.Helper()
	e.fillMu.Lock()
	e.applyFillSerial("A", buy, qty, 100, 0, "fixture execution", "", nil, time.Now(), false, "broker")
	e.fillMu.Unlock()
}

func TestPositionReferenceLongAndInheritedShort(t *testing.T) {
	for _, held := range []int{10, -10} {
		b := &fakeBroker{}
		e := manualReduceFixture(t, held, b)
		ref := positionReferenceForTest(t, e, "A", time.Now())
		side := "long"
		if held < 0 {
			side = "short"
		}
		if err := e.ReduceObservedPosition(context.Background(), "A", 4, side, ref); err != nil {
			t.Fatal(err)
		}
		want := 6
		if held < 0 {
			want = -6
		}
		if e.ledger["A"].qty != want || b.buys+b.sells != 1 || e.ShortEnabled() {
			t.Fatal("wrong bounded reduction", e.ledger["A"].qty)
		}
	}
}

func TestPositionReferenceInvalidRequestsPreserveProtection(t *testing.T) {
	for _, problem := range []string{"missing", "tampered", "expired", "future", "wrong ticker", "wrong side", "oversize", "partial", "scale in", "same quantity", "new life", "restored", "new signer"} {
		t.Run(problem, func(t *testing.T) {
			b := &urgentExitBroker{}
			e := manualReduceFixture(t, 10, b)
			at := time.Now()
			if problem == "expired" {
				at = at.Add(-16 * time.Second)
			}
			if problem == "future" {
				at = at.Add(500 * time.Millisecond)
			}
			ref := positionReferenceForTest(t, e, "A", at)
			ticker, side, qty := "A", "long", 4
			switch problem {
			case "missing":
				ref = ""
			case "tampered":
				ref += "x"
			case "wrong ticker":
				ticker = "B"
			case "wrong side":
				side = "short"
			case "oversize":
				qty = 11
			case "partial":
				positionReferenceFill(t, e, false, 1)
			case "scale in":
				positionReferenceFill(t, e, true, 1)
			case "same quantity":
				positionReferenceFill(t, e, false, 1)
				positionReferenceFill(t, e, true, 1)
			case "new life":
				positionReferenceFill(t, e, false, 10)
				positionReferenceFill(t, e, true, 10)
			case "restored":
				e.saveState()
				e.RestoreState()
			case "new signer":
				e.positionSigner = newPositionReferenceSigner()
			}
			addWorking(e, "protection", "A", false, 10, 110)
			held := e.ledger["A"].qty
			if err := e.ReduceObservedPosition(context.Background(), ticker, qty, side, ref); err == nil {
				t.Fatal("stale or malformed observation accepted")
			}
			if b.buys+b.sells+b.cancels != 0 || e.ledger["A"].qty != held || e.pending[len(e.pending)-1].Status != statusWorking {
				t.Fatal("rejected request changed position or protection")
			}
		})
	}
}

func TestPositionReferenceLateFillsKeepOriginalBound(t *testing.T) {
	for _, held := range []int{10, -10} {
		b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-old": {FilledShares: 3, Price: 100}}}
		e := manualReduceFixture(t, held, b)
		ref := positionReferenceForTest(t, e, "A", time.Now())
		side := "long"
		if held < 0 {
			side = "short"
		}
		addWorking(e, "old", "A", held < 0, 10, 100)
		if err := e.ReduceObservedPosition(context.Background(), "A", 5, side, ref); err != nil {
			t.Fatal(err)
		}
		if b.cancels != 1 || len(b.submitted) != 1 || b.submitted[0].Shares != 2 || b.submitted[0].IsBuy != (held < 0) {
			t.Fatal("late fill was duplicated or bound enlarged", b.submitted)
		}
	}
}

type positionReferenceCancelBroker struct {
	urgentExitBroker
	onCancel func()
}

func (b *positionReferenceCancelBroker) CancelOrder(id string) error {
	if b.onCancel != nil {
		f := b.onCancel
		b.onCancel = nil
		f()
	}
	return b.urgentExitBroker.CancelOrder(id)
}

func TestPositionReferenceNewLifeDuringCancellationStopsSubmission(t *testing.T) {
	b := &positionReferenceCancelBroker{}
	e := manualReduceFixture(t, 10, b)
	ref := positionReferenceForTest(t, e, "A", time.Now())
	addWorking(e, "old", "A", false, 10, 110)
	b.onCancel = func() { positionReferenceFill(t, e, false, 10); positionReferenceFill(t, e, true, 10) }
	if err := e.ReduceObservedPosition(context.Background(), "A", 10, "long", ref); err == nil {
		t.Fatal("new lifecycle consumed old request")
	}
	if b.buys+b.sells != 0 || e.ledger["A"].qty != 10 {
		t.Fatal("new position was reduced")
	}
}

func TestPositionReferenceConcurrentClicksSubmitOnce(t *testing.T) {
	b := &urgentExitBroker{}
	e := manualReduceFixture(t, -10, b)
	ref := positionReferenceForTest(t, e, "A", time.Now())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = e.ReduceObservedPosition(context.Background(), "A", 10, "short", ref) }()
	}
	wg.Wait()
	if b.buys != 1 || b.sells+b.cancels != 0 {
		t.Fatal("concurrent observation submitted twice")
	}
}

type positionReferenceSnapshotBroker struct {
	snapshotBroker
	onRead func()
}

func (b *positionReferenceSnapshotBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	s, err := b.snapshotBroker.AccountSnapshot()
	if b.onRead != nil {
		f := b.onRead
		b.onRead = nil
		f()
	}
	return s, err
}

func TestPositionReferencePortfolioRPCRejectsLocalABA(t *testing.T) {
	for _, change := range []bool{false, true} {
		b := &positionReferenceSnapshotBroker{snapshotBroker: *validSnapshotBroker()}
		b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
		e := manualReduceFixture(t, 10, b)
		if change {
			b.onRead = func() { positionReferenceFill(t, e, false, 10); positionReferenceFill(t, e, true, 10) }
		}
		d := &dashboard{eng: e, br: b}
		p, err := d.portfolioResponse()
		if err != nil {
			t.Fatal(err)
		}
		v := p.PositionReferences["A"]
		if (v.Reference != "") == change {
			t.Fatal("RPC crossed lifecycle boundary", v)
		}
		if !change && !v.ValidUntil.Equal(b.snapshot.RetrievedAt.Add(broker.AccountSnapshotTTL)) {
			t.Fatal("source expiry extended")
		}
		w := httptest.NewRecorder()
		d.apiPortfolioHandler(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
		var body portfolioResp
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.PositionReferences["A"].Reference == "" {
			t.Fatal("fresh subsequent portfolio did not recover")
		}
	}
}

func TestPositionReferencePublicationDoesNotAuthorizeUnknownState(t *testing.T) {
	for _, problem := range []string{"unknown", "mismatch", "uncertain", "bad signer", "stale"} {
		t.Run(problem, func(t *testing.T) {
			e := manualReduceFixture(t, 10, &fakeBroker{})
			basis := e.positionPublicationBasis()
			s := validSnapshotBroker().snapshot
			s.Positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
			switch problem {
			case "unknown":
				delete(basis, "A")
			case "mismatch":
				s.Positions[0].Qty = 9
			case "uncertain":
				e.uncertainTickers = map[string]bool{"A": true}
			case "bad signer":
				e.positionSigner = positionReferenceSigner{}
				basis = e.positionPublicationBasis()
			case "stale":
				s.RetrievedAt = time.Now().Add(-time.Minute)
			}
			if v := e.publishPositionReferences(s, basis, time.Now())["A"]; v.Reference != "" || v.Issue == "" {
				t.Fatal("unknown state published actionable reference", v)
			}
		})
	}
}

func TestPositionReferenceManualHTTPRequiresObservation(t *testing.T) {
	for _, buy := range []bool{false, true} {
		b := &fakeBroker{}
		held := 10
		if buy {
			held = -10
		}
		e := manualReduceFixture(t, held, b)
		if err := e.ManualObservedOrder(context.Background(), buy, "A", 4, 100, "fixture manual", ""); err == nil || b.buys+b.sells != 0 {
			t.Fatal("manual HTTP path bypassed observation")
		}
		ref := positionReferenceForTest(t, e, "A", time.Now())
		if err := e.ManualObservedOrder(context.Background(), buy, "A", 4, 100, "fixture manual", ref); err != nil {
			t.Fatal(err)
		}
		if b.buys+b.sells != 1 {
			t.Fatal("observed manual order not submitted")
		}
	}
}

func TestPositionReferenceProposalRevisionRejectsChangedTerms(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	e.propose(Action{Ticker: "A", Shares: 4, Price: 100, Reason: "first"})
	p := e.PendingOrders()[0]
	e.propose(Action{Ticker: "A", Shares: 5, Price: 101, Reason: "second"})
	newp := e.PendingOrders()[0]
	if newp.ID != p.ID || newp.Revision == p.Revision || len(p.Revision) != 64 {
		t.Fatal("proposal version did not change")
	}
	if err := e.Confirm(context.Background(), p.ID, p.Revision); err == nil || b.sells != 0 || e.PendingOrders()[0].Status != statusProposed {
		t.Fatal("old confirmation executed or canceled updated proposal")
	}
	if err := e.Confirm(context.Background(), newp.ID, newp.Revision); err != nil || b.sells != 1 {
		t.Fatal("current version not executable", err)
	}
}

func TestPositionReferenceProposalRestorationDoesNotRenewAuthority(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	e.propose(Action{Ticker: "A", Shares: 4, Price: 100})
	p := e.PendingOrders()[0]
	e.saveState()
	e.RestoreState()
	if err := e.Confirm(context.Background(), p.ID, p.Revision); err == nil || b.sells != 0 {
		t.Fatal("restored proposal acquired new authority")
	}
}

func TestPositionReferenceOrderHTTPProtocol(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	e.propose(Action{Ticker: "A", Shares: 4, Price: 100})
	p := e.PendingOrders()[0]
	d := &dashboard{eng: e, ctx: context.Background()}
	for _, tc := range []struct {
		method, body string
		code         int
	}{
		{http.MethodGet, `{"id":"` + p.ID + `","revision":"` + p.Revision + `"}`, 405},
		{http.MethodPost, `{"id":"` + p.ID + `"}`, 400},
		{http.MethodPost, `{"id":"` + p.ID + `","revision":"` + strings.Repeat("0", 64) + `"}`, 400},
		{http.MethodPost, `{"id":"` + p.ID + `","id":"` + p.ID + `","revision":"` + p.Revision + `"}`, 400},
		{http.MethodPost, `{"id":"` + p.ID + `","revision":"` + p.Revision + `","extra":true}`, 400},
	} {
		w := httptest.NewRecorder()
		d.handleOrderAction(w, httptest.NewRequest(tc.method, "/api/orders/confirm", strings.NewReader(tc.body)), false)
		if w.Code != tc.code || b.sells+b.cancels != 0 {
			t.Fatalf("HTTP protocol accepted stale request: %d %s", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	d.handleOrderAction(w, httptest.NewRequest(http.MethodPost, "/api/orders/confirm", strings.NewReader(`{"id":"`+p.ID+`","revision":"`+p.Revision+`"}`)), false)
	if w.Code != 200 || b.sells != 1 {
		t.Fatalf("valid HTTP confirmation failed: %d %s", w.Code, w.Body.String())
	}
}

func TestPositionReferenceStrictReductionBodies(t *testing.T) {
	for _, body := range []string{`{"ticker":"A","Ticker":"B","qty":1,"side":"long"}`, `{"ticker":"A","qty":1,"side":"long","extra":true}`, `{} {}`, strings.Repeat("x", 4097)} {
		var out struct {
			Ticker string `json:"ticker"`
			Qty    int    `json:"qty"`
			Side   string `json:"side"`
		}
		if err := decodePositionBody([]byte(body), &out); err == nil {
			t.Fatal("ambiguous action accepted")
		}
	}
}

type positionReferenceBlockingBroker struct {
	fakeBroker
	started, resume chan struct{}
}

func (b *positionReferenceBlockingBroker) Sell(ticker string, shares int, price float64) (*broker.Order, error) {
	close(b.started)
	<-b.resume
	return b.fakeBroker.Sell(ticker, shares, price)
}

func TestPositionReferenceProposalCannotChangeDuringConfirmation(t *testing.T) {
	b := &positionReferenceBlockingBroker{started: make(chan struct{}), resume: make(chan struct{})}
	e := manualReduceFixture(t, 10, b)
	e.propose(Action{Ticker: "A", Shares: 4, Price: 100, Reason: "shown"})
	p := e.PendingOrders()[0]
	confirmed := make(chan error, 1)
	go func() { confirmed <- e.Confirm(context.Background(), p.ID, p.Revision) }()
	select {
	case <-b.started:
	case <-time.After(5 * time.Second):
		t.Fatal("confirmation did not reach fake broker")
	}
	updated := make(chan struct{})
	go func() { e.propose(Action{Ticker: "A", Shares: 5, Price: 101, Reason: "new"}); close(updated) }()
	// Broker acceptance remains blocked while the next proposal attempts to publish.
	select {
	case <-updated:
		close(b.resume)
		<-confirmed
		t.Fatal("proposal changed during broker submission")
	case <-time.After(20 * time.Millisecond):
	}
	close(b.resume)
	if err := <-confirmed; err != nil {
		t.Fatal(err)
	}
	<-updated
	orders := e.Orders()
	if len(orders) != 2 || orders[0].Shares != 4 || orders[0].Reason != "shown" || orders[0].Status != statusFilled || orders[1].ID == p.ID || orders[1].Shares != 5 {
		t.Fatal("confirmation no longer matches the shown terms", orders)
	}
}
