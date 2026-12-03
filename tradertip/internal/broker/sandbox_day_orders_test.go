package broker

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func dayState(id string, at time.Time, state pb.OrderExecutionReportStatus, executed int64) *pb.OrderState {
	s := &pb.OrderState{OrderId: id, OrderRequestId: "req-" + id, OrderDate: timestamppb.New(at),
		Figi: "A", OrderType: pb.OrderType_ORDER_TYPE_LIMIT, Direction: pb.OrderDirection_ORDER_DIRECTION_BUY,
		ExecutionReportStatus: state, LotsRequested: 3, LotsExecuted: executed,
		InitialSecurityPrice: &pb.MoneyValue{Currency: "rub", Units: 100}}
	if executed > 0 {
		s.ExecutedOrderPrice = &pb.MoneyValue{Currency: "rub", Units: 100 * 10 * executed}
	}
	return s
}

func TestSandboxDayOrdersReadsAllRequestedStatuses(t *testing.T) {
	at := time.Now().UTC()
	statuses := []pb.OrderExecutionReportStatus{
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED,
	}
	returned := []*pb.OrderState{dayState("cancel", at, statuses[3], 0), dayState("partial-cancel", at, statuses[3], 1),
		dayState("partial", at, statuses[1], 2), dayState("fill", at, statuses[2], 3)}
	returned[0].OrderRequestId = ""
	returned[0].ExecutedCommission = &pb.MoneyValue{Currency: "rub"}
	var calls atomic.Int32
	b := readLifetimeBroker(t, true, func(ctx context.Context, name string, msg proto.Message) (proto.Message, error) {
		calls.Add(1)
		req := msg.(*pb.GetOrdersRequest)
		if name != "sandbox-orders" || req.AccountId != "selected" {
			return nil, errors.New("wrong RPC or account")
		}
		if req.AdvancedFilters == nil {
			return &pb.GetOrdersResponse{}, nil
		}
		f := req.AdvancedFilters
		if !f.From.AsTime().Equal(moscowMidnight(at)) || !f.To.AsTime().Equal(at) || !reflect.DeepEqual(f.ExecutionStatus, statuses) {
			return nil, errors.New("wrong day filter")
		}
		return &pb.GetOrdersResponse{Orders: returned}, nil
	})
	if _, err := b.WorkingOrdersContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	res, err := b.ReadSandboxDayOrders(context.Background(), at)
	if err != nil || len(res.Rows) != 4 {
		t.Fatalf("result: %+v / %v", res, err)
	}
	for i, qty := range []int{0, 10, 20, 30} {
		r := res.Rows[i]
		if r.ID != returned[i].OrderId || r.RequestID != returned[i].OrderRequestId || r.VenueStatus != returned[i].ExecutionReportStatus.String() ||
			r.Order == nil || r.Order.FilledShares != qty || r.Order.Shares != 30 || (qty > 0 && r.Order.FilledPrice != 100) {
			t.Fatalf("incorrect state: %+v", r)
		}
	}
	if res.Rows[1].Order.Status != "отменена" || res.Rows[1].Order.Commission != nil || res.Rows[0].Order.Commission == nil {
		t.Fatal("lost cancellation or fee evidence")
	}
	repeat, err := b.ReadSandboxDayOrders(context.Background(), at)
	if err != nil || len(res.AccountSHA256) != 64 || len(res.ResponseSHA256) != 64 || len(res.RequestSHA256) != 64 ||
		res.RequestSHA256 != repeat.RequestSHA256 || res.ResponseSHA256 != repeat.ResponseSHA256 || calls.Load() != 3 {
		t.Fatal("snapshot identity", err)
	}
}

func TestSandboxDayOrdersInvalidEvidence(t *testing.T) {
	for _, kind := range []string{"missing exchange id", "duplicate exchange id", "duplicate request", "missing timestamp", "outside day", "after cutoff", "unknown status", "external instrument", "expired lot", "network"} {
		t.Run(kind, func(t *testing.T) {
			at := time.Now().UTC()
			s := dayState("one", at, pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW, 0)
			rows := []*pb.OrderState{s}
			switch kind {
			case "missing exchange id":
				s.OrderId = " "
			case "duplicate exchange id":
				rows = append(rows, s)
			case "duplicate request":
				duplicate := proto.Clone(s).(*pb.OrderState)
				duplicate.OrderId = "two"
				rows = append(rows, duplicate)
			case "missing timestamp":
				s.OrderDate = nil
			case "outside day":
				s.OrderDate = timestamppb.New(moscowMidnight(at).Add(-time.Nanosecond))
			case "after cutoff":
				s.OrderDate = timestamppb.New(at.Add(time.Second))
			case "unknown status":
				s.ExecutionReportStatus = 0
			case "external instrument":
				s.Figi = "other"
			}
			b := readLifetimeBroker(t, true, func(context.Context, string, proto.Message) (proto.Message, error) {
				if kind == "network" {
					return nil, status.Error(codes.Internal, "test")
				}
				return &pb.GetOrdersResponse{Orders: rows}, nil
			})
			if kind == "expired lot" {
				b.metadataMaxAge = time.Hour
			}
			res, err := b.ReadSandboxDayOrders(context.Background(), at)
			if kind == "external instrument" || kind == "expired lot" {
				if err != nil || len(res.Rows) != 1 || res.Rows[0].Order != nil {
					t.Fatal("unverified metadata", res, err)
				}
			} else if err == nil || len(res.Rows) != 0 {
				t.Fatal("accepted invalid evidence", res, err)
			}
		})
	}
}

func TestSandboxDayOrdersRefusesLiveAndCancels(t *testing.T) {
	var calls atomic.Int32
	handler := func(ctx context.Context, _ string, _ proto.Message) (proto.Message, error) {
		calls.Add(1)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	at := time.Now().UTC()
	live := readLifetimeBroker(t, false, handler)
	if _, err := live.ReadSandboxDayOrders(context.Background(), at); err == nil {
		t.Fatal("live")
	}
	b := readLifetimeBroker(t, true, handler)
	for _, outside := range []time.Time{moscowMidnight(at).Add(-time.Second), at.Add(time.Hour)} {
		if _, err := b.ReadSandboxDayOrders(context.Background(), outside); err == nil {
			t.Fatal("invalid cutoff")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unexpected call")
	}
	began, ended := make(chan struct{}), make(chan struct{})
	b = readLifetimeBroker(t, true, func(ctx context.Context, name string, msg proto.Message) (proto.Message, error) {
		close(began)
		defer close(ended)
		return handler(ctx, name, msg)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := b.ReadSandboxDayOrders(ctx, at); result <- err }()
	select {
	case <-began:
	case <-time.After(3 * time.Second):
		t.Fatal("RPC missing")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hung read")
	}
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("hung server")
	}
	if calls.Load() != 1 {
		t.Fatal("read repeated")
	}
}
