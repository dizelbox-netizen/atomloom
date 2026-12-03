package broker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"github.com/russianinvestments/invest-api-go-sdk/retry"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"tradertip/internal/datacenter"
)

func contextRequest() OrderRequest {
	return OrderRequest{RequestID: "d949c2c6-b181-4775-a7a0-d2c734c895c0", Ticker: "A", IsBuy: true, Shares: 1, Limit: 100}
}
func contextPosted(r *investgo.PostOrderRequest) *investgo.PostOrderResponse {
	return &investgo.PostOrderResponse{PostOrderResponse: &pb.PostOrderResponse{OrderId: "exchange", OrderRequestId: r.OrderId, Figi: r.InstrumentId, Direction: r.Direction, LotsRequested: r.Quantity, ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW}}
}

func contextBroker(t *testing.T, sandbox bool) (*Tinkoff, *int) {
	t.Helper()
	calls := new(int)
	b := &Tinkoff{sandbox: sandbox, accID: "fixture", liveAuthorized: !sandbox, liveCapitalLimit: 10000,
		figis: map[string]figiInfo{"A": {Figi: "test", Lot: 1, MinStep: .01, Currency: "rub"}}, byFigi: map[string]string{"test": "A"}}
	b.lookupTradingStatus = func(context.Context, *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
		return normalTradingStatus(), nil
	}
	b.submission = submissionAccess{
		portfolio: func(context.Context, *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
			return &pb.PortfolioResponse{AccountId: "fixture", TotalAmountPortfolio: rub(10000)}, nil
		},
		positions: func(context.Context, *pb.PositionsRequest) (*pb.PositionsResponse, error) {
			return &pb.PositionsResponse{Money: []*pb.MoneyValue{rub(10000)}}, nil
		},
		orders: func(context.Context, *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
			return &pb.GetOrdersResponse{}, nil
		},
		book: func(context.Context, *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
			return &pb.GetOrderBookResponse{Figi: "test", OrderbookTs: timestamppb.Now(), Bids: []*pb.Order{{Price: &pb.Quotation{Units: 100}}}, Asks: []*pb.Order{{Price: &pb.Quotation{Units: 100, Nano: 100000000}}}}, nil
		},
		post: func(ctx context.Context, r *investgo.PostOrderRequest) (*investgo.PostOrderResponse, error) {
			*calls++
			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("unbounded mutation context")
			}
			return contextPosted(r), nil
		},
	}
	return b, calls
}

func TestSubmissionContextCancellationBeforeEffect(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		for _, phase := range []string{"cancelled", "mutex", "limiter", "status", "after-status", "post-limiter"} {
			t.Run(fmt.Sprintf("sandbox=%v/%s", sandbox, phase), func(t *testing.T) {
				b, calls := contextBroker(t, sandbox)
				ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
				defer cancel()
				if phase == "cancelled" {
					cancel()
				}
				if phase == "mutex" {
					b.tradeMu.Lock()
					defer b.tradeMu.Unlock()
				}
				if phase == "limiter" {
					b.limiter = datacenter.NewRateLimiter(1)
					if err := b.limiter.Wait(context.Background()); err != nil {
						t.Fatal(err)
					}
				}
				if phase == "status" {
					b.lookupTradingStatus = func(ctx context.Context, _ *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
						<-ctx.Done()
						return nil, ctx.Err()
					}
				}
				if phase == "after-status" {
					b.lookupTradingStatus = func(context.Context, *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
						cancel()
						return normalTradingStatus(), nil
					}
				}
				if phase == "post-limiter" {
					b.lookupTradingStatus = func(context.Context, *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
						b.limiter = datacenter.NewRateLimiter(1)
						_ = b.limiter.Wait(context.Background())
						return normalTradingStatus(), nil
					}
				}
				started := time.Now()
				_, err := b.SubmitOrderContext(ctx, contextRequest())
				if time.Since(started) > 2*time.Second {
					t.Fatal("adapter cancellation ignored the parent deadline")
				}
				var unknown *UncertainExecutionError
				var unsent *UnsentSubmissionError
				if *calls != 0 || b.uncertainOrder != "" || errors.As(err, &unknown) || !errors.As(err, &unsent) {
					t.Fatalf("unsent operation misclassified: phase=%s calls=%d err=%v", phase, *calls, err)
				}
				if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("cancellation identity lost: %v", err)
				}
			})
		}
	}
}

