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

func TestCancelLifetimeLegacyWaitDoesNotCancelEffect(t *testing.T) {
	resume, finished := make(chan struct{}), make(chan struct{})
	var effects atomic.Int32
	_, err := sdkCallWithin(20*time.Millisecond, "synthetic cancellation", func() (bool, error) {
		<-resume
		effects.Add(1)
		close(finished)
		return true, nil
	})
	if err == nil || effects.Load() != 0 {
		close(resume)
		t.Fatal("legacy wait diagnostic did not reach timeout")
	}
	close(resume)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("synthetic call did not finish after local timeout")
	}
	if effects.Load() != 1 {
		t.Fatal("legacy wrapper behaviour differs")
	}
	fmt.Println("CANCEL_LIFETIME_LEGACY_AUDIT local_timeout=true late_effect=1")
}

func TestCancelLifetimeBrokerExposesContextAPI(t *testing.T) {
	_, cancel := any(&Tinkoff{}).(interface {
		CancelOrderContext(context.Context, string) error
	})
	_, state := any(&Tinkoff{}).(interface {
		OrderStateContext(context.Context, string) (*OrderState, error)
	})
	if !cancel || !state {
		t.Fatal("native cancellation/state lacks an operation context")
	}
}

func TestCancelLifetimeAdapterCancellationBeforeAndAfterRPC(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		for _, phase := range []string{"cancelled", "mutex", "limiter", "rpc"} {
			t.Run(fmt.Sprintf("sandbox=%v/%s", sandbox, phase), func(t *testing.T) {
				b, _ := contextBroker(t, sandbox)
				ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
				defer cancel()
				calls := 0
				b.lifecycle.cancel = func(ctx context.Context, r *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
					calls++
					if r.AccountId != "fixture" || r.OrderId != "exchange" || r.OrderIdType != nil {
						t.Fatal("cancel changed its configured account or exchange ID")
					}
					<-ctx.Done()
					return nil, ctx.Err()
				}
				switch phase {
				case "cancelled":
					cancel()
				case "mutex":
					b.tradeMu.Lock()
					defer b.tradeMu.Unlock()
				case "limiter":
					b.limiter = datacenter.NewRateLimiter(1)
					_ = b.limiter.Wait(context.Background())
				}
				err := b.CancelOrderContext(ctx, "exchange")
				var unsent *UnsentCancellationError
				var unknown *UncertainCancellationError
				started := phase == "rpc"
				if err == nil || errors.As(err, &unknown) != started || errors.As(err, &unsent) == started || b.uncertainCancels["exchange"] != started || calls != map[bool]int{false: 0, true: 1}[started] {
					t.Fatalf("cancel outcome misclassified: phase=%s calls=%d err=%v", phase, calls, err)
				}
				if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal("cancel lost context error identity", err)
				}
			})
		}
	}
}

func TestCancelLifetimeUnknownBlocksRepeatAndNewSubmission(t *testing.T) {
	b, posts := contextBroker(t, true)
	calls := 0
	b.lifecycle.cancel = func(_ context.Context, r *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
		calls++
		if r.OrderId == "uncertain" {
			return nil, status.Error(codes.Unavailable, "synthetic ambiguous cancellation")
		}
		return &pb.CancelOrderResponse{Time: timestamppb.Now()}, nil
	}
	for i := 0; i < 2; i++ {
		var unknown *UncertainCancellationError
		if err := b.CancelOrderContext(context.Background(), "uncertain"); !errors.As(err, &unknown) || unknown.OrderID != "uncertain" {
			t.Fatal("ambiguous cancellation identity lost", err)
		}
	}
	if calls != 1 {
		t.Fatal("unknown cancellation was repeated")
	}
	var unsent *UnsentSubmissionError
	if _, err := b.SubmitOrderContext(context.Background(), contextRequest()); !errors.As(err, &unsent) || *posts != 0 {
		t.Fatal("new order bypassed unresolved cancellation", err)
	}
	if err := b.CancelOrderContext(context.Background(), "other-exchange-order"); err != nil || calls != 2 || !b.uncertainCancels["uncertain"] {
		t.Fatal("another known order could not be cancelled or cleared the hold", err)
	}
}

