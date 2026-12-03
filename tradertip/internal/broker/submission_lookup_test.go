package broker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type recordingLookupConn struct {
	method   string
	request  *pb.GetOrderStateRequest
	response *pb.OrderState
	err      error
	calls    int
}

func (c *recordingLookupConn) Invoke(ctx context.Context, method string, args, reply any, _ ...grpc.CallOption) error {
	c.calls++
	c.method = method
	c.request = proto.Clone(args.(*pb.GetOrderStateRequest)).(*pb.GetOrderStateRequest)
	if c.err != nil {
		return c.err
	}
	if c.response != nil {
		proto.Merge(reply.(*pb.OrderState), c.response)
	}
	return ctx.Err()
}
func (*recordingLookupConn) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, fmt.Errorf("unexpected streaming call")
}

func lookupFixture() (*Tinkoff, OrderRequest, *pb.OrderState) {
	b := orderContractBroker()
	info := b.figis["A"]
	info.MinStep = .01 // limit reconstruction requires a known price grid
	b.figis["A"] = info
	r := OrderRequest{RequestID: uuid.NewString(), Ticker: "A", IsBuy: true, Shares: 100, Limit: 102}
	s := orderContractState()
	s.OrderRequestId = r.RequestID
	return b, r, s
}

func TestSubmissionLookupUsesClientIDAndCorrectEnvironment(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		b, r, s := lookupFixture()
		conn := &recordingLookupConn{response: s}
		b.sandbox = sandbox
		b.lookupOrderState = newOrderStateLookup(conn, sandbox)
		b.uncertainOrder = r.RequestID
		o, err := b.LookupSubmission(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		want := pb.OrdersService_GetOrderState_FullMethodName
		if sandbox {
			want = pb.SandboxService_GetSandboxOrderState_FullMethodName
		}
		if conn.calls != 1 || conn.method != want || conn.request.OrderId != r.RequestID || conn.request.AccountId != "selected" || conn.request.GetOrderIdType() != pb.OrderIdType_ORDER_ID_TYPE_REQUEST || conn.request.PriceType != pb.PriceType_PRICE_TYPE_CURRENCY {
			t.Fatalf("wrong lookup route or ID: %s %+v", conn.method, conn.request)
		}
		if o.Order.ID != "order-1" || o.RequestID != r.RequestID || o.Order.FilledShares != 20 || o.Order.FilledPrice != 101 || b.uncertainOrder != r.RequestID {
			t.Fatalf("identity/fill/hold changed: %+v", o)
		}
	}
}

func TestSubmissionLookupRejectsMismatchedOrMalformedEvidence(t *testing.T) {
	for _, kind := range []string{"nil", "missing client ID", "other client ID", "other instrument", "other side", "other quantity", "other order type", "amended price", "bad fee", "bad fills"} {
		t.Run(kind, func(t *testing.T) {
			b, r, s := lookupFixture()
			switch kind {
			case "nil":
				s = nil
			case "missing client ID":
				s.OrderRequestId = ""
			case "other client ID":
				s.OrderRequestId = uuid.NewString()
			case "other instrument":
				s.Figi = "figi-B"
				b.byFigi["figi-B"] = "B"
				b.figis["B"] = figiInfo{Figi: "figi-B", Lot: 10}
			case "other side":
				s.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL
			case "other quantity":
				s.LotsRequested = 9
			case "other order type":
				s.OrderType = pb.OrderType_ORDER_TYPE_MARKET
			case "amended price":
				s.InitialSecurityPrice = rub(110)
			case "bad fee":
				s.ExecutedCommission = rub(-1)
			case "bad fills":
				s.LotsExecuted = 11
			}
			b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) { return s, nil }
			if o, err := b.LookupSubmission(context.Background(), r); err == nil || o.Order.ID != "" {
				t.Fatalf("bad evidence returned: %+v %v", o, err)
			}
		})
	}
}

func TestSubmissionLookupNotFoundIsNeverPermissionToRetry(t *testing.T) {
	b, r, _ := lookupFixture()
	conn := &recordingLookupConn{err: status.Error(codes.NotFound, "outside retention")}
	b.lookupOrderState = newOrderStateLookup(conn, true)
	b.uncertainOrder = r.RequestID
	if o, err := b.LookupSubmission(context.Background(), r); !errors.Is(err, ErrSubmissionNotLocated) || o.Order.ID != "" {
		t.Fatalf("absence became evidence: %+v %v", o, err)
	}
	if conn.calls != 1 || b.uncertainOrder != r.RequestID {
		t.Fatal("lookup retried as an exchange ID or cleared uncertainty")
	}
}

func TestSubmissionLookupPreservesMarketAndTickRoundedLimits(t *testing.T) {
	for _, market := range []bool{false, true} {
		b, r, s := lookupFixture()
		b.figis["A"] = figiInfo{Figi: "figi-A", Lot: 10, MinStep: .01, Currency: "rub"}
		if market {
			r.Limit = 0
			s.OrderType = pb.OrderType_ORDER_TYPE_MARKET
			s.InitialSecurityPrice = nil
		} else {
			r.Limit = 102.014
			s.InitialSecurityPrice = &pb.MoneyValue{Currency: "rub", Units: 102, Nano: 10000000}
		}
		b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) { return s, nil }
		o, err := b.LookupSubmission(context.Background(), r)
		if err != nil || o.Order.FilledShares != 20 || o.Order.FilledPrice != 101 {
			t.Fatalf("valid price/type rejected: %+v %v", o, err)
		}
	}
}

func TestSubmissionLookupRespectsCancellationAndDisconnection(t *testing.T) {
	b, r, _ := lookupFixture()
	if _, err := b.LookupSubmission(context.Background(), r); err == nil {
		t.Fatal("disconnected lookup succeeded")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	b.lookupOrderState = func(ctx context.Context, _ *pb.GetOrderStateRequest) (*pb.OrderState, error) {
		calls++
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if _, err := b.LookupSubmission(ctx, r); !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("canceled lookup started: %v", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := b.LookupSubmission(ctx, r); !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
		t.Fatalf("deadline not propagated: %v", err)
	}
}

func TestSubmissionObservationRejectsStaleOrInvalidFacts(t *testing.T) {
	for _, kind := range []string{"stale", "future", "undated", "no account", "wrong ID", "negative fill", "missing fill price", "bad status", "NaN fee"} {
		t.Run(kind, func(t *testing.T) {
			_, r, _ := lookupFixture()
			o := SubmissionObservation{RequestID: r.RequestID, AccountID: "selected", RetrievedAt: time.Now(), Order: Order{ID: "exchange", Ticker: "A", IsBuy: true, Shares: 100, FilledShares: 20, Price: 100, FilledPrice: 99, Status: StatusPartial}}
			switch kind {
			case "stale":
				o.RetrievedAt = time.Now().Add(-time.Minute)
			case "future":
				o.RetrievedAt = time.Now().Add(time.Minute)
			case "undated":
				o.RetrievedAt = time.Time{}
			case "no account":
				o.AccountID = ""
			case "wrong ID":
				o.RequestID = uuid.NewString()
			case "negative fill":
				o.Order.FilledShares = -1
			case "missing fill price":
				o.Order.FilledPrice = 0
			case "bad status":
				o.Order.Status = "unknown"
			case "NaN fee":
				v := math.NaN()
				o.Order.Commission = &v
			}
			if err := o.Validate(r, time.Now()); err == nil {
				t.Fatal("invalid evidence validated")
			}
		})
	}
}
