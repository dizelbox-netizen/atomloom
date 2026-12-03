package broker

// In-memory generated gRPC services exercise the actual adapter, not a
// replacement Broker or a new application trading mode. All money is synthetic.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"github.com/russianinvestments/invest-api-go-sdk/retry"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func wireRUB(cents int64) *pb.MoneyValue {
	return &pb.MoneyValue{Currency: "rub", Units: cents / 100, Nano: int32(cents%100) * 10_000_000}
}

type wireRPC struct {
	Method      string          `json:"method"`
	Request     json.RawMessage `json:"request"`
	HasDeadline bool            `json:"hasDeadline"`
}

type wireLifecycleService struct {
	pb.UnimplementedSandboxServiceServer
	pb.UnimplementedMarketDataServiceServer
	mu             sync.Mutex
	mode           string
	cash, held     int64 // integer kopecks / whole shares; independently checked
	blocked        int64
	posts, cancels int
	states         []*pb.OrderState
	rpcs           []wireRPC
}

func (s *wireLifecycleService) trace(ctx context.Context, name string, request proto.Message) {
	raw, _ := protojson.Marshal(request)
	_, bounded := ctx.Deadline()
	s.rpcs = append(s.rpcs, wireRPC{name, raw, bounded})
}

func (s *wireLifecycleService) GetTradingStatus(ctx context.Context, request *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace(ctx, "GetTradingStatus", request)
	if request.GetInstrumentId() != "wire-figi" {
		return nil, status.Error(codes.InvalidArgument, "fixture instrument mismatch")
	}
	if s.mode == "status_outage" {
		return nil, status.Error(codes.Unavailable, "synthetic status outage")
	}
	r := &pb.GetTradingStatusResponse{Figi: "wire-figi", TradingStatus: pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_NORMAL_TRADING,
		ApiTradeAvailableFlag: true, LimitOrderAvailableFlag: true, MarketOrderAvailableFlag: true}
	if s.mode == "auction" {
		r.TradingStatus = pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_CLOSING_AUCTION
	}
	return r, nil
}

func (s *wireLifecycleService) PostSandboxOrder(ctx context.Context, request *pb.PostOrderRequest) (*pb.PostOrderResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace(ctx, "PostSandboxOrder", request)
	s.posts++
	if request.AccountId != "wire-account" || request.InstrumentId != "wire-figi" || request.Quantity <= 0 {
		return nil, status.Error(codes.InvalidArgument, "fixture request identity/quantity mismatch")
	}
	if s.mode == "rejected" {
		return nil, status.Error(codes.InvalidArgument, "synthetic definite rejection")
	}
	filled, unit, state := int64(1), int64(10001), pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL
	if request.Direction == pb.OrderDirection_ORDER_DIRECTION_SELL {
		unit, state = 10100, pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL
	}
	if filled < request.Quantity {
		state = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL
	}
	price := quotationToFloat(request.Price)
	initial := int64(math.Round(price * 100))
	order := &pb.OrderState{OrderId: fmt.Sprintf("wire-exchange-%d", s.posts), OrderRequestId: request.OrderId,
		Figi: request.InstrumentId, Direction: request.Direction, OrderType: request.OrderType,
		LotsRequested: request.Quantity, LotsExecuted: filled, ExecutionReportStatus: state,
		InitialSecurityPrice: wireRUB(initial), ExecutedOrderPrice: wireRUB(filled * 10 * unit), ExecutedCommission: wireRUB(50)}
	s.states = append(s.states, order)
	if request.Direction == pb.OrderDirection_ORDER_DIRECTION_BUY {
		s.held += filled * 10
		s.cash -= filled*10*unit + 50
		s.blocked = (request.Quantity - filled) * 10 * initial
	} else {
		s.held -= filled * 10
		s.cash += filled*10*unit - 50
	}
	switch s.mode {
	case "post_unavailable", "post_unlisted", "post_delayed_visibility", "post_mismatched_limit":
		return nil, status.Error(codes.Unavailable, "synthetic acknowledgement lost after acceptance")
	}
	response := &pb.PostOrderResponse{OrderId: order.OrderId, OrderRequestId: request.OrderId, Figi: request.InstrumentId,
		Direction: request.Direction, OrderType: request.OrderType, LotsRequested: request.Quantity, LotsExecuted: filled,
		ExecutionReportStatus: state, ExecutedOrderPrice: wireRUB(unit), ExecutedCommission: wireRUB(50)}
	if s.mode == "wrong_ack_type" {
		response.OrderType = pb.OrderType_ORDER_TYPE_MARKET
	}
	return response, nil
}