func TestCancelLifetimeReconciliationRequiresTerminalReplyAndCommit(t *testing.T) {
	for _, name := range []string{"confirmed", "working", "wrong order", "missing fee", "failed commit"} {
		t.Run(name, func(t *testing.T) {
			b := orderContractBroker()
			b.uncertainCancels = map[string]bool{"order-1": true, "other": true}
			state := orderContractState()
			state.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED
			switch name {
			case "working":
				state.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL
			case "wrong order":
				state.OrderId = "other"
			case "missing fee":
				state.ExecutedCommission = nil
			}
			b.lookupOrderState = func(_ context.Context, request *pb.GetOrderStateRequest) (*pb.OrderState, error) {
				if request.AccountId != b.accID || request.OrderId != "order-1" {
					t.Fatal("reconciliation queried the wrong account or order")
				}
				return state, nil
			}
			committed := false
			err := b.ReconcileCancellationContext(context.Background(), "order-1", func(order Order) error {
				committed = true
				if order.ID != "order-1" || order.FilledShares != 20 || order.Commission == nil || *order.Commission != 1 {
					t.Fatalf("commit received the wrong execution: %+v", order)
				}
				if name == "failed commit" {
					return errors.New("fixture failed to persist accounting")
				}
				return nil
			})
			confirmed := name == "confirmed"
			if committed != (confirmed || name == "failed commit") || (err == nil) != confirmed ||
				b.uncertainCancels["order-1"] == confirmed || !b.uncertainCancels["other"] {
				t.Fatalf("unexpected hold state: committed=%t blockers=%v err=%v", committed, b.uncertainCancels, err)
			}
		})
	}
}

func TestCancelLifetimeReconciliationWithLaggingSandboxState(t *testing.T) {
	for _, name := range []string{"terminal matches", "late fill", "still working", "regressed fill", "changed fee", "different order"} {
		t.Run(name, func(t *testing.T) {
			b := orderContractBroker()
			b.uncertainCancels = map[string]bool{"order-1": true, "other": true}
			first, final := orderContractState(), orderContractState()
			final.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED
			switch name {
			case "late fill":
				final.LotsExecuted, final.ExecutedOrderPrice, final.ExecutedCommission = 3, rub(3030), rub(2)
			case "still working":
				final = first
			case "regressed fill":
				final.LotsExecuted, final.ExecutedOrderPrice = 1, rub(1010)
			case "changed fee":
				final.ExecutedCommission = rub(2)
			case "different order":
				first.OrderId = "other"
			}
			reads := 0
			b.lookupOrderState = func(ctx context.Context, request *pb.GetOrderStateRequest) (*pb.OrderState, error) {
				if _, bounded := ctx.Deadline(); !bounded || request.AccountId != b.accID || request.OrderId != "order-1" {
					t.Fatal("reconciliation must read the same exchange order under a deadline")
				}
				reads++
				if reads == 1 {
					return first, nil
				}
				return final, nil
			}
			cancels := 0
			b.lifecycle.cancel = func(context.Context, *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
				cancels++
				return nil, errors.New("unexpected cancellation")
			}
			commits := 0
			err := b.ReconcileCancellationContext(context.Background(), "order-1", func(order Order) error {
				commits++
				wantShares, wantFee := 20, 1.0
				if name == "late fill" {
					wantShares, wantFee = 30, 2
				}
				if order.Status != "отменена" || order.FilledShares != wantShares || order.Commission == nil || *order.Commission != wantFee {
					t.Fatalf("commit received the wrong terminal order: %+v", order)
				}
				return nil
			})
			wantReads, wantCommits := 2, 0
			if name == "different order" {
				wantReads = 1
			}
			if name == "terminal matches" || name == "late fill" {
				wantCommits = 1
			}
			if reads != wantReads || commits != wantCommits || cancels != 0 ||
				(err == nil) != (wantCommits == 1) || b.uncertainCancels["order-1"] != (wantCommits == 0) || !b.uncertainCancels["other"] {
				t.Fatalf("reads=%d commits=%d cancels=%d holds=%v err=%v", reads, commits, cancels, b.uncertainCancels, err)
			}
		})
	}
}