func TestSubmissionContextUnknownAfterRPCStartsRetainsIdentity(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		b, calls := contextBroker(t, sandbox)
		b.submission.post = func(ctx context.Context, _ *investgo.PostOrderRequest) (*investgo.PostOrderResponse, error) {
			*calls++
			<-ctx.Done()
			return nil, status.Error(codes.DeadlineExceeded, "synthetic uncertain transport")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_, err := b.SubmitOrderContext(ctx, contextRequest())
		cancel()
		var unknown *UncertainExecutionError
		if !errors.As(err, &unknown) || unknown.RequestID != contextRequest().RequestID || *calls != 1 {
			t.Fatalf("unknown effect lost: %v", err)
		}
		_, err = b.SubmitOrderContext(context.Background(), contextRequest())
		if !errors.As(err, &unknown) || *calls != 1 {
			t.Fatal("uncertain request was sent again")
		}
	}
}

func TestSubmissionContextKnownRepliesSurviveLateCancellation(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		b, calls := contextBroker(t, sandbox)
		ctx, cancel := context.WithCancel(context.Background())
		b.submission.post = func(_ context.Context, r *investgo.PostOrderRequest) (*investgo.PostOrderResponse, error) {
			*calls++
			cancel()
			return contextPosted(r), nil
		}
		order, err := b.SubmitOrderContext(ctx, contextRequest())
		cancel()
		if err != nil || order == nil || order.ID != "exchange" || *calls != 1 || b.uncertainOrder != "" {
			t.Fatalf("known broker reply discarded: %v %+v", err, order)
		}
	}
}

func TestSubmissionContextDefiniteRejectionIsNotUncertainty(t *testing.T) {
	b, calls := contextBroker(t, true)
	b.submission.post = func(context.Context, *investgo.PostOrderRequest) (*investgo.PostOrderResponse, error) {
		*calls++
		return nil, status.Error(codes.InvalidArgument, "synthetic rejected lot")
	}
	_, err := b.SubmitOrderContext(context.Background(), contextRequest())
	var unknown *UncertainExecutionError
	if err == nil || errors.As(err, &unknown) || *calls != 1 || b.uncertainOrder != "" {
		t.Fatal("known rejection treated as unknown")
	}
}

func TestSubmissionContextRevalidatesQuoteAfterTradingStatus(t *testing.T) {
	b, calls := contextBroker(t, false)
	deadline := time.Now().Add(2 * time.Second)
	b.submission.book = func(context.Context, *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
		return &pb.GetOrderBookResponse{Figi: "test", OrderbookTs: timestamppb.New(deadline.Add(-EntryQuoteTTL)), Bids: []*pb.Order{{Price: &pb.Quotation{Units: 100}}}, Asks: []*pb.Order{{Price: &pb.Quotation{Units: 100}}}}, nil
	}
	visited := false
	b.lookupTradingStatus = func(ctx context.Context, _ *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
		visited = true
		timer := time.NewTimer(time.Until(deadline.Add(5 * time.Millisecond)))
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return normalTradingStatus(), nil
	}
	_, err := b.SubmitOrderContext(context.Background(), contextRequest())
	if err == nil || !visited || *calls != 0 || b.uncertainOrder != "" {
		t.Fatalf("expired pretrade quote reached RPC: %v", err)
	}
}

func TestSubmissionContextReductionIgnoresCashOutage(t *testing.T) {
	b, calls := contextBroker(t, false)
	cash := 0
	b.submission.portfolio = func(context.Context, *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
		return &pb.PortfolioResponse{AccountId: "fixture", TotalAmountPortfolio: rub(10000), Positions: []*pb.PortfolioPosition{{Figi: "test", InstrumentType: "share", Quantity: &pb.Quotation{Units: 5}, AveragePositionPrice: rub(100)}}}, nil
	}
	b.submission.positions = func(context.Context, *pb.PositionsRequest) (*pb.PositionsResponse, error) {
		cash++
		return nil, errors.New("synthetic cash unavailable")
	}
	r := contextRequest()
	r.IsBuy = false
	order, err := b.SubmitOrderContext(context.Background(), r)
	if err != nil || order == nil || *calls != 1 || cash != 0 {
		t.Fatalf("verified reduction needs cash: %v", err)
	}
}

type retrySubmissionConn struct {
	calls   int
	method  string
	request *pb.PostOrderRequest
	err     error
}

func (c *retrySubmissionConn) Invoke(ctx context.Context, method string, request, reply interface{}, opts ...grpc.CallOption) error {
	interceptor := retry.UnaryClientInterceptor(retry.WithMax(3), retry.WithCodes(codes.Unavailable, codes.Internal, codes.Canceled), retry.WithBackoff(func(context.Context, uint) time.Duration { return 0 }))
	return interceptor(ctx, method, request, reply, nil, func(_ context.Context, m string, r, out interface{}, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		c.calls++
		c.method = m
		c.request = proto.Clone(r.(*pb.PostOrderRequest)).(*pb.PostOrderRequest)
		if c.err != nil {
			return c.err
		}
		proto.Merge(out.(proto.Message), &pb.PostOrderResponse{OrderId: "synthetic"})
		return nil
	}, opts...)
}
func (*retrySubmissionConn) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, fmt.Errorf("streams unavailable in fixture")
}

