package broker

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func referenceShare(figi, ticker string, lot int32) *pb.ShareResponse {
	return &pb.ShareResponse{Instrument: &pb.Share{Figi: figi, Ticker: ticker, ClassCode: "TQBR", Currency: "rub", Lot: lot, MinPriceIncrement: &pb.Quotation{Nano: 200_000_000}}}
}

func nativeReferenceBroker(t *testing.T) (*Tinkoff, *int) {
	t.Helper()
	b, calls := contextBroker(t, true)
	b.metadataMaxAge = DefaultInstrumentMetadataMaxAge
	b.pairs = map[string]Ref{"A": {Ticker: "A", Tinkoff: "A"}}
	b.reads.share = func(context.Context, *pb.InstrumentRequest) (*pb.ShareResponse, error) {
		return referenceShare("test", "A", 1), nil
	}
	return b, calls
}

func TestNativeReferenceExpiredLotRefreshesBeforeSubmission(t *testing.T) {
	b, calls := nativeReferenceBroker(t)
	b.figis["A"] = figiInfo{Figi: "test", Lot: 10, MinStep: .01, Currency: "rub", KnownAt: time.Now().Add(-48 * time.Hour)}
	if b.Lot("A") != 0 {
		t.Fatal("stale lot still available for sizing")
	}
	r := contextRequest()
	r.IsBuy, r.Shares, r.Limit = false, 9, 73.6
	var sent *investgo.PostOrderRequest
	b.submission.post = func(_ context.Context, req *investgo.PostOrderRequest) (*investgo.PostOrderResponse, error) {
		*calls++
		copy := *req
		sent = &copy
		return contextPosted(req), nil
	}
	o, err := b.SubmitOrderContext(context.Background(), r)
	if err != nil || *calls != 1 || sent == nil || sent.Quantity != 9 || sent.OrderId != r.RequestID || sent.InstrumentId != "test" || quotationToFloat(sent.Price) != 73.6 || o.Shares != 9 || b.Lot("A") != 1 {
		t.Fatalf("stale lot/tick changed durable shares/identity or blocked a valid reduction: sent=%+v order=%+v calls=%d err=%v", sent, o, *calls, err)
	}
	// A later reference conversion must not reinterpret the already acknowledged
	// order. Its nine lots were submitted with one share per lot.
	if err := b.retainReference("A", figiInfo{Figi: "test", Lot: 100, MinStep: .2, Currency: "rub", KnownAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	state := &pb.OrderState{OrderId: o.ID, Figi: "test", LotsRequested: 9, Direction: pb.OrderDirection_ORDER_DIRECTION_SELL,
		ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW, InitialSecurityPrice: &pb.MoneyValue{Currency: "rub", Units: 73, Nano: 600_000_000}}
	decoded, err := b.decodeOrderState(state, o.ID)
	if err != nil || decoded.Shares != 9 {
		t.Fatal("a later lot change reinterpreted an existing order", decoded, err)
	}
}

func TestNativeReferenceFreshCacheCannotSkipSubmissionRefresh(t *testing.T) {
	b, calls := nativeReferenceBroker(t)
	b.figis["A"] = figiInfo{Figi: "test", Lot: 10, MinStep: .01, Currency: "rub", KnownAt: time.Now()}
	reads := 0
	b.reads.share = func(context.Context, *pb.InstrumentRequest) (*pb.ShareResponse, error) {
		reads++
		return referenceShare("test", "A", 100), nil
	}
	r := contextRequest()
	r.Shares = 10
	if _, err := b.SubmitOrderContext(context.Background(), r); err == nil || reads != 1 || *calls != 0 || b.Lot("A") != 100 {
		t.Fatalf("a cached lot overrode current reference: reads=%d posts=%d err=%v", reads, *calls, err)
	}
	t.Run("changed-tick-cannot-amend-intent", func(t *testing.T) {
		b, calls := nativeReferenceBroker(t)
		b.figis["A"] = figiInfo{Figi: "test", Lot: 1, MinStep: .01, Currency: "rub", KnownAt: time.Now()}
		r := contextRequest()
		r.IsBuy, r.Limit = false, 73.59
		if _, err := b.SubmitOrderContext(context.Background(), r); err == nil || *calls != 0 {
			t.Fatal("new tick silently amended an already prepared limit", err, *calls)
		}
	})
}

func TestNativeReferenceFailureCannotFallBackOrSubmit(t *testing.T) {
	for _, scenario := range []string{"unavailable", "nil", "figi", "ticker", "class", "currency", "lot", "tick"} {
		t.Run(scenario, func(t *testing.T) {
			b, calls := nativeReferenceBroker(t)
			old := figiInfo{Figi: "test", Lot: 1, MinStep: .01, Currency: "rub", KnownAt: time.Now()}
			b.figis["A"] = old
			b.reads.share = func(context.Context, *pb.InstrumentRequest) (*pb.ShareResponse, error) {
				response := referenceShare("test", "A", 1)
				switch scenario {
				case "unavailable":
					return nil, errors.New("reference unavailable")
				case "nil":
					return nil, nil
				case "figi":
					response.Instrument.Figi = "other"
				case "ticker":
					response.Instrument.Ticker = "other"
				case "class":
					response.Instrument.ClassCode = "TQTF"
				case "currency":
					response.Instrument.Currency = "usd"
				case "lot":
					response.Instrument.Lot = 0
				case "tick":
					response.Instrument.MinPriceIncrement.Nano = -1
				}
				return response, nil
			}
			_, err := b.SubmitOrderContext(context.Background(), contextRequest())
			var unsent *UnsentSubmissionError
			if err == nil || !errors.As(err, &unsent) || *calls != 0 || b.uncertainOrder != "" || b.figis["A"] != old {
				t.Fatalf("failed reference became a mutation or fresh metadata: posts=%d err=%v", *calls, err)
			}
		})
	}
}

func TestNativeReferenceDiscoversHoldingsOutsideWatchlist(t *testing.T) {
	pf, ps, _ := snapshotFixture()
	b := &Tinkoff{accID: "selected", metadataMaxAge: DefaultInstrumentMetadataMaxAge,
		operations: &fakeAccountOperations{pf: pf, ps: ps}, pairs: map[string]Ref{"WATCH": {Ticker: "WATCH", Tinkoff: "WATCH"}}}
	reads := 0
	b.reads.share = func(ctx context.Context, r *pb.InstrumentRequest) (*pb.ShareResponse, error) {
		reads++
		if r.IdType != pb.InstrumentIdType_INSTRUMENT_ID_TYPE_FIGI || r.Id != "A" || r.ClassCode != nil {
			t.Fatalf("holding trusted an unverified ticker instead of FIGI: %+v", r)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("reference RPC is unbounded")
		}
		return referenceShare("A", "HOLD", 100), nil
	}
	for i := 0; i < 2; i++ {
		s, err := b.AccountSnapshotContext(context.Background())
		if err != nil || len(s.Positions) != 1 || s.Positions[0].Ticker != "HOLD" || s.Positions[0].Qty != 10 || s.Equity != 11000 {
			t.Fatalf("supported holding disappeared from exposure: %+v %v", s, err)
		}
	}
	if reads != 1 || len(b.pairs) != 1 || b.pairs["WATCH"].Ticker != "WATCH" || b.Lot("HOLD") != 100 {
		t.Fatal("discovery expanded strategies or repeated fresh reference RPCs", reads, b.pairs)
	}
}

func TestNativeReferenceConcurrentDiscoveryAndIdentityConflict(t *testing.T) {
	b := &Tinkoff{metadataMaxAge: DefaultInstrumentMetadataMaxAge}
	var calls atomic.Int32
	b.reads.share = func(context.Context, *pb.InstrumentRequest) (*pb.ShareResponse, error) {
		calls.Add(1)
		return referenceShare("held", "HOLD", 100), nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := b.ensureHoldingReference(context.Background(), "held"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 || b.Lot("HOLD") != 100 || len(b.pairs) != 0 {
		t.Fatal("concurrent discovery repeated RPCs, lost lot or changed universe", calls.Load())
	}
	b.reads.share = func(context.Context, *pb.InstrumentRequest) (*pb.ShareResponse, error) {
		return referenceShare("different-figi", "HOLD", 1), nil
	}
	if err := b.ensureHoldingReference(context.Background(), "different-figi"); err == nil || b.figis["HOLD"].Figi != "held" {
		t.Fatal("ticker collision silently changed instrument identity")
	}
	t.Run("lot-change-restart-needs-original-request", func(t *testing.T) {
		b, request, state := lookupFixture()
		b.metadataMaxAge = DefaultInstrumentMetadataMaxAge
		info := b.figis["A"]
		info.KnownAt, info.Lot = time.Now(), 1
		if err := b.retainReference("A", info); err != nil {
			t.Fatal(err)
		}
		path := t.TempDir() + "/reference.json"
		b.saveFigiCache(path)
		restored := &Tinkoff{sandbox: true, accID: b.accID, metadataMaxAge: DefaultInstrumentMetadataMaxAge}
		restored.loadFigiCache(path)
		if restored.figis["A"].PreviousLot != 10 {
			t.Fatal("restart forgot that the conversion changed")
		}
		if order, err := restored.decodeOrderState(state, state.OrderId); err == nil {
			t.Fatal("old partial fill silently divided by the new lot", order)
		}
		restored.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) { return state, nil }
		for _, shares := range []int{90, 50} {
			wrong := request
			wrong.Shares = shares
			if _, err := restored.LookupSubmission(context.Background(), wrong); err == nil || len(restored.orderReferences) != 0 {
				t.Fatal("mismatched quantity fabricated a unit conversion or cached bad evidence", shares, err)
			}
		}
		restored.uncertainOrder = request.RequestID
		observation, err := restored.LookupSubmission(context.Background(), request)
		if err != nil || observation.Order.Shares != 100 || observation.Order.FilledShares != 20 || observation.Order.FilledPrice != 101 || restored.uncertainOrder != request.RequestID {
			t.Fatal("exact original request did not recover units or incorrectly cleared uncertainty", observation, err)
		}
		order, err := restored.decodeOrderState(state, state.OrderId)
		if err != nil || order.Shares != 100 || order.FilledShares != 20 {
			t.Fatal("verified original order units were not preserved", order, err)
		}
	})
}

func TestNativeReferenceCancellationStopsActualRead(t *testing.T) {
	b, calls := nativeReferenceBroker(t)
	var finished atomic.Bool
	b.reads.share = func(ctx context.Context, _ *pb.InstrumentRequest) (*pb.ShareResponse, error) {
		<-ctx.Done()
		finished.Store(true)
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := b.SubmitOrderContext(ctx, contextRequest())
	if err == nil || *calls != 0 || !finished.Load() {
		t.Fatal("cancelled reference outlived its caller or reached PostOrder", err)
	}
	t.Run("known-cumulative-fill-survives-late-cancel", func(t *testing.T) {
		b := orderContractBroker()
		b.metadataMaxAge = DefaultInstrumentMetadataMaxAge
		for ticker, info := range b.figis {
			info.KnownAt, info.Currency, info.MinStep = time.Now(), "rub", .01
			b.figis[ticker] = info
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) {
			cancel()
			return orderContractState(), nil
		}
		b.reads.share = func(context.Context, *pb.InstrumentRequest) (*pb.ShareResponse, error) {
			t.Fatal("a fresh known fill requires no new reference RPC")
			return nil, nil
		}
		state, err := b.OrderStateContext(ctx, "order-1")
		if err != nil || state == nil || state.FilledShares != 20 || state.Price != 101 {
			t.Fatal("known native cumulative fill discarded after late cancellation", err)
		}
	})
}

func TestNativeReferenceLocksDoNotBlockOtherHoldings(t *testing.T) {
	b, _ := nativeReferenceBroker(t)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var calls atomic.Int32
	b.reads.share = func(ctx context.Context, r *pb.InstrumentRequest) (*pb.ShareResponse, error) {
		calls.Add(1)
		if r.Id == "A" {
			close(entered)
			select {
			case <-release:
				return referenceShare("test", "A", 1), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return referenceShare("held", "HOLD", 100), nil
	}
	go func() { _, err := b.instrumentInfoContext(context.Background(), "A", false, false); done <- err }()
	<-entered
	defer func() {
		close(release)
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := b.ensureHoldingReference(ctx, "held"); err != nil {
		t.Fatal("unrelated account reference blocked by background refresh", err)
	}
	waiter, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	if _, err := b.instrumentInfoContext(waiter, "A", false, false); !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 2 {
		t.Fatal("canceled same-instrument waiter reached another RPC", err, calls.Load())
	}
}

func TestNativeReferenceAgeAndConfigurationAreStrict(t *testing.T) {
	now := time.Now()
	info := figiInfo{Figi: "id", Lot: 1, MinStep: .01, Currency: "rub", KnownAt: now}
	if !referenceFresh(info, now, DefaultInstrumentMetadataMaxAge) || referenceFresh(info, now, 0) {
		t.Fatal("positive cache lifetime not enforced")
	}
	for _, at := range []time.Time{{}, now.Add(time.Second), now.Add(-DefaultInstrumentMetadataMaxAge)} {
		info.KnownAt = at
		if referenceFresh(info, now, DefaultInstrumentMetadataMaxAge) {
			t.Fatal("unknown, future or expired metadata accepted", at)
		}
	}
	if _, err := NewTinkoff(context.Background(), TinkoffConfig{Token: "synthetic-not-used", InstrumentMetadataMaxAge: -time.Second}); err == nil {
		t.Fatal("negative max age reached connection setup")
	}
}