func (s *wireLifecycleService) GetSandboxOrders(ctx context.Context, request *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace(ctx, "GetSandboxOrders", request)
	if request.AccountId != "wire-account" {
		return nil, status.Error(codes.InvalidArgument, "fixture account mismatch")
	}
	response := &pb.GetOrdersResponse{}
	for _, state := range s.states {
		if state.ExecutionReportStatus == pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL {
			response.Orders = append(response.Orders, proto.Clone(state).(*pb.OrderState))
		}
	}
	return response, nil
}

func (s *wireLifecycleService) GetSandboxOrderState(ctx context.Context, request *pb.GetOrderStateRequest) (*pb.OrderState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace(ctx, "GetSandboxOrderState", request)
	if request.AccountId != "wire-account" {
		return nil, status.Error(codes.InvalidArgument, "fixture account mismatch")
	}
	if request.GetOrderIdType() == pb.OrderIdType_ORDER_ID_TYPE_REQUEST {
		switch s.mode {
		case "post_delayed_visibility":
			s.mode = "post_unavailable"
			fallthrough
		case "post_unlisted":
			return nil, status.Error(codes.NotFound, "synthetic order not yet visible")
		}
	}
	for _, state := range s.states {
		if (request.GetOrderIdType() == pb.OrderIdType_ORDER_ID_TYPE_REQUEST && request.OrderId == state.OrderRequestId) ||
			(request.GetOrderIdType() != pb.OrderIdType_ORDER_ID_TYPE_REQUEST && request.OrderId == state.OrderId) {
			result := proto.Clone(state).(*pb.OrderState)
			if s.mode == "post_mismatched_limit" {
				result.InitialSecurityPrice = wireRUB(10003)
			}
			return result, nil
		}
	}
	return nil, status.Error(codes.NotFound, "synthetic order not located")
}

func (s *wireLifecycleService) CancelSandboxOrder(ctx context.Context, request *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace(ctx, "CancelSandboxOrder", request)
	s.cancels++
	if request.AccountId != "wire-account" {
		return nil, status.Error(codes.InvalidArgument, "fixture account mismatch")
	}
	for _, state := range s.states {
		if state.OrderId == request.OrderId {
			state.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED
			s.blocked = 0
			if s.mode == "cancel_unavailable" {
				return nil, status.Error(codes.Unavailable, "synthetic cancel acknowledgement lost")
			}
			return &pb.CancelOrderResponse{Time: timestamppb.Now()}, nil
		}
	}
	return nil, status.Error(codes.NotFound, "synthetic exchange ID not found")
}

func (s *wireLifecycleService) GetSandboxPortfolio(ctx context.Context, request *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace(ctx, "GetSandboxPortfolio", request)
	if request.AccountId != "wire-account" {
		return nil, status.Error(codes.InvalidArgument, "fixture account mismatch")
	}
	r := &pb.PortfolioResponse{AccountId: request.AccountId, TotalAmountPortfolio: wireRUB(s.cash + s.held*10001)}
	if s.held != 0 {
		r.Positions = []*pb.PortfolioPosition{{Figi: "wire-figi", InstrumentType: "share", Quantity: &pb.Quotation{Units: s.held}, AveragePositionPrice: wireRUB(10001)}}
	}
	return r, nil
}