func TestSubmissionContextGeneratedMutationDisablesSDKRetriesAndPreservesPayload(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		conn := &retrySubmissionConn{err: status.Error(codes.Unavailable, "synthetic uncertain acceptance")}
		access := newSubmissionAccess(conn, sandbox)
		r := &investgo.PostOrderRequest{OrderId: contextRequest().RequestID, AccountId: "fixture", InstrumentId: "test", Quantity: 2, Direction: pb.OrderDirection_ORDER_DIRECTION_BUY, OrderType: pb.OrderType_ORDER_TYPE_LIMIT, Price: &pb.Quotation{Units: 100}, TimeInForce: pb.TimeInForceType_TIME_IN_FORCE_DAY, PriceType: pb.PriceType_PRICE_TYPE_CURRENCY}
		_, err := access.post(context.Background(), r)
		if status.Code(err) != codes.Unavailable || conn.calls != 1 {
			t.Fatalf("SDK retried mutation: calls=%d error=%v", conn.calls, err)
		}
		want := &pb.PostOrderRequest{OrderId: r.OrderId, AccountId: r.AccountId, InstrumentId: r.InstrumentId, Quantity: r.Quantity, Direction: r.Direction, OrderType: r.OrderType, Price: r.Price}
		if !sandbox {
			want.TimeInForce = r.TimeInForce
			want.PriceType = r.PriceType
		}
		if !proto.Equal(conn.request, want) || strings.Contains(conn.method, "Sandbox") != sandbox {
			t.Fatal("SDK method/payload differs from registered conversion")
		}
	}
}

type deadlineRPCServer struct {
	pb.UnimplementedSandboxServiceServer
	calls            atomic.Int32
	block            bool
	finished         chan struct{}
	expectedDeadline atomic.Int64
}

func (s *deadlineRPCServer) PostSandboxOrder(ctx context.Context, _ *pb.PostOrderRequest) (*pb.PostOrderResponse, error) {
	s.calls.Add(1)
	if !s.block {
		return nil, status.Error(codes.Unavailable, "synthetic uncertain acceptance")
	}
	deadline, ok := ctx.Deadline()
	if !ok || deadline.After(time.Unix(0, s.expectedDeadline.Load()).Add(20*time.Millisecond)) {
		return nil, status.Error(codes.FailedPrecondition, "operation deadline was lost")
	}
	<-ctx.Done()
	close(s.finished)
	return nil, status.Error(codes.DeadlineExceeded, "synthetic deadline")
}

func TestSubmissionContextInMemoryTransportPropagatesDeadlineAndDisablesRetry(t *testing.T) {
	for _, block := range []bool{false, true} {
		t.Run(fmt.Sprintf("deadline=%v", block), func(t *testing.T) {
			listener := bufconn.Listen(1 << 20)
			defer listener.Close()
			service := &deadlineRPCServer{block: block, finished: make(chan struct{})}
			server := grpc.NewServer()
			pb.RegisterSandboxServiceServer(server, service)
			go func() { _ = server.Serve(listener) }()
			defer server.Stop()
			interceptor := retry.UnaryClientInterceptor(retry.WithMax(3), retry.WithCodes(codes.Unavailable, codes.Internal, codes.Canceled), retry.WithBackoff(func(context.Context, uint) time.Duration { return 0 }))
			connect, cancelConnect := context.WithTimeout(context.Background(), time.Second)
			defer cancelConnect()
			conn, err := grpc.DialContext(connect, "passthrough:///in-memory", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(interceptor), grpc.WithBlock())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			access := newSubmissionAccess(conn, true)
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			deadline, _ := ctx.Deadline()
			service.expectedDeadline.Store(deadline.UnixNano())
			_, err = access.post(ctx, &investgo.PostOrderRequest{AccountId: "fixture", InstrumentId: "test", OrderId: contextRequest().RequestID, Quantity: 1, Direction: pb.OrderDirection_ORDER_DIRECTION_BUY, OrderType: pb.OrderType_ORDER_TYPE_LIMIT, Price: &pb.Quotation{Units: 100}})
			want := codes.Unavailable
			if block {
				want = codes.DeadlineExceeded
			}
			if status.Code(err) != want || service.calls.Load() != 1 {
				t.Fatalf("in-memory RPC result differs: calls=%d err=%v", service.calls.Load(), err)
			}
			if block {
				select {
				case <-service.finished:
				case <-time.After(time.Second):
					t.Fatal("server RPC context was not cancelled")
				}
			}
		})
	}
}
