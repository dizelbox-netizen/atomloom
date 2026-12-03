package broker

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func normalTradingStatus() *pb.GetTradingStatusResponse {
	return &pb.GetTradingStatusResponse{Figi: "test", TradingStatus: pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_NORMAL_TRADING, ApiTradeAvailableFlag: true, LimitOrderAvailableFlag: true, MarketOrderAvailableFlag: true}
}

func TestTradingStatusRejectsAllUnsupportedExchangeRegimes(t *testing.T) {
	for code := int32(0); code <= 17; code++ {
		s := normalTradingStatus()
		s.TradingStatus = pb.SecurityTradingStatus(code)
		for _, kind := range []pb.OrderType{pb.OrderType_ORDER_TYPE_LIMIT, pb.OrderType_ORDER_TYPE_MARKET} {
			err := validateTradingStatus(figiInfo{Figi: "test"}, kind, s)
			if (err == nil) != (code == 5) {
				t.Fatalf("status %d: %v", code, err)
			}
		}
	}
}

func TestTradingStatusUsesInstrumentAndOrderAvailability(t *testing.T) {
	for _, failure := range []string{"nil", "other instrument", "API disabled", "limit unavailable", "market unavailable", "bestprice only", "unsupported type"} {
		s := normalTradingStatus()
		kind := pb.OrderType_ORDER_TYPE_LIMIT
		switch failure {
		case "nil":
			s = nil
		case "other instrument":
			s.Figi = "other"
		case "API disabled":
			s.ApiTradeAvailableFlag = false
		case "limit unavailable":
			s.LimitOrderAvailableFlag = false
		case "market unavailable":
			s.MarketOrderAvailableFlag = false
			kind = pb.OrderType_ORDER_TYPE_MARKET
		case "bestprice only":
			s.OnlyBestPrice = true
		case "unsupported type":
			kind = pb.OrderType_ORDER_TYPE_UNSPECIFIED
		}
		if err := validateTradingStatus(figiInfo{Figi: "test"}, kind, s); err == nil {
			t.Fatal("missing refusal:", failure)
		}
	}
}

func TestTradingStatusFreshLookupHasDeadlineAndNoCachedFallback(t *testing.T) {
	calls := 0
	b := &Tinkoff{lookupTradingStatus: func(ctx context.Context, r *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
		calls++
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) > 5*time.Second || r.GetInstrumentId() != "test" {
			t.Fatal("unbounded or wrong lookup")
		}
		if calls > 1 {
			return nil, errors.New("unavailable")
		}
		return normalTradingStatus(), nil
	}}
	if err := b.checkTradingStatus(figiInfo{Figi: "test"}, pb.OrderType_ORDER_TYPE_LIMIT); err != nil {
		t.Fatal(err)
	}
	if err := b.checkTradingStatus(figiInfo{Figi: "test"}, pb.OrderType_ORDER_TYPE_LIMIT); err == nil || calls != 2 {
		t.Fatal("previous success substituted for fresh status")
	}
	if err := (&Tinkoff{}).checkTradingStatus(figiInfo{Figi: "test"}, pb.OrderType_ORDER_TYPE_LIMIT); err == nil {
		t.Fatal("absent service accepted")
	}
}

func TestBrokerTradingAvailabilityUsesTickerAndOrderType(t *testing.T) {
	status := normalTradingStatus()
	status.LimitOrderAvailableFlag = false
	calls := 0
	b := &Tinkoff{
		figis: map[string]figiInfo{"SBER": {Figi: "test", Lot: 10}},
		lookupTradingStatus: func(ctx context.Context, request *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
			calls++
			if request.GetInstrumentId() != "test" {
				t.Fatal("wrong instrument", request)
			}
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 5*time.Second {
				t.Fatal("unbounded availability request")
			}
			return status, nil
		},
	}
	if err := b.TradingAvailableContext(context.Background(), "SBER", false); err == nil {
		t.Fatal("unavailable limit order accepted")
	}
	if err := b.TradingAvailableContext(context.Background(), "SBER", true); err != nil {
		t.Fatal(err)
	}
	if err := b.TradingAvailableContext(context.Background(), "OTHER", true); err == nil || calls != 2 {
		t.Fatal("missing ticker reached the status service", err, calls)
	}
}

func TestBrokerTradingAvailabilityRechecksAfterSuccess(t *testing.T) {
	calls := 0
	b := &Tinkoff{figis: map[string]figiInfo{"SBER": {Figi: "test"}}}
	b.lookupTradingStatus = func(context.Context, *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
		calls++
		status := normalTradingStatus()
		if calls == 2 {
			status.TradingStatus = pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_CLOSING_AUCTION
		}
		if calls == 3 {
			return nil, errors.New("unavailable")
		}
		return status, nil
	}
	if err := b.TradingAvailableContext(context.Background(), "SBER", false); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := b.TradingAvailableContext(context.Background(), "SBER", false); err == nil {
			t.Fatal("old availability replaced a fresh refusal")
		}
	}
	if calls != 3 {
		t.Fatal("fresh requests missing", calls)
	}
}

func TestBrokerTradingAvailabilityHonorsCancellationAndMissingService(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := &Tinkoff{figis: map[string]figiInfo{"SBER": {Figi: "test"}},
		lookupTradingStatus: func(context.Context, *pb.GetTradingStatusRequest) (*pb.GetTradingStatusResponse, error) {
			t.Fatal("canceled request reached transport")
			return nil, nil
		}}
	if err := b.TradingAvailableContext(ctx, "SBER", false); err == nil {
		t.Fatal("canceled availability accepted")
	}
	b.lookupTradingStatus = nil
	if err := b.TradingAvailableContext(context.Background(), "SBER", false); err == nil {
		t.Fatal("missing service accepted")
	}
	var missing *Tinkoff
	if err := missing.TradingAvailableContext(context.Background(), "SBER", false); err == nil {
		t.Fatal("missing broker accepted")
	}
}