func (s *wireLifecycleService) GetSandboxPositions(ctx context.Context, request *pb.PositionsRequest) (*pb.PositionsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trace(ctx, "GetSandboxPositions", request)
	if request.AccountId != "wire-account" {
		return nil, status.Error(codes.InvalidArgument, "fixture account mismatch")
	}
	r := &pb.PositionsResponse{Money: []*pb.MoneyValue{wireRUB(s.cash)}, Blocked: []*pb.MoneyValue{wireRUB(s.blocked)}}
	if s.held != 0 {
		r.Securities = []*pb.PositionsSecurities{{Figi: "wire-figi", Balance: s.held}}
	}
	return r, nil
}

func wireLifecycleBroker(t *testing.T, mode string) (*Tinkoff, *wireLifecycleService) {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	service := &wireLifecycleService{mode: mode, cash: 1_000_000}
	server := grpc.NewServer()
	pb.RegisterSandboxServiceServer(server, service)
	pb.RegisterMarketDataServiceServer(server, service)
	go func() { _ = server.Serve(listener) }()
	interceptor := retry.UnaryClientInterceptor(retry.WithMax(3), retry.WithCodes(codes.Unavailable), retry.WithBackoff(func(context.Context, uint) time.Duration { return 0 }))
	connect, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, err := grpc.DialContext(connect, "passthrough:///wire-lifecycle-in-memory-only",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(interceptor), grpc.WithBlock())
	if err != nil {
		server.Stop()
		listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); server.Stop(); listener.Close() })
	b := &Tinkoff{sandbox: true, accID: "wire-account", lifetime: context.Background(),
		reads: newBrokerReadAccess(conn, true), operations: nativeAccountOperations{newEvidenceReads(conn, true)},
		submission: newSubmissionAccess(conn, true), lifecycle: newOrderLifecycleAccess(conn, true),
		lookupOrderState: newOrderStateLookup(conn, true), lookupTradingStatus: newTradingStatusLookup(conn),
		figis:  map[string]figiInfo{"SBER": {Figi: "wire-figi", Lot: 10, MinStep: .01, Currency: "rub"}},
		byFigi: map[string]string{"wire-figi": "SBER"}}
	return b, service
}

func wireRequest(buy bool) OrderRequest {
	return OrderRequest{RequestID: "d949c2c6-b181-4775-a7a0-d2c734c895c0", Ticker: "SBER", IsBuy: buy, Shares: 20, Limit: 100.029}
}

func TestWireResponseTypeMismatchPreservesUncertainRequest(t *testing.T) {
	for _, buy := range []bool{true, false} {
		t.Run(fmt.Sprintf("buy=%v", buy), func(t *testing.T) {
			b, s := wireLifecycleBroker(t, "wrong_ack_type")
			r := wireRequest(buy)
			order, err := b.SubmitOrderContext(context.Background(), r)
			var unknown *UncertainExecutionError
			if order != nil || !errors.As(err, &unknown) || unknown.RequestID != r.RequestID {
				t.Fatalf("contradictory acknowledged order type was accepted: order=%+v err=%v", order, err)
			}
			_, _ = b.SubmitOrderContext(context.Background(), r)
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.posts != 1 || b.uncertainOrder != r.RequestID {
				t.Fatal("contradictory reply was retried or lost its request identity")
			}
		})
	}
}

