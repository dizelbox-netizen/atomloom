package broker

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"github.com/russianinvestments/invest-api-go-sdk/retry"
	"google.golang.org/grpc"
)

// Zero-value compatible mutex; cancelled waiters never acquire ownership later.
type submissionMutex struct {
	once sync.Once
	gate chan struct{}
}

func (m *submissionMutex) LockContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.once.Do(func() { m.gate = make(chan struct{}, 1) })
	select {
	case <-ctx.Done():
		return ctx.Err()
	case m.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-m.gate
			return err
		}
		return nil
	}
}
func (m *submissionMutex) Lock()   { _ = m.LockContext(context.Background()) }
func (m *submissionMutex) Unlock() { <-m.gate }

type submissionAccess struct {
	post      func(context.Context, *investgo.PostOrderRequest) (*investgo.PostOrderResponse, error)
	portfolio func(context.Context, *pb.PortfolioRequest) (*pb.PortfolioResponse, error)
	positions func(context.Context, *pb.PositionsRequest) (*pb.PositionsResponse, error)
	orders    func(context.Context, *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error)
	book      func(context.Context, *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error)
}

// Uses the existing authenticated connection; creates no account or SDK client.
// WithMax(0) targets the SDK's own retry interceptor, not a similarly named fork.
func newSubmissionAccess(conn grpc.ClientConnInterface, sandbox bool) submissionAccess {
	reads := newEvidenceReads(conn, sandbox)
	md := pb.NewMarketDataServiceClient(conn)
	access := submissionAccess{portfolio: reads.portfolio, positions: reads.positions,
		book: func(ctx context.Context, r *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
			return md.GetOrderBook(ctx, r)
		}}
	post := func(ctx context.Context, r *pb.PostOrderRequest) (*pb.PostOrderResponse, error) {
		if sandbox {
			return pb.NewSandboxServiceClient(conn).PostSandboxOrder(ctx, r, retry.WithMax(0))
		}
		return pb.NewOrdersServiceClient(conn).PostOrder(ctx, r, retry.WithMax(0))
	}
	access.post = func(ctx context.Context, r *investgo.PostOrderRequest) (*investgo.PostOrderResponse, error) {
		request := &pb.PostOrderRequest{Quantity: r.Quantity, Price: r.Price, Direction: r.Direction, AccountId: r.AccountId,
			OrderType: r.OrderType, OrderId: r.OrderId, InstrumentId: r.InstrumentId}
		if !sandbox {
			request.TimeInForce = r.TimeInForce
			request.PriceType = r.PriceType
		}
		response, err := post(ctx, request)
		return &investgo.PostOrderResponse{PostOrderResponse: response}, err
	}
	if sandbox {
		c := pb.NewSandboxServiceClient(conn)
		access.orders = func(ctx context.Context, r *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
			return c.GetSandboxOrders(ctx, r)
		}
	} else {
		c := pb.NewOrdersServiceClient(conn)
		access.orders = func(ctx context.Context, r *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
			return c.GetOrders(ctx, r)
		}
	}
	return access
}

// Read-only pretrade facade: every RPC uses the submission context. No abandoned
// SDK goroutine can later continue from a timed-out read into a mutation.
type submissionView struct {
	*Tinkoff
	ctx      context.Context
	started  time.Time
	snapshot *AccountSnapshot
	quotes   []Quote
}

func submissionRead[T any](v *submissionView, call func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := v.ctx.Err(); err != nil {
		return zero, err
	}
	if err := v.waitRateLimit(v.ctx); err != nil {
		return zero, err
	}
	ctx, cancel := context.WithTimeout(v.ctx, 5*time.Second)
	defer cancel()
	result, err := call(ctx)
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	return result, err
}

