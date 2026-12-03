package broker

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Generated RPC methods execute through this transport. Unrecognised or write
// calls fail the scenario; no SDK connection, credential or real account exists.
type healthFixture struct {
	methods []string
	mode    string
	mutate  func(string, proto.Message)
}

func (f *healthFixture) Invoke(ctx context.Context, method string, request, reply any, _ ...grpc.CallOption) error {
	f.methods = append(f.methods, method)
	if !healthReadMethod(method) {
		return errors.New("forbidden RPC")
	}
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > 5*time.Second {
		return errors.New("missing five-second deadline")
	}
	if f.mode == "outage" {
		return errors.New("private token=fixture-secret metadata")
	}
	if f.mode == "cancel" {
		<-ctx.Done()
		return ctx.Err()
	}
	var value proto.Message
	switch r := request.(type) {
	case *pb.GetAccountsRequest:
		value = &pb.GetAccountsResponse{Accounts: []*pb.Account{{Id: "fixture", Status: pb.AccountStatus_ACCOUNT_STATUS_OPEN}}}
	case *pb.InstrumentRequest:
		if r.IdType != pb.InstrumentIdType_INSTRUMENT_ID_TYPE_TICKER || r.GetClassCode() != "TQBR" {
			return errors.New("wrong instrument lookup")
		}
		value = &pb.ShareResponse{Instrument: &pb.Share{Ticker: r.Id, ClassCode: "TQBR", Figi: "figi-" + r.Id, Currency: "rub", Lot: 10, MinPriceIncrement: &pb.Quotation{Nano: 10_000_000}}}
	case *pb.PortfolioRequest:
		if r.AccountId != "fixture" || r.GetCurrency() != pb.PortfolioRequest_RUB {
			return errors.New("wrong portfolio scope")
		}
		value = &pb.PortfolioResponse{AccountId: "fixture", TotalAmountPortfolio: &pb.MoneyValue{Currency: "rub", Units: 1000}}
	case *pb.PositionsRequest:
		if r.AccountId != "fixture" {
			return errors.New("wrong limits scope")
		}
		value = &pb.PositionsResponse{Money: []*pb.MoneyValue{{Currency: "rub", Units: 1000}}}
	case *pb.GetOrdersRequest:
		if r.AccountId != "fixture" {
			return errors.New("wrong order scope")
		}
		value = &pb.GetOrdersResponse{}
	case *pb.GetOrderBookRequest:
		if r.Depth != 1 || r.GetInstrumentId() == "" {
			return errors.New("wrong L1 request")
		}
		value = &pb.GetOrderBookResponse{Figi: r.GetInstrumentId(), Depth: 1, OrderbookTs: timestamppb.Now(),
			Bids: []*pb.Order{{Price: &pb.Quotation{Units: 100}, Quantity: 7}}, Asks: []*pb.Order{{Price: &pb.Quotation{Units: 100, Nano: 100_000_000}, Quantity: 5}}}
	case *pb.GetTradingStatusRequest:
		value = &pb.GetTradingStatusResponse{Figi: r.GetInstrumentId(), TradingStatus: pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_NORMAL_TRADING,
			ApiTradeAvailableFlag: true, LimitOrderAvailableFlag: true}
	default:
		return errors.New("unexpected request")
	}
	if f.mutate != nil {
		f.mutate(method, value)
	}
	proto.Merge(reply.(proto.Message), value)
	return ctx.Err()
}

func (*healthFixture) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("stream forbidden")
}

func healthClient(f *healthFixture) *EvidenceClient {
	return &EvidenceClient{reader: &Tinkoff{accID: "fixture", sandbox: true}, conn: f}
}

func TestSandboxHealthUsesGeneratedSandboxReadsAndNeverAuthorizesTrading(t *testing.T) {
	f := &healthFixture{}
	refs := []Ref{{"SBER", "SBER"}, {"GAZP", "GAZP"}, {"LKOH", "LKOH"}}
	r, err := healthClient(f).ReadSandboxHealth(context.Background(), refs)
	if err != nil || !r.ChecksPassed || r.Failure != "" || !r.ReadOnly || r.Decision != "NO_TRADE" ||
		r.ExecutionAuthorized || r.LiveApproved || r.AtomicSnapshot || len(r.Documents) != 13 || len(f.methods) != 13 ||
		r.Account == nil || r.Account.AvailableCash != 1000 || len(r.Instruments) != 3 || !r.FinishedAt.After(r.StartedAt) {
		t.Fatalf("bad observation: %+v %v", r, err)
	}
	for _, doc := range r.Documents {
		if !healthReadMethod(doc.Kind) || len(doc.Response) == 0 || doc.ReceivedAt.Before(doc.RequestedAt) {
			t.Fatal("missing or unsafe GET evidence", doc)
		}
	}
	if r.Instruments[0].Lot != 10 || r.Instruments[0].Tick != .01 || r.Instruments[0].BidLots != 7 || r.Instruments[0].AskLots != 5 {
		t.Fatal("instrument units changed", r.Instruments[0])
	}
}