func TestWireLifecyclePartialCancelAndClose(t *testing.T) {
	b, s := wireLifecycleBroker(t, "")
	ctx := context.Background()
	initial, err := b.AccountSnapshotContext(ctx)
	if err != nil || initial.Cash != 10000 {
		t.Fatal("initial snapshot", initial, err)
	}
	buy := wireRequest(true)
	ack, err := b.SubmitOrderContext(ctx, buy)
	if err != nil || ack == nil || ack.Status != StatusPartial || ack.Shares != 20 || ack.FilledShares != 10 || math.Abs(ack.Price-100.01) > 1e-9 || ack.Commission == nil || *ack.Commission != .5 {
		t.Fatal("partial acknowledgement unit/lot conversion", ack, err)
	}
	working, err := b.WorkingOrdersContext(ctx)
	if err != nil || len(working) != 1 || working[0].Shares-working[0].FilledShares != 10 || math.Abs(working[0].FilledPrice-100.01) > 1e-9 || math.Abs(working[0].Price-100.02) > 1e-9 {
		t.Fatal("working-order reference and executed total conversion", working, err)
	}
	partial, err := b.AccountSnapshotContext(ctx)
	if err != nil || math.Abs(partial.Cash-8999.4) > 1e-9 || math.Abs(partial.BlockedCash-1000.2) > 1e-9 || math.Abs(partial.AvailableCash-7999.2) > 1e-9 || len(partial.Positions) != 1 || partial.Positions[0].Qty != 10 {
		t.Fatal("partial snapshot and remaining reservation", partial, err)
	}
	if err := b.CancelOrderContext(ctx, ack.ID); err != nil {
		t.Fatal(err)
	}
	cancelled, err := b.OrderStateContext(ctx, ack.ID)
	if err != nil || cancelled.Status != "отменена" || cancelled.FilledShares != 10 || math.Abs(cancelled.Price-100.01) > 1e-9 || cancelled.Commission == nil || *cancelled.Commission != .5 {
		t.Fatal("cancellation lost cumulative fill", cancelled, err)
	}
	found, err := b.LookupSubmission(ctx, buy)
	if err != nil || found.RequestID != buy.RequestID || found.Order.ID != ack.ID || found.Order.Status != "отменена" || found.Order.FilledShares != 10 {
		t.Fatal("request UUID lookup did not retain exchange identity", found, err)
	}
	sell := wireRequest(false)
	sell.RequestID, sell.Shares, sell.Limit = "e949c2c6-b181-4775-a7a0-d2c734c895c0", 10, 100.999
	closed, err := b.SubmitOrderContext(ctx, sell)
	if err != nil || closed == nil || closed.Status != StatusFilled || closed.FilledShares != 10 || closed.Price != 101 {
		t.Fatal("closing acknowledgement", closed, err)
	}
	final, err := b.AccountSnapshotContext(ctx)
	if err != nil || len(final.Positions) != 0 || math.Abs(final.Cash-10008.9) > 1e-9 || final.BlockedCash != 0 {
		t.Fatal("hand-computed final cash", final, err)
	}
	orders, err := b.WorkingOrdersContext(ctx)
	if err != nil || len(orders) != 0 {
		t.Fatal("terminal orders remained working", orders, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.posts != 2 || s.cancels != 1 {
		t.Fatal("mutation count", s.posts, s.cancels)
	}
	for _, rpc := range s.rpcs {
		if !rpc.HasDeadline {
			t.Fatal("unbounded RPC", rpc.Method)
		}
	}
	if output := os.Getenv("TRADERTIP_WIRE_EXPORT"); output != "" {
		if err := os.MkdirAll(output, 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(map[string]any{"synthetic": true, "isMarketEvidence": false, "externalBrokerCalls": 0,
			"initial": initial, "ack": ack, "working": working, "partial": partial, "cancelled": cancelled,
			"lookup": found, "close": closed, "final": final, "rpcs": s.rpcs}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(output, "lifecycle.json"), append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWireUncertainMutationsNeverRepeatAfterTerminalRead(t *testing.T) {
	for _, mode := range []string{"post_unlisted", "cancel_unavailable"} {
		t.Run(mode, func(t *testing.T) {
			b, s := wireLifecycleBroker(t, mode)
			r := wireRequest(true)
			order, err := b.SubmitOrderContext(context.Background(), r)
			if mode == "post_unlisted" {
				var unknown *UncertainExecutionError
				if !errors.As(err, &unknown) || unknown.RequestID != r.RequestID {
					t.Fatal("lost post was not retained as uncertain", err)
				}
				s.mu.Lock()
				s.mode = "post_unavailable"
				s.mu.Unlock()
			} else {
				if err != nil || order == nil {
					t.Fatal(err)
				}
				var unknown *UncertainCancellationError
				if !errors.As(b.CancelOrderContext(context.Background(), order.ID), &unknown) {
					t.Fatal("lost cancel acknowledgement was accepted")
				}
				if !errors.As(b.CancelOrderContext(context.Background(), order.ID), &unknown) {
					t.Fatal("uncertain cancellation was sent twice")
				}
			}
			if _, err := b.LookupSubmission(context.Background(), r); err != nil {
				t.Fatal("accepted request could not be located", err)
			}
			if order, err := b.SubmitOrderContext(context.Background(), r); err == nil || order != nil {
				t.Fatal("read-only observation cleared mutation uncertainty")
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.posts != 1 || mode == "cancel_unavailable" && s.cancels != 1 {
				t.Fatal("SDK retried a mutation", s.posts, s.cancels)
			}
		})
	}
}

func TestWireLostSubmissionReplyReconcilesOriginalRequest(t *testing.T) {
	for _, mode := range []string{"post_unavailable", "post_delayed_visibility", "post_mismatched_limit"} {
		t.Run(mode, func(t *testing.T) {
			b, s := wireLifecycleBroker(t, mode)
			request := wireRequest(true)
			order, err := b.SubmitOrderContext(context.Background(), request)
			if mode == "post_mismatched_limit" {
				var unknown *UncertainExecutionError
				if order != nil || !errors.As(err, &unknown) || !errors.Is(err, ErrSubmissionMismatch) || b.uncertainOrder != request.RequestID {
					t.Fatal("changed limit resolved the unknown request", order, err)
				}
			} else if err != nil || order == nil || order.ID != "wire-exchange-1" || order.Status != StatusPartial ||
				order.Shares != 20 || order.FilledShares != 10 || order.FilledPrice != 100.01 ||
				order.Commission == nil || *order.Commission != .50 || b.uncertainOrder != "" {
				t.Fatal("original request could not be reconciled", order, err)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			var lookup []wireRPC
			for _, rpc := range s.rpcs {
				if rpc.Method == "GetSandboxOrderState" {
					lookup = append(lookup, rpc)
				}
			}
			wantLookups := 1
			if mode == "post_delayed_visibility" {
				wantLookups = 2
			}
			if s.posts != 1 || len(lookup) != wantLookups {
				t.Fatalf("expected one post and %d lookups: posts=%d lookups=%+v", wantLookups, s.posts, lookup)
			}
			for _, rpc := range lookup {
				var query pb.GetOrderStateRequest
				if err := protojson.Unmarshal(rpc.Request, &query); err != nil || !rpc.HasDeadline || query.AccountId != "wire-account" ||
					query.OrderId != request.RequestID || query.GetOrderIdType() != pb.OrderIdType_ORDER_ID_TYPE_REQUEST {
					t.Fatal("lookup did not use the original account, request and deadline", rpc, err)
				}
			}
		})
	}
}

func TestWireClosedOrUnavailableTradingStatusCannotPost(t *testing.T) {
	for _, mode := range []string{"auction", "status_outage"} {
		t.Run(mode, func(t *testing.T) {
			b, s := wireLifecycleBroker(t, mode)
			_, err := b.SubmitOrderContext(context.Background(), wireRequest(true))
			var unknown *UncertainExecutionError
			if err == nil || errors.As(err, &unknown) || b.uncertainOrder != "" {
				t.Fatal("status read failure became an acknowledged/uncertain mutation", err)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.posts != 0 {
				t.Fatal("unavailable trading reached PostOrder")
			}
		})
	}
}
