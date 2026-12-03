package broker

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/proto"
	"tradertip/internal/datacenter"
)

// Actual generated Sandbox gRPC reads share one limiter. A historical burst
// cannot starve the two fresh account RPCs. There is no broker key or write RPC.
func TestSDKReadPriorityAccountSnapshotDuringHistoricalBurst(t *testing.T) {
	var marketCalls, accountCalls atomic.Int32
	b := readLifetimeBroker(t, true, func(ctx context.Context, name string, _ proto.Message) (proto.Message, error) {
		switch name {
		case "candles":
			marketCalls.Add(1)
			return &pb.GetCandlesResponse{}, nil
		case "sandbox-portfolio":
			accountCalls.Add(1)
			return &pb.PortfolioResponse{AccountId: "selected", TotalAmountPortfolio: rub(1000)}, nil
		case "sandbox-cash":
			accountCalls.Add(1)
			return &pb.PositionsResponse{Money: []*pb.MoneyValue{rub(1000)}}, nil
		default:
			t.Errorf("unexpected read %s", name)
			return nil, context.Canceled
		}
	})
	b.limiter = datacenter.NewRateLimiter(10)
	for i := 0; i < 10; i++ {
		if err := b.limiter.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	bgCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	started := make(chan struct{}, 200)
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started <- struct{}{}
			_, _ = b.Candles(bgCtx, "SBER", 1, time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2023, 1, 2, 0, 0, 0, 0, time.UTC))
		}()
	}
	for i := 0; i < 200; i++ {
		<-started
	}
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	snapshot, err := b.AccountSnapshotContext(ctx)
	if err != nil || snapshot.AvailableCash != 1000 || accountCalls.Load() != 2 {
		t.Fatalf("account read starved by history: cash=%v calls=%d market=%d err=%v", snapshot.AvailableCash, accountCalls.Load(), marketCalls.Load(), err)
	}
	cancel()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled history reads outlived their actual contexts")
	}
}