func TestSandboxHealthReportsExistingPositionAndPartialOrderInShares(t *testing.T) {
	f := &healthFixture{mutate: func(_ string, p proto.Message) {
		switch r := p.(type) {
		case *pb.PortfolioResponse:
			r.TotalAmountPortfolio.Units = 3020
			r.Positions = []*pb.PortfolioPosition{{Figi: "figi-SBER", InstrumentType: "share", Quantity: &pb.Quotation{Units: 20},
				AveragePositionPrice: &pb.MoneyValue{Currency: "rub", Units: 100}}}
		case *pb.PositionsResponse:
			r.Blocked = []*pb.MoneyValue{{Currency: "rub", Units: 100}}
			r.Securities = []*pb.PositionsSecurities{{Figi: "figi-SBER", Balance: 10, Blocked: 10}}
		case *pb.GetOrdersResponse:
			r.Orders = []*pb.OrderState{{OrderId: "existing-order", Figi: "figi-SBER", LotsRequested: 3, LotsExecuted: 1,
				Direction: pb.OrderDirection_ORDER_DIRECTION_BUY, ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL,
				InitialSecurityPrice: &pb.MoneyValue{Currency: "rub", Units: 101}, ExecutedOrderPrice: &pb.MoneyValue{Currency: "rub", Units: 1000}}}
		}
	}}
	r, err := healthClient(f).ReadSandboxHealth(context.Background(), []Ref{{"SBER", "SBER"}})
	if err != nil || !r.ChecksPassed || r.Account.Equity != 3020 || r.Account.AvailableCash != 900 ||
		len(r.Account.Positions) != 1 || r.Account.Positions[0].Qty != 20 || len(r.WorkingOrders) != 1 {
		t.Fatal("account or existing orders lost", r, err)
	}
	o := r.WorkingOrders[0]
	if o.Shares != 30 || o.FilledShares != 10 || o.FilledPrice != 100 || o.Status != StatusPartial || o.Commission != nil {
		t.Fatal("lot conversion, cumulative fill or unknown fee changed", o)
	}
}

// The same generated clients also cross a real in-memory gRPC connection,
// exercising protobuf encoding, method routing and propagated deadlines.
func TestSandboxHealthGRPCWireReadOnlyObservation(t *testing.T) {
	f := &healthFixture{}
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, request any, info *grpc.UnaryServerInfo, _ grpc.UnaryHandler) (any, error) {
		var reply proto.Message
		switch request.(type) {
		case *pb.GetAccountsRequest:
			reply = &pb.GetAccountsResponse{}
		case *pb.InstrumentRequest:
			reply = &pb.ShareResponse{}
		case *pb.PortfolioRequest:
			reply = &pb.PortfolioResponse{}
		case *pb.PositionsRequest:
			reply = &pb.PositionsResponse{}
		case *pb.GetOrdersRequest:
			reply = &pb.GetOrdersResponse{}
		case *pb.GetOrderBookRequest:
			reply = &pb.GetOrderBookResponse{}
		case *pb.GetTradingStatusRequest:
			reply = &pb.GetTradingStatusResponse{}
		default:
			return nil, errors.New("mutation or unknown request denied")
		}
		return reply, f.Invoke(ctx, info.FullMethod, request, reply)
	}))
	pb.RegisterSandboxServiceServer(server, &pb.UnimplementedSandboxServiceServer{})
	pb.RegisterMarketDataServiceServer(server, &pb.UnimplementedMarketDataServiceServer{})
	pb.RegisterInstrumentsServiceServer(server, &pb.UnimplementedInstrumentsServiceServer{})
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := grpc.DialContext(ctx, "bufnet", grpc.WithBlock(), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := &EvidenceClient{reader: &Tinkoff{accID: "fixture", sandbox: true}, conn: conn}
	r, err := c.ReadSandboxHealth(ctx, []Ref{{"SBER", "SBER"}, {"GAZP", "GAZP"}})
	if err != nil || !r.ChecksPassed || len(r.Documents) != 10 || len(f.methods) != 10 || r.ExecutionAuthorized {
		t.Fatal("wire observation failed", r, err)
	}
}

