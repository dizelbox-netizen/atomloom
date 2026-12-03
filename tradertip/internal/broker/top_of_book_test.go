package broker

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestSandboxBookRetainsOriginalEmptyResponseAndUsesOnlySandbox(t *testing.T) {
	bookCalls := 0
	tk := &Tinkoff{sandbox: true, accID: "fixture",
		figis: map[string]figiInfo{"FESH": {Figi: "A", Lot: 10, MinStep: .01}}}
	tk.reads.book = func(_ context.Context, q *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
		bookCalls++
		if q.GetInstrumentId() != "A" || q.Depth != 1 {
			t.Fatalf("wrong instrument or depth: %v", q)
		}
		return &pb.GetOrderBookResponse{Figi: "A", InstrumentUid: "native-uid", Depth: 1}, nil
	}
	start := time.Now()
	book, err := tk.SandboxBookContext(context.Background(), "FESH")
	if err != nil || bookCalls != 1 || book.Ticker != "FESH" || book.Lot != 10 || book.TickNanoRub != 10_000_000 {
		t.Fatalf("missing original book evidence: %+v, %v", book, err)
	}
	var req pb.GetOrderBookRequest
	var resp pb.GetOrderBookResponse
	doc := book.Document
	if doc.Kind != OrderBookEvidenceMethod || doc.RequestedAt.Before(start) || doc.ReceivedAt.Before(doc.RequestedAt) ||
		protojson.Unmarshal(doc.Request, &req) != nil || protojson.Unmarshal(doc.Response, &resp) != nil ||
		req.GetInstrumentId() != "A" || resp.Figi != "A" || resp.InstrumentUid != "native-uid" || len(resp.Asks) != 0 {
		t.Fatalf("empty native response or its clocks were lost: %+v", doc)
	}
	tk.sandbox = false
	if _, err := tk.SandboxBookContext(context.Background(), "FESH"); err == nil || bookCalls != 1 {
		t.Fatal("Sandbox observation reached a real broker", err, bookCalls)
	}
}

func TestNativeQuoteTopOfBook(t *testing.T) {
	cases := []struct {
		name, reason string
		update       func(*pb.GetOrderBookResponse)
		wantNoQuote  bool
	}{
		{name: "valid"},
		{name: "no size", reason: "order_book_size_unavailable", update: func(b *pb.GetOrderBookResponse) { b.Asks[0].Quantity = 0 }},
		{name: "size overflow", reason: "order_book_size_overflow", update: func(b *pb.GetOrderBookResponse) { b.Bids[0].Quantity = 1 << 62 }},
		{name: "wrong depth", reason: "order_book_depth_invalid", update: func(b *pb.GetOrderBookResponse) { b.Depth = 2 }},
		{name: "stale", reason: "order_book_stale", update: func(b *pb.GetOrderBookResponse) { b.OrderbookTs = timestamppb.New(time.Now().Add(-time.Minute)) }},
		{name: "exchange clock after receipt", reason: "order_book_exchange_clock_invalid", update: func(b *pb.GetOrderBookResponse) { b.OrderbookTs = timestamppb.New(time.Now().Add(time.Minute)) }},
		{name: "wrong FIGI", wantNoQuote: true, update: func(b *pb.GetOrderBookResponse) { b.Figi = "OTHER" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := make(chan *pb.GetOrderBookRequest, 2)
			tk := readLifetimeBroker(t, true, func(_ context.Context, _ string, request proto.Message) (proto.Message, error) {
				calls <- request.(*pb.GetOrderBookRequest)
				b := &pb.GetOrderBookResponse{Figi: "A", InstrumentUid: "test-uid", Depth: 1, OrderbookTs: timestamppb.Now(),
					Bids: []*pb.Order{{Price: &pb.Quotation{Units: 100}, Quantity: 7}},
					Asks: []*pb.Order{{Price: &pb.Quotation{Units: 101}, Quantity: 3}}}
				if tc.update != nil {
					tc.update(b)
				}
				return b, nil
			})
			started := time.Now()
			q, err := ReadQuote(context.Background(), tk, "SBER")
			if len(calls) != 1 {
				t.Fatalf("quote used %d book RPCs, want one", len(calls))
			}
			if request := <-calls; request.GetInstrumentId() != "A" || request.GetDepth() != 1 {
				t.Fatalf("unexpected book request: %v", request)
			}
			if tc.wantNoQuote {
				if !errors.Is(err, ErrNoLiveQuote) || q.Book != nil {
					t.Fatalf("foreign response produced book evidence: %+v, %v", q, err)
				}
				return
			}
			checked := time.Now()
			if err != nil || q.Book == nil || !q.Book.MatchReceipt("SBER", started, checked) || q.Book.LotSize != 10 ||
				q.Book.FIGI != "A" || q.Book.InstrumentUID != "test-uid" || q.Bid != 100 || q.Ask != 101 {
				t.Fatalf("original quote or its reference and clocks were lost: %+v, %v", q, err)
			}
			if issue := q.TopOfBookIssue("SBER", checked); issue != tc.reason {
				t.Fatalf("book issue = %q, want %q", issue, tc.reason)
			}
			if tc.reason == "" && (q.Book.BidLots != 7 || q.Book.AskLots != 3 || q.TopOfBookIssue("SBER", started) != "order_book_receipt_outside_boundary") {
				t.Fatalf("unexpected amounts or retroactively usable receipt: %+v", q.Book)
			}
		})
	}
}

func TestNativeQuoteTopOfBookDropsLateResponse(t *testing.T) {
	b := &Tinkoff{figis: map[string]figiInfo{"SBER": {Figi: "A", Lot: 10}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.reads.book = func(context.Context, *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
		cancel()
		return &pb.GetOrderBookResponse{Figi: "A", Depth: 1, OrderbookTs: timestamppb.Now(),
			Bids: []*pb.Order{{Price: &pb.Quotation{Units: 100}, Quantity: 7}},
			Asks: []*pb.Order{{Price: &pb.Quotation{Units: 101}, Quantity: 3}}}, nil
	}
	q, err := ReadQuote(ctx, b, "SBER")
	if !errors.Is(err, context.Canceled) || q.Book != nil || !q.At.IsZero() {
		t.Fatalf("late response escaped cancellation: %+v, %v", q, err)
	}
}
