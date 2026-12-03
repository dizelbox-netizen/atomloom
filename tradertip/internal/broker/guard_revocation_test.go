package broker

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"tradertip/internal/datacenter"
)

func TestGuardRevocationAdapterChecksAfterTradingStatus(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		t.Run(fmt.Sprint(sandbox), func(t *testing.T) {
			b, calls := contextBroker(t, sandbox)
			revoked, checked := false, 0
			reason := errors.New("synthetic late safety stop")
			b.lookupTradingStatus = func(context.Context, *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
				revoked = true
				return normalTradingStatus(), nil
			}
			ctx, err := WithSubmissionGuard(context.Background(), contextRequest(), func(context.Context) error {
				checked++
				if !revoked {
					t.Fatal("guard ran before the adapter status wait")
				}
				return reason
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = b.SubmitOrderContext(ctx, contextRequest())
			var unknown *UncertainExecutionError
			if !errors.Is(err, reason) || !revoked || checked != 1 || *calls != 0 || b.uncertainOrder != "" || errors.As(err, &unknown) {
				t.Fatalf("late adapter hold reached Post: revoked=%v checked=%d calls=%d err=%v", revoked, checked, *calls, err)
			}
		})
	}
}

func TestGuardRevocationAdapterCancellationDuringGuardIsUnsent(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		b, calls := contextBroker(t, sandbox)
		parent, cancel := context.WithCancel(context.Background())
		defer cancel()
		checked := 0
		ctx, err := WithSubmissionGuard(parent, contextRequest(), func(context.Context) error {
			checked++
			cancel()
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = b.SubmitOrderContext(ctx, contextRequest())
		if !errors.Is(err, context.Canceled) || checked != 1 || *calls != 0 || b.uncertainOrder != "" {
			t.Fatalf("cancellation during recheck submitted an order: %v", err)
		}
	}
}

func TestGuardRevocationContextBindingCannotBeChanged(t *testing.T) {
	request := contextRequest()
	checks := 0
	ctx, err := WithSubmissionGuard(context.Background(), request, func(context.Context) error { checks++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"id", "ticker", "side", "quantity", "price"} {
		changed := request
		switch field {
		case "id":
			changed.RequestID = "d949c2c6-b181-4775-a7a0-d2c734c895c1"
		case "ticker":
			changed.Ticker = "B"
		case "side":
			changed.IsBuy = !changed.IsBuy
		case "quantity":
			changed.Shares++
		case "price":
			changed.Limit++
		}
		if err := CheckSubmissionGuard(ctx, changed); err == nil || checks != 0 {
			t.Fatalf("guard authorised changed %s", field)
		}
	}
	if _, err := WithSubmissionGuard(ctx, request, func(context.Context) error { return nil }); err == nil {
		t.Fatal("existing guard was replaceable")
	}
	if err := CheckSubmissionGuard(ctx, request); err != nil || checks != 1 {
		t.Fatal("exact original request was rejected", err)
	}
}

func TestGuardRevocationContextRejectsInvalidConstruction(t *testing.T) {
	check := func(context.Context) error { return nil }
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		ctx context.Context
		r   OrderRequest
		fn  func(context.Context) error
	}{{nil, contextRequest(), check}, {context.Background(), contextRequest(), nil}, {context.Background(), OrderRequest{}, check}, {cancelled, contextRequest(), check}} {
		if _, err := WithSubmissionGuard(c.ctx, c.r, c.fn); err == nil {
			t.Fatal("invalid guard was constructed")
		}
	}
	if err := CheckSubmissionGuard(nil, contextRequest()); err == nil {
		t.Fatal("nil context accepted")
	}
}

func TestGuardRevocationAdapterRevalidatesEvidenceAfterSlowGuard(t *testing.T) {
	b, calls := contextBroker(t, false)
	expires := time.Now().Add(200 * time.Millisecond)
	b.submission.book = func(context.Context, *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
		return &pb.GetOrderBookResponse{Figi: "test", OrderbookTs: timestamppb.New(expires.Add(-EntryQuoteTTL)), Bids: []*pb.Order{{Price: &pb.Quotation{Units: 100}}}, Asks: []*pb.Order{{Price: &pb.Quotation{Units: 100}}}}, nil
	}
	checked := 0
	ctx, err := WithSubmissionGuard(context.Background(), contextRequest(), func(ctx context.Context) error {
		checked++
		timer := time.NewTimer(time.Until(expires.Add(5 * time.Millisecond)))
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.SubmitOrderContext(ctx, contextRequest())
	if err == nil || checked != 1 || *calls != 0 || b.uncertainOrder != "" {
		t.Fatalf("slow recheck allowed expired adapter evidence: checked=%d err=%v", checked, err)
	}
}

func TestGuardRevocationAdapterRunsAfterLimiter(t *testing.T) {
	b, calls := contextBroker(t, true)
	b.limiter = datacenter.NewRateLimiter(10)
	// This limiter permits an initial burst of rate tokens, not one token.
	for i := 0; i < 10; i++ {
		if err := b.limiter.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now()
	checked := 0
	reason := errors.New("late gate after rate limit")
	ctx, err := WithSubmissionGuard(context.Background(), contextRequest(), func(context.Context) error {
		checked++
		if time.Since(started) < 80*time.Millisecond {
			t.Fatal("guard ran before the consumed limiter token was replenished")
		}
		return reason
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.SubmitOrderContext(ctx, contextRequest())
	if !errors.Is(err, reason) || checked != 1 || *calls != 0 {
		t.Fatalf("limiter wait bypassed final guard: %v", err)
	}
}

func TestGuardRevocationAdapterKeepsDeadlineAndBrokerPreflight(t *testing.T) {
	for _, preflightFailure := range []bool{false, true} {
		b, calls := contextBroker(t, false)
		if preflightFailure {
			b.submission.positions = func(context.Context, *pb.PositionsRequest) (*pb.PositionsResponse, error) {
				return nil, errors.New("synthetic cash unavailable")
			}
		}
		parent, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		want, _ := parent.Deadline()
		checked := 0
		ctx, err := WithSubmissionGuard(parent, contextRequest(), func(op context.Context) error {
			checked++
			got, ok := op.Deadline()
			if !ok || !got.Equal(want) {
				t.Fatal("adapter did not pass the original operation deadline")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		order, err := b.SubmitOrderContext(ctx, contextRequest())
		if preflightFailure {
			if err == nil || order != nil || checked != 0 || *calls != 0 {
				t.Fatal("guard bypassed failed broker capital preflight")
			}
		} else if err != nil || order == nil || checked != 1 || *calls != 1 {
			t.Fatal("valid guarded order rejected", err)
		}
	}
}