func TestSandboxHealthRefusesProductionNilCancelledOrInvalidSelectionBeforeRPC(t *testing.T) {
	for _, endpoint := range []string{EndpointProd, "unknown"} {
		if _, err := NewSandboxEvidenceClient(nil, EvidenceConfig{Token: "fixture", AccountID: "fixture", Endpoint: endpoint}); err == nil {
			t.Fatal("production accepted")
		}
	}
	for _, name := range []string{"nil client", "no transport", "production", "no account", "nil context", "cancel", "no tickers", "too many", "duplicate", "alias duplicate", "bad ticker"} {
		t.Run(name, func(t *testing.T) {
			f := &healthFixture{}
			c := healthClient(f)
			ctx := context.Background()
			refs := []Ref{{"SBER", "SBER"}}
			switch name {
			case "nil client":
				c = nil
			case "no transport":
				c.conn = nil
			case "production":
				c.reader.sandbox = false
			case "no account":
				c.reader.accID = ""
			case "nil context":
				ctx = nil
			case "cancel":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			case "no tickers":
				refs = nil
			case "too many":
				refs = append(refs, Ref{"A", "A"}, Ref{"B", "B"}, Ref{"C", "C"})
			case "duplicate":
				refs = append(refs, refs[0])
			case "alias duplicate":
				refs = append(refs, Ref{"OTHER", "SBER"})
			case "bad ticker":
				refs[0].Ticker = " SBER"
			}
			r, err := c.ReadSandboxHealth(ctx, refs)
			if err == nil || r.ChecksPassed || len(f.methods) != 0 || r.Decision != "NO_TRADE" {
				t.Fatal("unsafe preflight", r, err, f.methods)
			}
		})
	}
}

func TestSandboxHealthRejectsUncertainAccountBookOrMarketState(t *testing.T) {
	cases := map[string]func(proto.Message){
		"closed_account": func(p proto.Message) {
			if r, ok := p.(*pb.GetAccountsResponse); ok {
				r.Accounts[0].Status = pb.AccountStatus_ACCOUNT_STATUS_CLOSED
			}
		},
		"wrong_account": func(p proto.Message) {
			if r, ok := p.(*pb.PortfolioResponse); ok {
				r.AccountId = "other"
			}
		},
		"loading_limits": func(p proto.Message) {
			if r, ok := p.(*pb.PositionsResponse); ok {
				r.LimitsLoadingInProgress = true
			}
		},
		"zero_cash": func(p proto.Message) {
			if r, ok := p.(*pb.PositionsResponse); ok {
				r.Money[0].Units = 0
			}
		},
		"zero_equity": func(p proto.Message) {
			if r, ok := p.(*pb.PortfolioResponse); ok {
				r.TotalAmountPortfolio.Units = 0
			}
		},
		"unknown_holding": func(p proto.Message) {
			if r, ok := p.(*pb.PortfolioResponse); ok {
				r.Positions = []*pb.PortfolioPosition{{Figi: "unselected", InstrumentType: "share", Quantity: &pb.Quotation{Units: 1}, AveragePositionPrice: &pb.MoneyValue{Currency: "rub", Units: 10}}}
			}
		},
		"unknown_order": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrdersResponse); ok {
				r.Orders = []*pb.OrderState{{OrderId: "unknown", Figi: "unselected"}}
			}
		},
		"bad_lot": func(p proto.Message) {
			if r, ok := p.(*pb.ShareResponse); ok {
				r.Instrument.Lot = 0
			}
		},
		"bad_tick": func(p proto.Message) {
			if r, ok := p.(*pb.ShareResponse); ok {
				r.Instrument.MinPriceIncrement.Nano = 1e9
			}
		},
		"wrong_ticker": func(p proto.Message) {
			if r, ok := p.(*pb.ShareResponse); ok {
				r.Instrument.Ticker = "OTHER"
			}
		},
		"wrong_board": func(p proto.Message) {
			if r, ok := p.(*pb.ShareResponse); ok {
				r.Instrument.ClassCode = "OTHER"
			}
		},
		"foreign_currency": func(p proto.Message) {
			if r, ok := p.(*pb.ShareResponse); ok {
				r.Instrument.Currency = "usd"
			}
		},
		"stale_quote": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.OrderbookTs = timestamppb.New(time.Now().Add(-EntryQuoteTTL - time.Second))
			}
		},
		"future_quote": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.OrderbookTs = timestamppb.New(time.Now().Add(time.Minute))
			}
		},
		"missing_timestamp": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.OrderbookTs = nil
			}
		},
		"wrong_book_depth": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.Depth = 2
			}
		},
		"zero_liquidity": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.Asks[0].Quantity = 0
			}
		},
		"empty_book": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.Bids = nil
			}
		},
		"crossed_book": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.Asks[0].Price.Units = 99
			}
		},
		"excess_spread": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.Asks[0].Price.Units = 104
			}
		},
		"wrong_book": func(p proto.Message) {
			if r, ok := p.(*pb.GetOrderBookResponse); ok {
				r.Figi = "other"
			}
		},
		"auction": func(p proto.Message) {
			if r, ok := p.(*pb.GetTradingStatusResponse); ok {
				r.TradingStatus = pb.SecurityTradingStatus_SECURITY_TRADING_STATUS_CLOSING_AUCTION
			}
		},
		"halted_api": func(p proto.Message) {
			if r, ok := p.(*pb.GetTradingStatusResponse); ok {
				r.ApiTradeAvailableFlag = false
			}
		},
		"limit_disabled": func(p proto.Message) {
			if r, ok := p.(*pb.GetTradingStatusResponse); ok {
				r.LimitOrderAvailableFlag = false
			}
		},
		"wrong_status": func(p proto.Message) {
			if r, ok := p.(*pb.GetTradingStatusResponse); ok {
				r.Figi = "other"
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := &healthFixture{mutate: func(_ string, p proto.Message) { mutate(p) }}
			r, err := healthClient(f).ReadSandboxHealth(context.Background(), []Ref{{"SBER", "SBER"}})
			if err == nil || r.ChecksPassed || r.Failure == "" || r.ExecutionAuthorized || len(r.Documents) == 0 {
				t.Fatal("uncertain state passed", r, err)
			}
		})
	}
}