func TestPostCancelKeepsVerifiedPartialFillWhenRetryIsInterrupted(t *testing.T) {
	b := orderContractBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reads := 0
	b.lookupOrderState = func(_ context.Context, request *pb.GetOrderStateRequest) (*pb.OrderState, error) {
		if request.AccountId != b.accID || request.OrderId != "order-1" {
			t.Fatal("different cancellation order requested")
		}
		reads++
		cancel()
		return orderContractState(), nil
	}
	state, err := b.OrderStateAfterCancelContext(ctx, "order-1")
	if err != nil || state == nil || state.Status != StatusPartial || state.FilledShares != 20 ||
		state.Commission == nil || *state.Commission != 1 || reads != 1 {
		t.Fatalf("known fill did not survive the interrupted reread: %+v, reads=%d, %v", state, reads, err)
	}
}

func TestCancelLifetimeSandboxMissingStateAfterCancel(t *testing.T) {
	for _, tc := range []struct {
		name           string
		firstError     codes.Code
		sandbox        bool
		terminal       bool
		active         bool
		interrupt      bool
		reads, commits int
	}{
		{name: "terminal appears", firstError: codes.NotFound, sandbox: true, terminal: true, reads: 2, commits: 1},
		{name: "still missing", firstError: codes.NotFound, sandbox: true, reads: 2},
		{name: "still active", firstError: codes.NotFound, sandbox: true, active: true, reads: 2},
		{name: "interrupted", firstError: codes.NotFound, sandbox: true, interrupt: true, reads: 1},
		{name: "permission failure", firstError: codes.PermissionDenied, sandbox: true, reads: 1},
		{name: "live account", firstError: codes.NotFound, reads: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := orderContractBroker()
			b.sandbox = tc.sandbox
			b.uncertainCancels = map[string]bool{"order-1": true, "other": true}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reads, commits := 0, 0
			b.lookupOrderState = func(ctx context.Context, request *pb.GetOrderStateRequest) (*pb.OrderState, error) {
				if _, bounded := ctx.Deadline(); !bounded || request.AccountId != b.accID || request.OrderId != "order-1" {
					t.Fatal("reconciliation must use the original account and exchange order ID")
				}
				reads++
				if reads == 1 && tc.interrupt {
					cancel()
				}
				if reads == 1 || !tc.terminal && !tc.active {
					return nil, status.Error(tc.firstError, "fixture lookup failed")
				}
				view := orderContractState()
				if tc.terminal {
					view.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED
				}
				return view, nil
			}
			b.lifecycle.cancel = func(context.Context, *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
				t.Fatal("reconciliation retried cancellation instead of reading status")
				return nil, nil
			}
			err := b.ReconcileCancellationContext(ctx, "order-1", func(order Order) error {
				commits++
				if order.FilledShares != 20 || order.Commission == nil || *order.Commission != 1 {
					t.Fatalf("incorrect terminal execution: %+v", order)
				}
				return nil
			})
			if reads != tc.reads || commits != tc.commits || (err == nil) != tc.terminal ||
				b.uncertainCancels["order-1"] == tc.terminal || !b.uncertainCancels["other"] {
				t.Fatalf("reads=%d commits=%d holds=%v, error=%v", reads, commits, b.uncertainCancels, err)
			}
		})
	}
}

