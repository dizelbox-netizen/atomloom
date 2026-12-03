package broker

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func sandboxCapturedStates(t *testing.T) []*pb.OrderState {
	t.Helper()
	raw, err := os.ReadFile("testdata/sandbox_afks_fullfill_20261113.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	var out []*pb.OrderState
	for _, row := range rows {
		var s pb.OrderState
		if err := protojson.Unmarshal(row, &s); err != nil {
			t.Fatal(err)
		}
		out = append(out, &s)
	}
	return out
}

func sandboxCapturedBroker(s *pb.OrderState) *Tinkoff {
	info := figiInfo{Figi: s.Figi, Lot: 100, MinStep: .001, Currency: "rub"}
	return &Tinkoff{sandbox: true, accID: "selected", byFigi: map[string]string{s.Figi: "AFKS"}, figis: map[string]figiInfo{"AFKS": info}, orderReferences: map[string]orderInstrumentReference{s.OrderId: {ticker: "AFKS", info: info}}}
}

func TestSandboxFullFillCapturedCountsAndMonetaryTotals(t *testing.T) {
	for _, s := range sandboxCapturedStates(t) {
		b := sandboxCapturedBroker(s)
		original := proto.Clone(s)
		o, err := b.decodeOrderState(s, s.OrderId)
		if err != nil || o.Shares != int(s.LotsExecuted) || o.FilledShares != o.Shares || o.QuantityConvention != sandboxFullFillShares || o.Status != StatusFilled || o.Commission == nil {
			t.Fatal("captured native full fill did not decode", o, err)
		}
		total, _ := checkedRUB(s.ExecutedOrderPrice)
		if math.Abs(o.FilledPrice*float64(o.FilledShares)-total) > .000001 || !proto.Equal(s, original) {
			t.Fatal("normalization changed cash or original RPC data")
		}
	}
}

func TestSandboxFullFillRejectsAmbiguousEvidenceAndLive(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*Tinkoff, *pb.OrderState)
	}{
		{"LIVE", func(b *Tinkoff, s *pb.OrderState) { b.sandbox = false }},
		{"unknown order", func(b *Tinkoff, s *pb.OrderState) { b.orderReferences = nil }},
		{"partial", func(b *Tinkoff, s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL
		}},
		{"working", func(b *Tinkoff, s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW
		}},
		{"missing request UUID", func(b *Tinkoff, s *pb.OrderState) { s.OrderRequestId = "" }},
		{"different executed quantity", func(b *Tinkoff, s *pb.OrderState) { s.LotsExecuted++ }},
		{"missing total", func(b *Tinkoff, s *pb.OrderState) { s.ExecutedOrderPrice = nil }},
		{"different total", func(b *Tinkoff, s *pb.OrderState) {
			s.ExecutedOrderPrice = proto.Clone(s.ExecutedOrderPrice).(*pb.MoneyValue)
			s.ExecutedOrderPrice.Units++
		}},
		{"missing unit", func(b *Tinkoff, s *pb.OrderState) { s.AveragePositionPrice = nil }},
		{"different unit", func(b *Tinkoff, s *pb.OrderState) {
			s.AveragePositionPrice = proto.Clone(s.AveragePositionPrice).(*pb.MoneyValue)
			s.AveragePositionPrice.Units++
		}},
		{"wrong currency", func(b *Tinkoff, s *pb.OrderState) { s.AveragePositionPrice.Currency = "usd" }},
		{"missing amount", func(b *Tinkoff, s *pb.OrderState) { s.TotalOrderAmount = nil }},
		{"missing fee", func(b *Tinkoff, s *pb.OrderState) { s.ExecutedCommission = nil }},
		{"negative fee", func(b *Tinkoff, s *pb.OrderState) { s.ExecutedCommission = rub(-1) }},
		{"stages present", func(b *Tinkoff, s *pb.OrderState) { s.Stages = []*pb.OrderStage{{Quantity: 1, Price: rub(9)}} }},
		{"overflow", func(b *Tinkoff, s *pb.OrderState) { s.LotsRequested = math.MaxInt64; s.LotsExecuted = math.MaxInt64 }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := sandboxCapturedStates(t)[0]
			b := sandboxCapturedBroker(s)
			tt.change(b, s)
			if _, err := b.decodeOrderState(s, s.OrderId); err == nil {
				t.Fatal("ambiguous native fill became permission")
			}
		})
	}
}