func TestSandboxHealthRetainsPartialEvidenceAndRedactsErrors(t *testing.T) {
	f := &healthFixture{mode: "outage"}
	r, err := healthClient(f).ReadSandboxHealth(context.Background(), []Ref{{"SBER", "SBER"}})
	raw, _ := json.Marshal(r)
	if err == nil || strings.Contains(err.Error()+string(raw), "fixture-secret") || len(f.methods) != 1 {
		t.Fatal("RPC error leaked or retried", r, err)
	}
	f = &healthFixture{mode: "cancel"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := healthClient(f).ReadSandboxHealth(ctx, []Ref{{"SBER", "SBER"}}); err == nil || time.Since(started) > time.Second {
		t.Fatal("cancel did not reach the actual transport", err)
	}
}

func TestSandboxHealthTransportDeniesMutationsStreamsAndReadBudgetOverrun(t *testing.T) {
	f := &healthFixture{}
	c := &sandboxHealthConnection{conn: f}
	for _, method := range []string{"/tinkoff.public.invest.api.contract.v1.SandboxService/PostSandboxOrder", "/tinkoff.public.invest.api.contract.v1.SandboxService/OpenSandboxAccount", "/tinkoff.public.invest.api.contract.v1.SandboxService/SandboxPayIn", "/tinkoff.public.invest.api.contract.v1.OrdersService/GetOrders"} {
		if c.Invoke(context.Background(), method, &pb.GetAccountsRequest{}, &pb.GetAccountsResponse{}) == nil {
			t.Fatal("forbidden RPC accepted", method)
		}
	}
	if _, err := c.NewStream(context.Background(), nil, "any"); err == nil || len(f.methods) != 0 {
		t.Fatal("unsafe transport reached")
	}
	c.calls = 13
	if c.Invoke(context.Background(), "/tinkoff.public.invest.api.contract.v1.SandboxService/GetSandboxAccounts", &pb.GetAccountsRequest{}, &pb.GetAccountsResponse{}) == nil || len(f.methods) != 0 {
		t.Fatal("read budget exceeded")
	}
	c.calls, c.bytes = 0, 16<<20
	if c.Invoke(context.Background(), "/tinkoff.public.invest.api.contract.v1.SandboxService/GetSandboxAccounts", &pb.GetAccountsRequest{}, &pb.GetAccountsResponse{}) == nil || len(c.documents) != 0 {
		t.Fatal("capture budget exceeded")
	}
}