func TestCancelLifetimeKnownRepliesSurviveLateCancellation(t *testing.T) {
	for _, stateQuery := range []bool{false, true} {
		b := orderContractBroker()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if stateQuery {
			b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) {
				cancel()
				return orderContractState(), nil
			}
			state, err := b.OrderStateContext(ctx, "order-1")
			if err != nil || state == nil || state.FilledShares != 20 || state.Price != 101 || state.Commission == nil || *state.Commission != 1 {
				t.Fatal("known cumulative fill was discarded after caller cancellation", err)
			}
		} else {
			b.lifecycle.cancel = func(context.Context, *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
				cancel()
				return &pb.CancelOrderResponse{Time: timestamppb.Now()}, nil
			}
			if err := b.CancelOrderContext(ctx, "order-1"); err != nil || len(b.uncertainCancels) != 0 {
				t.Fatal("known cancel acknowledgement was discarded", err)
			}
		}
	}
}

func TestCancelLifetimeMalformedAcknowledgementRetainsUncertainty(t *testing.T) {
	for _, response := range []*pb.CancelOrderResponse{nil, {}, {Time: &timestamppb.Timestamp{Seconds: 1 << 62}}} {
		b, _ := contextBroker(t, true)
		b.lifecycle.cancel = func(context.Context, *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) { return response, nil }
		var unknown *UncertainCancellationError
		if err := b.CancelOrderContext(context.Background(), "exchange"); !errors.As(err, &unknown) || !b.uncertainCancels["exchange"] {
			t.Fatal("malformed cancellation acknowledgement accepted", err)
		}
	}
}

func TestCancelLifetimeStateUsesExchangeIDAndValidatesReply(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		b := orderContractBroker()
		b.sandbox = sandbox
		conn := &recordingLookupConn{response: orderContractState()}
		b.lookupOrderState = newOrderStateLookup(conn, sandbox)
		state, err := b.OrderStateContext(context.Background(), "order-1")
		if err != nil || state == nil || state.FilledShares != 20 || conn.calls != 1 || conn.request.OrderId != "order-1" || conn.request.AccountId != "selected" || conn.request.OrderIdType != nil || strings.Contains(conn.method, "Sandbox") != sandbox {
			t.Fatal("exchange-state route/payload differs", err)
		}
		want := pb.PriceType_PRICE_TYPE_UNSPECIFIED
		if !sandbox {
			want = pb.PriceType_PRICE_TYPE_CURRENCY
		}
		if conn.request.PriceType != want {
			t.Fatal("state price-type differs from SDK translation")
		}
		conn.response.OrderId = "other-order"
		if _, err := b.OrderStateContext(context.Background(), "order-1"); err == nil {
			t.Fatal("state of another exchange order accepted")
		}
	}
}

type lifecycleRetryConn struct {
	calls   int
	method  string
	request *pb.CancelOrderRequest
}

func (c *lifecycleRetryConn) Invoke(ctx context.Context, method string, request, reply any, opts ...grpc.CallOption) error {
	interceptor := retry.UnaryClientInterceptor(retry.WithMax(3), retry.WithCodes(codes.Unavailable), retry.WithBackoff(func(context.Context, uint) time.Duration { return 0 }))
	return interceptor(ctx, method, request, reply, nil, func(_ context.Context, m string, r, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		c.calls++
		c.method = m
		c.request = proto.Clone(r.(*pb.CancelOrderRequest)).(*pb.CancelOrderRequest)
		return status.Error(codes.Unavailable, "synthetic cancellation transport failure")
	}, opts...)
}
func (*lifecycleRetryConn) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, fmt.Errorf("streams unavailable in fixture")
}

func TestCancelLifetimeGeneratedMutationDisablesRetriesAndKeepsPayload(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		conn := &lifecycleRetryConn{}
		access := newOrderLifecycleAccess(conn, sandbox)
		request := &pb.CancelOrderRequest{AccountId: "fixture", OrderId: "exchange-order"}
		_, err := access.cancel(context.Background(), request)
		if status.Code(err) != codes.Unavailable || conn.calls != 1 || !proto.Equal(conn.request, request) || strings.Contains(conn.method, "Sandbox") != sandbox {
			t.Fatalf("SDK repeated cancellation or changed its identity: calls=%d err=%v", conn.calls, err)
		}
	}
}