func TestSandboxFullFillLookupRespectsOwnerLimitAndRequestIdentity(t *testing.T) {
	for _, tt := range []struct {
		name  string
		buy   bool
		limit float64
		want  bool
	}{
		{"sell better fill", false, 8, true}, {"sell below minimum", false, 10, false},
		{"buy better fill", true, 10, true}, {"buy above maximum", true, 8, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := sandboxCapturedStates(t)[0]
			b := sandboxCapturedBroker(s)
			if tt.buy {
				s.Direction = pb.OrderDirection_ORDER_DIRECTION_BUY
			}
			r := OrderRequest{RequestID: s.OrderRequestId, Ticker: "AFKS", IsBuy: tt.buy, Shares: 3200, Limit: tt.limit}
			b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) { return s, nil }
			o, err := b.LookupSubmission(context.Background(), r)
			if (err == nil) != tt.want {
				t.Fatal(o, err)
			}
			if tt.want && (o.Order.Price != 9.142 || o.Order.QuantityConvention != sandboxFullFillShares) {
				t.Fatal("observed price was overwritten with an invented original limit", o)
			}
		})
	}
	for _, change := range []func(*OrderRequest){func(r *OrderRequest) { r.Shares = 3100 }, func(r *OrderRequest) { r.RequestID = "05a2cdae-1cc7-4a0e-9654-0c0f87420260" }} {
		s := sandboxCapturedStates(t)[0]
		b := sandboxCapturedBroker(s)
		r := OrderRequest{RequestID: s.OrderRequestId, Ticker: "AFKS", Shares: 3200, Limit: 8}
		change(&r)
		b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) { return s, nil }
		if _, err := b.LookupSubmission(context.Background(), r); err == nil {
			t.Fatal("native request binding bypassed")
		}
	}
}

func TestSandboxLotOneFullFillExecutionReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/sandbox_fesh_fullfill_20261113.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"valid captured better fill", "LIVE", "owner minimum violated", "different total", "missing average", "missing fee", "partial"} {
		t.Run(kind, func(t *testing.T) {
			var s pb.OrderState
			if err := protojson.Unmarshal(raw, &s); err != nil {
				t.Fatal(err)
			}
			info := figiInfo{Figi: s.Figi, Lot: 1, MinStep: .01, Currency: "rub"}
			b := &Tinkoff{sandbox: true, accID: "selected", byFigi: map[string]string{s.Figi: "FESH"}, figis: map[string]figiInfo{"FESH": info}, orderReferences: map[string]orderInstrumentReference{s.OrderId: {ticker: "FESH", info: info}}}
			r := OrderRequest{RequestID: s.OrderRequestId, Ticker: "FESH", Shares: 4, Limit: 65.18}
			switch kind {
			case "LIVE":
				b.sandbox = false
			case "owner minimum violated":
				r.Limit = 74
			case "different total":
				s.ExecutedOrderPrice.Units++
			case "missing average":
				s.AveragePositionPrice = nil
			case "missing fee":
				s.ExecutedCommission = nil
			case "partial":
				s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL
				s.LotsExecuted = 3
			}
			b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) { return &s, nil }
			o, err := b.LookupSubmission(context.Background(), r)
			if kind != "valid captured better fill" {
				if err == nil {
					t.Fatal("invalid execution reference accepted", o)
				}
				return
			}
			if err != nil || o.Order.FilledShares != 4 || o.Order.FilledPrice != 73.9 || o.Order.Price != 73.9 || o.Order.QuantityConvention != "" || o.Order.ReferencePriceConvention != sandboxFullFillExecutionReference || o.Order.Commission == nil || *o.Order.Commission != .1478 {
				t.Fatal("real lot1 fill/reference/fee changed", o, err)
			}
		})
	}
}
