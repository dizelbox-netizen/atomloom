package broker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Optional extensions keep legacy replay/test brokers source-compatible.
type ContextPositionBroker interface {
	PositionsContext(context.Context) ([]Position, error)
}
type ContextBalanceBroker interface {
	BalanceContext(context.Context) (float64, error)
}
type ContextQuoteBroker interface {
	QuoteContext(context.Context, string) (Quote, error)
}
type ContextWorkingOrderBroker interface {
	WorkingOrdersContext(context.Context) ([]Order, error)
}
type ContextAccountSnapshotter interface {
	AccountSnapshotContext(context.Context) (AccountSnapshot, error)
}

// Compatibility calls remain synchronous: never abandon a legacy goroutine.
// Native adapters interrupt their actual RPCs. An already-running legacy call
// cannot be interrupted; its late result cannot become execution evidence.
func checkedRead[T any](ctx context.Context, call func() (T, error)) (T, error) {
	var zero T
	if ctx == nil {
		return zero, fmt.Errorf("read context required")
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	value, err := call()
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	return value, err
}

func ReadPositions(ctx context.Context, b Broker) ([]Position, error) {
	return checkedRead(ctx, func() ([]Position, error) {
		if b == nil {
			return nil, fmt.Errorf("broker disconnected")
		}
		if native, ok := b.(ContextPositionBroker); ok {
			return native.PositionsContext(ctx)
		}
		return b.Positions()
	})
}
func ReadBalance(ctx context.Context, b Broker) (float64, error) {
	return checkedRead(ctx, func() (float64, error) {
		if b == nil {
			return 0, fmt.Errorf("broker disconnected")
		}
		if native, ok := b.(ContextBalanceBroker); ok {
			return native.BalanceContext(ctx)
		}
		return b.Balance()
	})
}
func ReadQuote(ctx context.Context, b Broker, ticker string) (Quote, error) {
	return checkedRead(ctx, func() (Quote, error) {
		if b == nil {
			return Quote{}, fmt.Errorf("broker disconnected")
		}
		if native, ok := b.(ContextQuoteBroker); ok {
			return native.QuoteContext(ctx, ticker)
		}
		return b.Quote(ticker)
	})
}
func ReadWorkingOrders(ctx context.Context, b Broker) ([]Order, error) {
	return checkedRead(ctx, func() ([]Order, error) {
		if b == nil {
			return nil, fmt.Errorf("broker disconnected")
		}
		if native, ok := b.(ContextWorkingOrderBroker); ok {
			return native.WorkingOrdersContext(ctx)
		}
		return b.WorkingOrders()
	})
}
func ReadAccountSnapshotContext(ctx context.Context, b Broker) (AccountSnapshot, error) {
	return checkedRead(ctx, func() (AccountSnapshot, error) {
		if b == nil {
			return AccountSnapshot{}, fmt.Errorf("broker disconnected")
		}
		if native, ok := b.(ContextAccountSnapshotter); ok {
			s, err := native.AccountSnapshotContext(ctx)
			if err != nil {
				return AccountSnapshot{}, err
			}
			if err := s.Validate(time.Now()); err != nil {
				return AccountSnapshot{}, err
			}
			return s.Clone(), nil
		}
		return ReadAccountSnapshot(b)
	})
}

type brokerReadAccess struct {
	accounts func(context.Context, *pb.GetAccountsRequest) (*pb.GetAccountsResponse, error)
	orders   func(context.Context, *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error)
	book     func(context.Context, *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error)
	share    func(context.Context, *pb.InstrumentRequest) (*pb.ShareResponse, error)
	candles  func(context.Context, *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error)
}

func newBrokerReadAccess(conn grpc.ClientConnInterface, sandbox bool) brokerReadAccess {
	md := pb.NewMarketDataServiceClient(conn)
	instruments := pb.NewInstrumentsServiceClient(conn)
	reads := brokerReadAccess{
		book: func(ctx context.Context, r *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
			return md.GetOrderBook(ctx, r)
		},
		share: func(ctx context.Context, r *pb.InstrumentRequest) (*pb.ShareResponse, error) {
			return instruments.ShareBy(ctx, r)
		},
		candles: func(ctx context.Context, r *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
			return md.GetCandles(ctx, r)
		},
	}
	if sandbox {
		c := pb.NewSandboxServiceClient(conn)
		reads.accounts = func(ctx context.Context, r *pb.GetAccountsRequest) (*pb.GetAccountsResponse, error) {
			return c.GetSandboxAccounts(ctx, r)
		}
		reads.orders = func(ctx context.Context, r *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
			return c.GetSandboxOrders(ctx, r)
		}
	} else {
		users := pb.NewUsersServiceClient(conn)
		orders := pb.NewOrdersServiceClient(conn)
		reads.accounts = func(ctx context.Context, r *pb.GetAccountsRequest) (*pb.GetAccountsResponse, error) {
			return users.GetAccounts(ctx, r)
		}
		reads.orders = func(ctx context.Context, r *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
			return orders.GetOrders(ctx, r)
		}
	}
	return reads
}

type nativeAccountOperations struct{ reads evidenceReads }

func (a nativeAccountOperations) GetPortfolioContext(ctx context.Context, id string, currency pb.PortfolioRequest_CurrencyRequest) (*investgo.PortfolioResponse, error) {
	response, err := a.reads.portfolio(ctx, &pb.PortfolioRequest{AccountId: id, Currency: &currency})
	return &investgo.PortfolioResponse{PortfolioResponse: response}, err
}
func (a nativeAccountOperations) GetPositionsContext(ctx context.Context, id string) (*investgo.PositionsResponse, error) {
	response, err := a.reads.positions(ctx, &pb.PositionsRequest{AccountId: id})
	return &investgo.PositionsResponse{PositionsResponse: response}, err
}

// The timeout includes the limiter. Parent and connection shutdown cancel the
// actual generated RPC, not just a local wait. No SDK goroutine is abandoned.
func (t *Tinkoff) operationContext(parent context.Context) (context.Context, context.CancelFunc, error) {
	return t.operationContextWithin(parent, sdkCallTimeout)
}

func (t *Tinkoff) operationContextWithin(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc, error) {
	if t == nil || parent == nil {
		return nil, nil, fmt.Errorf("connected broker and read context required")
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	stop := func() bool { return false }
	if t.lifetime != nil {
		if err := t.lifetime.Err(); err != nil {
			cancel()
			return nil, nil, err
		}
		stop = context.AfterFunc(t.lifetime, cancel)
	}
	cleanup := func() { stop(); cancel() }
	if err := ctx.Err(); err != nil {
		cleanup()
		return nil, nil, err
	}
	return ctx, cleanup, nil
}
func brokerRead[T any](t *Tinkoff, parent context.Context, call func(context.Context) (T, error)) (T, error) {
	return brokerReadLimited(t, parent, false, call)
}

// Only historical/display market reads use the lower-priority path. All
// account/order/status/submission preflight reads retain the normal priority.
func brokerMarketRead[T any](t *Tinkoff, parent context.Context, call func(context.Context) (T, error)) (T, error) {
	return brokerReadLimited(t, parent, true, call)
}

func brokerReadLimited[T any](t *Tinkoff, parent context.Context, background bool, call func(context.Context) (T, error)) (T, error) {
	var zero T
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return zero, err
	}
	defer cancel()
	wait := t.waitRateLimit
	if background && t.limiter != nil {
		wait = t.limiter.WaitBackground
	}
	if err := wait(ctx); err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	result, err := call(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return zero, ctxErr
	}
	// gRPC can report expiry before the local context timer publishes it.
	if status.Code(err) == codes.DeadlineExceeded {
		return zero, errors.Join(context.DeadlineExceeded, err)
	}
	return result, err
}

func (t *Tinkoff) AccountsContext(ctx context.Context) ([]Account, error) {
	if t == nil || t.reads.accounts == nil {
		return nil, fmt.Errorf("account-list service unavailable")
	}
	response, err := brokerRead(t, ctx, func(ctx context.Context) (*pb.GetAccountsResponse, error) {
		return t.reads.accounts(ctx, &pb.GetAccountsRequest{})
	})
	if err != nil {
		return nil, err
	}
	if response == nil {
		return nil, fmt.Errorf("account list unavailable")
	}
	result := []Account{}
	seen := map[string]bool{}
	for _, a := range response.Accounts {
		if a == nil || a.Id == "" || seen[a.Id] {
			return nil, fmt.Errorf("invalid or duplicate account response")
		}
		if _, known := pb.AccountStatus_name[int32(a.Status)]; !known || a.Status == pb.AccountStatus_ACCOUNT_STATUS_UNSPECIFIED {
			return nil, fmt.Errorf("unknown account status")
		}
		seen[a.Id] = true
		if a.Status == pb.AccountStatus_ACCOUNT_STATUS_OPEN {
			result = append(result, Account{ID: a.Id, Name: a.Name})
		}
	}
	return result, nil
}
func (t *Tinkoff) portfolioContext(ctx context.Context) (*investgo.PortfolioResponse, error) {
	if t == nil || t.operations == nil || t.accID == "" {
		return nil, fmt.Errorf("account portfolio service unavailable")
	}
	response, err := brokerRead(t, ctx, func(ctx context.Context) (*investgo.PortfolioResponse, error) {
		return t.operations.GetPortfolioContext(ctx, t.accID, pb.PortfolioRequest_RUB)
	})
	if err != nil {
		return nil, err
	}
	if response == nil || response.PortfolioResponse == nil || response.AccountId != t.accID {
		return nil, fmt.Errorf("portfolio account mismatch or missing response")
	}
	return response, nil
}
func (t *Tinkoff) cashPositionsContext(ctx context.Context) (*investgo.PositionsResponse, error) {
	if t == nil || t.operations == nil || t.accID == "" {
		return nil, fmt.Errorf("account cash-limits service unavailable")
	}
	return brokerRead(t, ctx, func(ctx context.Context) (*investgo.PositionsResponse, error) {
		return t.operations.GetPositionsContext(ctx, t.accID)
	})
}
func (t *Tinkoff) PositionsContext(parent context.Context) ([]Position, error) {
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return nil, err
	}
	defer cancel()
	pf, err := t.portfolioContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := t.ensurePortfolioReferences(ctx, pf.PortfolioResponse); err != nil {
		return nil, err
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return portfolioPositions(pf.PortfolioResponse, t.byFigi)
}
func (t *Tinkoff) BalanceContext(ctx context.Context) (float64, error) {
	ps, err := t.cashPositionsContext(ctx)
	if err != nil {
		return 0, err
	}
	if ps == nil {
		return 0, fmt.Errorf("empty cash-limits response")
	}
	cash, blocked, err := rubCash(ps.PositionsResponse, t.accID)
	if err != nil {
		return 0, err
	}
	return math.Max(0, cash-blocked), nil
}
func (t *Tinkoff) AccountSnapshotContext(parent context.Context) (AccountSnapshot, error) {
	// Both account responses must arrive within one observation window.
	// Stop a slow RPC once the resulting snapshot could no longer be used.
	started := time.Now()
	ctx, cancel, err := t.operationContextWithin(parent, AccountSnapshotTTL)
	if err != nil {
		return AccountSnapshot{}, err
	}
	defer cancel()
	pf, err := t.portfolioContext(ctx)
	if err != nil {
		return AccountSnapshot{}, err
	}
	ps, err := t.cashPositionsContext(ctx)
	if err != nil {
		return AccountSnapshot{}, err
	}
	if ps == nil {
		return AccountSnapshot{}, fmt.Errorf("empty broker limits response")
	}
	if err := t.ensurePortfolioReferences(ctx, pf.PortfolioResponse); err != nil {
		return AccountSnapshot{}, err
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return decodeAccountSnapshot(pf.PortfolioResponse, ps.PositionsResponse, t.accID, t.byFigi, started)
}
func (t *Tinkoff) WorkingOrdersContext(parent context.Context) ([]Order, error) {
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return nil, err
	}
	defer cancel()
	if t == nil || t.accID == "" || t.reads.orders == nil {
		return nil, fmt.Errorf("working-order service unavailable")
	}
	response, err := brokerRead(t, ctx, func(ctx context.Context) (*pb.GetOrdersResponse, error) {
		return t.reads.orders(ctx, &pb.GetOrdersRequest{AccountId: t.accID})
	})
	if err != nil {
		return nil, err
	}
	if response != nil {
		for _, order := range response.Orders {
			if order == nil {
				return nil, fmt.Errorf("missing broker working-order member")
			}
			if err := t.ensureHoldingReference(ctx, order.Figi); err != nil {
				return nil, err
			}
		}
	}
	return t.workingOrdersFromResponse(&investgo.GetOrdersResponse{GetOrdersResponse: response})
}
func (t *Tinkoff) QuoteContext(ctx context.Context, ticker string) (Quote, error) {
	info, err := t.instrumentInfoContext(ctx, ticker, false, false)
	if err != nil {
		return Quote{}, ErrNoLiveQuote
	}
	return t.readBookQuote(ctx, ticker, info, true)
}

type depthOneBookRead struct {
	request             *pb.GetOrderBookRequest
	response            *pb.GetOrderBookResponse
	requested, received time.Time
}

func (t *Tinkoff) readDepthOneBook(ctx context.Context, figi string, background bool) (depthOneBookRead, error) {
	if t.reads.book == nil {
		return depthOneBookRead{}, ErrNoLiveQuote
	}
	read := depthOneBookRead{request: &pb.GetOrderBookRequest{InstrumentId: &figi, Depth: 1}}
	response, err := brokerReadLimited(t, ctx, background, func(ctx context.Context) (*pb.GetOrderBookResponse, error) {
		read.requested = time.Now()
		response, err := t.reads.book(ctx, read.request)
		read.received = time.Now()
		if deadline, ok := ctx.Deadline(); ok && !read.received.Before(deadline) {
			return nil, context.DeadlineExceeded
		}
		return response, err
	})
	if err != nil {
		return depthOneBookRead{}, errors.Join(ErrNoLiveQuote, err)
	}
	if response == nil || response.Figi != figi {
		return depthOneBookRead{}, ErrNoLiveQuote
	}
	read.response = response
	return read, nil
}

func (t *Tinkoff) readBookQuote(ctx context.Context, ticker string, info figiInfo, background bool) (Quote, error) {
	read, err := t.readDepthOneBook(ctx, info.Figi, background)
	if err != nil {
		return Quote{}, err
	}
	response := read.response
	if response.OrderbookTs == nil || response.OrderbookTs.CheckValid() != nil || len(response.Bids) == 0 || len(response.Asks) == 0 {
		return Quote{}, ErrNoLiveQuote
	}
	bid, ask := response.Bids[0], response.Asks[0]
	if !healthQuotation(bid.GetPrice()) || !healthQuotation(ask.GetPrice()) {
		return Quote{}, ErrNoLiveQuote
	}
	q := Quote{At: response.OrderbookTs.AsTime(), Bid: quotationToFloat(bid.Price), Ask: quotationToFloat(ask.Price)}
	if q.Ask < q.Bid {
		return Quote{}, ErrNoLiveQuote
	}
	q.Book = &TopOfBook{Ticker: ticker, FIGI: response.Figi, InstrumentUID: response.InstrumentUid,
		LotSize: info.Lot, Depth: response.Depth, BidLevels: len(response.Bids), AskLevels: len(response.Asks),
		BidLots: bid.Quantity, AskLots: ask.Quantity, RequestedAt: read.requested.UTC(), ReceivedAt: read.received.UTC()}
	return q, nil
}

var _ ContextPositionBroker = (*Tinkoff)(nil)
var _ ContextBalanceBroker = (*Tinkoff)(nil)
var _ ContextQuoteBroker = (*Tinkoff)(nil)
var _ ContextWorkingOrderBroker = (*Tinkoff)(nil)
var _ ContextAccountSnapshotter = (*Tinkoff)(nil)