type lifecycleRPCServer struct {
	pb.UnimplementedSandboxServiceServer
	pb.UnimplementedOrdersServiceServer
	calls    atomic.Int32
	finished chan struct{}
	deadline time.Time
}

func (s *lifecycleRPCServer) await(ctx context.Context) error {
	s.calls.Add(1)
	got, ok := ctx.Deadline()
	if !ok || got.After(s.deadline.Add(20*time.Millisecond)) {
		close(s.finished)
		return status.Error(codes.FailedPrecondition, "operation deadline was lost")
	}
	<-ctx.Done()
	close(s.finished)
	return ctx.Err()
}
func (s *lifecycleRPCServer) CancelOrder(ctx context.Context, _ *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
	return nil, s.await(ctx)
}
func (s *lifecycleRPCServer) CancelSandboxOrder(ctx context.Context, _ *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
	return nil, s.await(ctx)
}
func (s *lifecycleRPCServer) GetOrderState(ctx context.Context, _ *pb.GetOrderStateRequest) (*pb.OrderState, error) {
	return nil, s.await(ctx)
}
func (s *lifecycleRPCServer) GetSandboxOrderState(ctx context.Context, _ *pb.GetOrderStateRequest) (*pb.OrderState, error) {
	return nil, s.await(ctx)
}

func TestCancelLifetimeInMemoryTransportStopsRPC(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		for _, stateQuery := range []bool{false, true} {
			t.Run(fmt.Sprintf("sandbox=%v/state=%v", sandbox, stateQuery), func(t *testing.T) {
				listener := bufconn.Listen(1 << 20)
				defer listener.Close()
				service := &lifecycleRPCServer{finished: make(chan struct{})}
				server := grpc.NewServer()
				pb.RegisterSandboxServiceServer(server, service)
				pb.RegisterOrdersServiceServer(server, service)
				go func() { _ = server.Serve(listener) }()
				defer server.Stop()
				connect, cancelConnect := context.WithTimeout(context.Background(), time.Second)
				defer cancelConnect()
				conn, err := grpc.DialContext(connect, "passthrough:///in-memory", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithBlock())
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
				defer cancel()
				service.deadline, _ = ctx.Deadline()
				b := &Tinkoff{sandbox: sandbox, liveAuthorized: !sandbox, accID: "fixture", lookupOrderState: newOrderStateLookup(conn, sandbox), lifecycle: newOrderLifecycleAccess(conn, sandbox)}
				if stateQuery {
					_, err = b.OrderStateContext(ctx, "exchange")
				} else {
					err = b.CancelOrderContext(ctx, "exchange")
				}
				var unknown *UncertainCancellationError
				if err == nil || service.calls.Load() != 1 || errors.As(err, &unknown) == stateQuery {
					t.Fatalf("transport context or outcome classification differs: %v", err)
				}
				select {
				case <-service.finished:
				case <-time.After(time.Second):
					t.Fatal("RPC outlived cancellation deadline")
				}
			})
		}
	}
}

func TestCancelLifetimeReadOnlyLiveAndInvalidArgumentsNeverMutate(t *testing.T) {
	b, _ := contextBroker(t, false)
	b.liveAuthorized = false
	calls := 0
	b.lifecycle.cancel = func(context.Context, *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
		calls++
		return &pb.CancelOrderResponse{Time: timestamppb.Now()}, nil
	}
	if err := b.CancelOrderContext(context.Background(), "exchange"); err == nil || calls != 0 {
		t.Fatal("read-only LIVE adapter cancelled an order")
	}
	for _, candidate := range []*Tinkoff{nil, {}, b} {
		if err := candidate.CancelOrderContext(context.Background(), ""); err == nil {
			t.Fatal("missing exchange ID accepted")
		}
		if err := candidate.CancelOrderContext(nil, "exchange"); err == nil {
			t.Fatal("missing context accepted")
		}
	}
	if calls != 0 {
		t.Fatal("invalid cancellation reached mutation")
	}
}
