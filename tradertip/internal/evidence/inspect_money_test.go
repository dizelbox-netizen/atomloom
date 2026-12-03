package evidence

import (
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestInspectSandboxEmptyOptionalMoneyIsUnavailable(t *testing.T) {
	c := observationFixture()
	var page pb.GetOperationsByCursorResponse
	if err := protojson.Unmarshal(c.Documents[2].Response, &page); err != nil {
		t.Fatal(err)
	}
	// These shapes occur in the retained Sandbox capture. A broker fee has no
	// unit price; a canceled order has no executed commission.
	fee := proto.Clone(page.Items[0]).(*pb.OperationItem)
	fee.Id = "fee"
	fee.Type = pb.OperationType_OPERATION_TYPE_BROKER_FEE
	fee.Payment = &pb.MoneyValue{Currency: "rub", Nano: -50_000_000}
	fee.Price, fee.Commission, fee.TradesInfo = &pb.MoneyValue{}, &pb.MoneyValue{}, nil
	canceled := proto.Clone(page.Items[0]).(*pb.OperationItem)
	canceled.Id, canceled.State = "canceled", pb.OperationState_OPERATION_STATE_CANCELED
	canceled.Commission, canceled.TradesInfo = &pb.MoneyValue{}, nil
	page.Items[0].Commission = &pb.MoneyValue{Currency: "rub", Nano: -50_000_000}
	page.Items = append(page.Items, fee, canceled)
	c.Documents[2].Response, _ = protojson.Marshal(&page)
	r, _ := inspectFixture(t, c)
	if r.Status != "OBSERVATION_COMPLETE" || len(r.Issues) != 0 || r.MissingTradeFees != 0 || r.Operations != 3 || r.TradeRecords != 1 {
		t.Fatalf("valid Sandbox optional fields rejected: %+v", r)
	}
	if r.MayClearHolds || r.HistoricalBalances || r.BrokerAuthenticated || len(r.AccountingBlockers) != 6 {
		t.Fatal("optional field compatibility certified financial state", r)
	}
}

func TestInspectEmptyCommissionDoesNotProveZeroFee(t *testing.T) {
	for _, commission := range []*pb.MoneyValue{nil, {}, {Currency: "rub"}} {
		c := observationFixture()
		var page pb.GetOperationsByCursorResponse
		if err := protojson.Unmarshal(c.Documents[2].Response, &page); err != nil {
			t.Fatal(err)
		}
		page.Items[0].Commission = commission
		c.Documents[2].Response, _ = protojson.Marshal(&page)
		r, _ := inspectFixture(t, c)
		wantMissing := 1
		if commission != nil && commission.Currency == "rub" {
			wantMissing = 0
		}
		if r.Status != "OBSERVATION_COMPLETE" || r.MissingTradeFees != wantMissing || len(r.Issues) != 0 {
			t.Fatalf("empty, missing and explicit zero fee confused: %+v; commission=%+v", r, commission)
		}
	}
}

func TestInspectMalformedMoneyAndEmptyExecutionAmountsStillFail(t *testing.T) {
	for _, field := range []string{"nonzero-without-currency", "nano-overflow", "wrong-sign", "empty-payment", "empty-price", "empty-fill-price"} {
		t.Run(field, func(t *testing.T) {
			c := observationFixture()
			var page pb.GetOperationsByCursorResponse
			if err := protojson.Unmarshal(c.Documents[2].Response, &page); err != nil {
				t.Fatal(err)
			}
			op := page.Items[0]
			switch field {
			case "nonzero-without-currency":
				op.Commission = &pb.MoneyValue{Nano: -1}
			case "nano-overflow":
				op.Commission = &pb.MoneyValue{Currency: "rub", Nano: -1_000_000_000}
			case "wrong-sign":
				op.Commission = &pb.MoneyValue{Currency: "rub", Units: -1, Nano: 1}
			case "empty-payment":
				op.Payment = &pb.MoneyValue{}
			case "empty-price":
				op.Price = &pb.MoneyValue{}
			case "empty-fill-price":
				op.TradesInfo.Trades[0].Price = &pb.MoneyValue{}
			}
			c.Documents[2].Response, _ = protojson.Marshal(&page)
			r, _ := inspectFixture(t, c)
			if r.Status != "INCONSISTENT" || len(r.Issues) == 0 || r.MayClearHolds {
				t.Fatalf("malformed or missing execution amount accepted: %+v", r)
			}
		})
	}
}
