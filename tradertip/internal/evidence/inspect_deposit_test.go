package evidence

import (
	"slices"
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestInspectSandboxDepositReference(t *testing.T) {
	for _, scenario := range []struct {
		name string
		edit func(*pb.OperationItem)
	}{
		{name: "sandbox_reference"},
		{name: "live_reference", edit: func(*pb.OperationItem) {}},
		{name: "different_operation", edit: func(op *pb.OperationItem) {
			op.Type = pb.OperationType_OPERATION_TYPE_OUTPUT
		}},
		{name: "noncash_instrument", edit: func(op *pb.OperationItem) { op.Figi = "OTHER" }},
		{name: "cancelled", edit: func(op *pb.OperationItem) { op.State = pb.OperationState_OPERATION_STATE_CANCELED }},
		{name: "missing_payment", edit: func(op *pb.OperationItem) { op.Payment = &pb.MoneyValue{} }},
		{name: "negative_payment", edit: func(op *pb.OperationItem) { op.Payment.Units = -1 }},
		{name: "nonzero_operation_quantity", edit: func(op *pb.OperationItem) { op.QuantityDone = 1 }},
		{name: "different_reference", edit: func(op *pb.OperationItem) { op.TradesInfo.Trades[0].Num = "other" }},
		{name: "different_time", edit: func(op *pb.OperationItem) { op.TradesInfo.Trades[0].Date.Seconds-- }},
		{name: "populated_price", edit: func(op *pb.OperationItem) {
			op.TradesInfo.Trades[0].Price = &pb.MoneyValue{Currency: "rub", Units: 100}
		}},
		{name: "quantity_present", edit: func(op *pb.OperationItem) { op.TradesInfo.Trades[0].Quantity = 1 }},
		{name: "second_reference", edit: func(op *pb.OperationItem) {
			op.TradesInfo.Trades = append(op.TradesInfo.Trades, op.TradesInfo.Trades[0])
		}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			c := observationFixture()
			var page pb.GetOperationsByCursorResponse
			if err := protojson.Unmarshal(c.Documents[2].Response, &page); err != nil {
				t.Fatal(err)
			}
			op := page.Items[0]
			op.Type = pb.OperationType_OPERATION_TYPE_INPUT
			op.Figi = "RUB000UTSTOM"
			op.Payment = &pb.MoneyValue{Currency: "rub", Units: 100}
			op.Price, op.Commission = &pb.MoneyValue{}, &pb.MoneyValue{}
			op.TradesInfo.Trades = []*pb.OperationItemTrade{{
				Num: op.Id, Date: timestamppb.New(op.Date.AsTime()), Price: &pb.MoneyValue{},
			}}
			if scenario.edit != nil {
				scenario.edit(op)
			}
			if scenario.name == "live_reference" {
				c.Environment = "LIVE_READ_ONLY"
			}
			raw, err := protojson.Marshal(&page)
			if err != nil {
				t.Fatal(err)
			}
			c.Documents[2].Response = raw
			got, _ := inspectFixture(t, c)
			if scenario.name == "sandbox_reference" {
				if got.Status != "OBSERVATION_COMPLETE" || got.Operations != 1 || got.TradeRecords != 0 ||
					got.CashTransferReferences != 1 || len(got.Issues) != 0 ||
					got.MissingTradeFees != 0 || got.MayClearHolds || got.HistoricalBalances || got.BrokerAuthenticated {
					t.Fatalf("cash transfer reference counted as equity execution: %+v", got)
				}
			} else if got.Status != "INCONSISTENT" || got.CashTransferReferences != 0 ||
				!slices.Contains(got.Issues, "invalid_trade_record") || got.MayClearHolds {
				t.Fatalf("unconfirmed shape escaped normal fill validation: %+v", got)
			}
		})
	}
}