func (v *submissionView) portfolioResponse() (*pb.PortfolioResponse, error) {
	if v.submission.portfolio == nil {
		return nil, fmt.Errorf("submission portfolio service unavailable")
	}
	currency := pb.PortfolioRequest_RUB
	response, err := submissionRead(v, func(ctx context.Context) (*pb.PortfolioResponse, error) {
		return v.submission.portfolio(ctx, &pb.PortfolioRequest{AccountId: v.accID, Currency: &currency})
	})
	if err != nil {
		return nil, err
	}
	if response == nil || response.AccountId != v.accID {
		return nil, fmt.Errorf("submission portfolio account mismatch")
	}
	return response, nil
}
func (v *submissionView) Positions() ([]Position, error) {
	response, err := v.portfolioResponse()
	if err != nil {
		return nil, err
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return portfolioPositions(response, v.byFigi)
}
func (v *submissionView) AccountSnapshot() (AccountSnapshot, error) {
	started := time.Now()
	pf, err := v.portfolioResponse()
	if err != nil {
		return AccountSnapshot{}, err
	}
	if v.submission.positions == nil {
		return AccountSnapshot{}, fmt.Errorf("submission cash service unavailable")
	}
	ps, err := submissionRead(v, func(ctx context.Context) (*pb.PositionsResponse, error) {
		return v.submission.positions(ctx, &pb.PositionsRequest{AccountId: v.accID})
	})
	if err != nil {
		return AccountSnapshot{}, err
	}
	v.mu.RLock()
	snapshot, err := decodeAccountSnapshot(pf, ps, v.accID, v.byFigi, started)
	v.mu.RUnlock()
	if err == nil {
		v.snapshot = &snapshot
	}
	return snapshot, err
}
func (v *submissionView) WorkingOrders() ([]Order, error) {
	if v.submission.orders == nil {
		return nil, fmt.Errorf("submission working-order service unavailable")
	}
	response, err := submissionRead(v, func(ctx context.Context) (*pb.GetOrdersResponse, error) {
		return v.submission.orders(ctx, &pb.GetOrdersRequest{AccountId: v.accID})
	})
	if err != nil {
		return nil, err
	}
	return v.workingOrdersFromResponse(&investgo.GetOrdersResponse{GetOrdersResponse: response})
}
func (v *submissionView) Quote(ticker string) (Quote, error) {
	info, err := v.figiFor(ticker)
	if err != nil {
		return Quote{}, err
	}
	if v.submission.book == nil {
		return Quote{}, fmt.Errorf("submission order-book service unavailable")
	}
	response, err := submissionRead(v, func(ctx context.Context) (*pb.GetOrderBookResponse, error) {
		return v.submission.book(ctx, &pb.GetOrderBookRequest{InstrumentId: &info.Figi, Depth: 1})
	})
	if err != nil {
		return Quote{}, err
	}
	if response == nil || response.Figi != info.Figi || response.OrderbookTs == nil || response.OrderbookTs.CheckValid() != nil || len(response.Bids) == 0 || len(response.Asks) == 0 {
		return Quote{}, ErrNoLiveQuote
	}
	quote := Quote{At: response.OrderbookTs.AsTime(), Bid: quotationToFloat(response.Bids[0].GetPrice()), Ask: quotationToFloat(response.Asks[0].GetPrice())}
	if !ValidEntryQuote(quote, time.Now()) {
		return Quote{}, ErrNoLiveQuote
	}
	v.quotes = append(v.quotes, quote)
	return quote, nil
}
func (v *submissionView) validate(now time.Time) error {
	if v.started.IsZero() || now.Before(v.started) || now.Sub(v.started) > AccountSnapshotTTL {
		return fmt.Errorf("submission pretrade observations expired")
	}
	if v.snapshot != nil {
		if err := v.snapshot.Validate(now); err != nil {
			return err
		}
	}
	for _, q := range v.quotes {
		if !ValidEntryQuote(q, now) {
			return fmt.Errorf("submission pretrade quote expired")
		}
	}
	return v.ctx.Err()
}
