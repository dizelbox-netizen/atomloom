package broker

import (
	"context"
	"fmt"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
)

type tradingStatusLookup func(context.Context, *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error)

// TradingAvailableContext reads status without creating or canceling an order.
// It uses the same instrument/order checks as submission and has no time-of-day
// fallback when the API is unavailable.
func (t *Tinkoff) TradingAvailableContext(ctx context.Context, ticker string, market bool) error {
	info, err := t.figiFor(ticker)
	if err != nil {
		return err
	}
	kind := pb.OrderType_ORDER_TYPE_LIMIT
	if market {
		kind = pb.OrderType_ORDER_TYPE_MARKET
	}
	return t.checkTradingStatusContext(ctx, info, kind)
}

func newTradingStatusLookup(conn grpc.ClientConnInterface) tradingStatusLookup {
	client := pb.NewMarketDataServiceClient(conn)
	return func(ctx context.Context, req *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
		return client.GetTradingStatus(ctx, req)
	}
}

// Clock calendars are only strategy filters. Actual instrument availability
// must be obtained again at submission; the same gate applies in SANDBOX.
// Auction/dealer-only execution is unsupported until separately modeled.
func validateTradingStatus(info figiInfo, kind pb.OrderType, status *pb.GetTradingStatusResponse) error {
	if status == nil || info.Figi == "" || status.Figi != info.Figi {
		return fmt.Errorf("instrument trading status unavailable or mismatched")
	}
	if status.TradingStatus != pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_NORMAL_TRADING {
		return fmt.Errorf("instrument is outside normal trading: %s", status.TradingStatus.String())
	}
	if !status.ApiTradeAvailableFlag || status.OnlyBestPrice {
		return fmt.Errorf("instrument API trading unavailable for this order type")
	}
	switch kind {
	case pb.OrderType_ORDER_TYPE_LIMIT:
		if !status.LimitOrderAvailableFlag {
			return fmt.Errorf("instrument limit orders unavailable")
		}
	case pb.OrderType_ORDER_TYPE_MARKET:
		if !status.MarketOrderAvailableFlag {
			return fmt.Errorf("instrument market orders unavailable")
		}
	default:
		return fmt.Errorf("unsupported order type")
	}
	return nil
}

// Read failure precedes PostOrder and is a definite local refusal. It never
// marks an order as submitted and never retries a mutation.
func (t *Tinkoff) checkTradingStatus(info figiInfo, kind pb.OrderType) error {
	return t.checkTradingStatusContext(context.Background(), info, kind)
}

func (t *Tinkoff) checkTradingStatusContext(parent context.Context, info figiInfo, kind pb.OrderType) error {
	if t == nil || t.lookupTradingStatus == nil {
		return fmt.Errorf("instrument trading-status service unavailable")
	}
	ctx, cancel, err := t.operationContextWithin(parent, 5*time.Second)
	if err != nil {
		return err
	}
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := t.waitRateLimit(ctx); err != nil {
		return err
	}
	response, err := t.lookupTradingStatus(ctx, &pb.GetTradingStatusRequest{InstrumentId: &info.Figi})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("fresh instrument trading status unavailable")
	}
	return validateTradingStatus(info, kind, response)
}
