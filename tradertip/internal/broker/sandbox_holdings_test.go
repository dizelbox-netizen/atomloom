package broker

import (
	"context"
	"encoding/json"
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/proto"
)

// Four actual account instruments must not require four quote probes. This
// fixture checks quantities and partial working orders through native decoders.
func TestSandboxHealthAdditionalHoldingIsReconciledWithoutQuote(t *testing.T) {
	for _, declared := range []bool{false, true} {
		t.Run(map[bool]string{true: "explicit", false: "unknown"}[declared], func(t *testing.T) {
			f := &healthFixture{mutate: func(_ string, p proto.Message) {
				switch r := p.(type) {
				case *pb.PortfolioResponse:
					r.Positions = []*pb.PortfolioPosition{{Figi: "figi-AFKS", InstrumentType: "share", Quantity: &pb.Quotation{Units: 6400}, AveragePositionPrice: &pb.MoneyValue{Currency: "rub", Units: 10}}}
				case *pb.PositionsResponse:
					r.Securities = []*pb.PositionsSecurities{{Figi: "figi-AFKS", Balance: 6390, Blocked: 10}}
				case *pb.GetOrdersResponse:
					r.Orders = []*pb.OrderState{{OrderId: "held-order", Figi: "figi-AFKS", LotsRequested: 2, LotsExecuted: 1,
						Direction: pb.OrderDirection_ORDER_DIRECTION_SELL, ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL,
						InitialSecurityPrice: &pb.MoneyValue{Currency: "rub", Units: 11}, ExecutedOrderPrice: &pb.MoneyValue{Currency: "rub", Units: 110}}}
				}
			}}
			refs := []Ref{{"FESH", "FESH"}, {"FLOT", "FLOT"}, {"LSRG", "LSRG"}}
			var holdings []Ref
			if declared {
				holdings = []Ref{{"AFKS", "AFKS"}}
			}
			r, err := healthClient(f).ReadSandboxHealthWithHoldings(context.Background(), refs, holdings)
			if !declared {
				if err == nil || r.ChecksPassed || r.Failure != "account_snapshot_invalid_or_unreconciled" {
					t.Fatal("unknown account holding bypassed", err, r.Failure)
				}
				return
			}
			if err != nil || !r.ChecksPassed || len(r.Documents) != 14 || len(r.Instruments) != 3 || len(r.HoldingsMetadata) != 1 || r.Account == nil || len(r.Account.Positions) != 1 || r.Account.Positions[0].Qty != 6400 || len(r.WorkingOrders) != 1 || r.WorkingOrders[0].FilledShares != 10 {
				t.Fatal("complete account reconciliation failed", err, r.Failure)
			}
			if r.HoldingsMetadata[0].Ticker != "AFKS" || !r.HoldingsMetadata[0].QuoteAt.IsZero() || r.ExecutionAuthorized || r.LiveApproved || r.Decision != "NO_TRADE" {
				t.Fatal("metadata probe gained quote or execution permission")
			}
			for _, doc := range r.Documents {
				if doc.Kind == "/tinkoff.public.invest.api.contract.v1.MarketDataService/GetOrderBook" || doc.Kind == "/tinkoff.public.invest.api.contract.v1.MarketDataService/GetTradingStatus" {
					var req map[string]any
					if err := json.Unmarshal(doc.Request, &req); err != nil {
						t.Fatal(err)
					}
					if req["instrumentId"] == "figi-AFKS" {
						t.Fatal("extra holding quote fetched")
					}
				}
			}
		})
	}
}

func TestSandboxHealthAdditionalHoldingsValidateBeforeAnyRPC(t *testing.T) {
	for _, held := range [][]Ref{{{"FESH", "FESH"}}, {{"AFKS", "FESH"}}, {{"AFKS", "AFKS"}, {"AFKS", "AFKS"}}, {{" AFKS", "AFKS"}}, {{"A", "A"}, {"B", "B"}, {"C", "C"}, {"D", "D"}}} {
		f := &healthFixture{}
		r, err := healthClient(f).ReadSandboxHealthWithHoldings(context.Background(), []Ref{{"FESH", "FESH"}}, held)
		if err == nil || r.ChecksPassed || len(f.methods) != 0 {
			t.Fatal("invalid selection reached RPC", held)
		}
	}
}

func TestSandboxHealthAdditionalMetadataBudgetIsBounded(t *testing.T) {
	for _, extra := range []int{-1, 0, 1, 3, 4} {
		f := &healthFixture{}
		c := &sandboxHealthConnection{conn: f, extraMetadataReads: extra}
		allowed := 13 + extra
		if extra < 0 || extra > SandboxHealthMaxInstruments {
			allowed = 0
		}
		for i := 0; i <= allowed; i++ {
			err := c.Invoke(context.Background(), "/tinkoff.public.invest.api.contract.v1.SandboxService/GetSandboxAccounts", &pb.GetAccountsRequest{}, &pb.GetAccountsResponse{})
			if (err == nil) != (i < allowed) {
				t.Fatalf("extra=%d call=%d incorrect budget", extra, i)
			}
		}
		if len(f.methods) != allowed {
			t.Fatal("transport exceeded read budget")
		}
	}
}
