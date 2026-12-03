package broker

import (
	"errors"
	"math"
	"testing"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func orderContractBroker() *Tinkoff {
	return &Tinkoff{sandbox: true, accID: "selected", byFigi: map[string]string{"figi-A": "A"},
		figis: map[string]figiInfo{"A": {Figi: "figi-A", Lot: 10, Currency: "rub"}}}
}

func orderContractState() *pb.OrderState {
	return &pb.OrderState{OrderId: "order-1", Figi: "figi-A", LotsRequested: 10, LotsExecuted: 2,
		Direction: pb.OrderDirection_ORDER_DIRECTION_BUY, OrderType: pb.OrderType_ORDER_TYPE_LIMIT,
		ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL,
		InitialSecurityPrice:  rub(102), ExecutedOrderPrice: rub(2020), ExecutedCommission: rub(1)}
}

func TestOrderReadsRejectMissingResponses(t *testing.T) {
	b := orderContractBroker()
	for _, response := range []*investgo.GetOrderStateResponse{nil, {}} {
		if _, err := b.orderStateFromResponse("order-1", response); err == nil {
			t.Error("missing order response was reported as working")
		}
	}
	for _, response := range []*investgo.GetOrdersResponse{nil, {}} {
		if _, err := b.workingOrdersFromResponse(response); err == nil {
			t.Error("missing order list was reported as empty")
		}
	}
}

func TestWorkingOrdersCannotHideUnknownSandboxExposure(t *testing.T) {
	b := orderContractBroker()
	st := orderContractState()
	st.Figi = "outside"
	if orders, err := b.workingOrdersFromResponse(&investgo.GetOrdersResponse{GetOrdersResponse: &pb.GetOrdersResponse{Orders: []*pb.OrderState{st}}}); err == nil {
		t.Fatalf("sandbox exposure disappeared: %+v", orders)
	}
}

func TestOrderStateRejectsInvalidIdentityCountsAndPrices(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*pb.OrderState)
	}{
		{"wrong order", func(s *pb.OrderState) { s.OrderId = "other" }},
		{"unknown status", func(s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_UNSPECIFIED
		}},
		{"negative fill", func(s *pb.OrderState) { s.LotsExecuted = -1 }},
		{"overfilled", func(s *pb.OrderState) { s.LotsExecuted = 11 }},
		{"overflow", func(s *pb.OrderState) { s.LotsRequested = math.MaxInt64; s.LotsExecuted = math.MaxInt64 }},
		{"no fill price", func(s *pb.OrderState) { s.ExecutedOrderPrice = nil }},
		{"invalid money", func(s *pb.OrderState) { s.ExecutedOrderPrice.Nano = 1000000000 }},
		{"negative fee", func(s *pb.OrderState) { s.ExecutedCommission = rub(-1) }},
		{"filled without quantity", func(s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL
			s.LotsExecuted = 0
		}},
		{"rejected with fills", func(s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := orderContractBroker()
			st := orderContractState()
			tc.change(st)
			if got, err := b.orderStateFromResponse("order-1", &investgo.GetOrderStateResponse{OrderState: st}); err == nil {
				t.Fatalf("invalid broker fact accepted: %+v", got)
			}
		})
	}
}

func TestSandboxLaggingStatusKeepsVerifiedFills(t *testing.T) {
	for _, status := range []pb.OrderExecutionReportStatus{pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW, pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL} {
		for _, lots := range []int64{2, 10} {
			want := StatusPartial
			if lots == 10 {
				want = StatusFilled
			}
			b := orderContractBroker()
			s := orderContractState()
			s.ExecutionReportStatus = status
			s.LotsExecuted = lots
			s.ExecutedOrderPrice = rub(lots * 10 * 101)
			got, err := b.orderStateFromResponse(s.OrderId, &investgo.GetOrderStateResponse{OrderState: s})
			if err != nil || got.Status != want || got.FilledShares != int(lots)*10 || got.Price != 101 {
				t.Fatalf("verified state lost: %+v %v", got, err)
			}
			req, resp := postedContract()
			resp.ExecutionReportStatus = status
			resp.LotsExecuted = lots
			order, err := b.submittedOrderFromResponse(&investgo.PostOrderResponse{PostOrderResponse: resp}, req, "A", b.figis["A"])
			if err != nil || order.Status != want || order.FilledShares != int(lots)*10 || order.Price != 101 {
				t.Fatalf("verified submission lost: %+v %v", order, err)
			}
			// The status anomaly never authorises guessing a missing fill price.
			resp.ExecutedOrderPrice = nil
			if _, err = b.submittedOrderFromResponse(&investgo.PostOrderResponse{PostOrderResponse: resp}, req, "A", b.figis["A"]); err == nil {
				t.Fatal("unpriced fill accepted")
			}
		}
	}
}

func TestOrderStateValidLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status pb.OrderExecutionReportStatus
		lots   int64
	}{
		{"new", pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW, 0},
		{"partial", pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL, 2},
		{"filled", pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL, 10},
		{"cancelled with fills", pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED, 2},
		{"cancelled empty", pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED, 0},
		{"rejected", pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := orderContractState()
			s.ExecutionReportStatus, s.LotsExecuted = tc.status, tc.lots
			s.ExecutedOrderPrice = rub(tc.lots * 10 * 101)
			got, err := orderContractBroker().orderStateFromResponse(s.OrderId, &investgo.GetOrderStateResponse{OrderState: s})
			if err != nil || got.FilledShares != int(tc.lots)*10 || got.Status != orderStatus(tc.status) {
				t.Fatalf("valid lifecycle: %+v %v", got, err)
			}
			wantPrice := 0.0
			if tc.lots > 0 {
				wantPrice = 101
			}
			if got.Price != wantPrice {
				t.Fatalf("unit price: %v", got.Price)
			}
		})
	}
}

func TestOrderStagesMustExplainEntireCumulativeFill(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*pb.OrderState)
		valid  bool
	}{
		{"valid with total", func(*pb.OrderState) {}, true},
		{"valid stages only", func(s *pb.OrderState) { s.ExecutedOrderPrice = nil }, true},
		{"nil stage", func(s *pb.OrderState) { s.Stages[0] = nil }, false},
		{"duplicate execution", func(s *pb.OrderState) { s.Stages[1].TradeId = "fill-1" }, false},
		{"incomplete", func(s *pb.OrderState) { s.Stages = s.Stages[:1] }, false},
		{"excess", func(s *pb.OrderState) { s.Stages[0].Quantity = 2 }, false},
		{"negative quantity", func(s *pb.OrderState) { s.Stages[0].Quantity = -1 }, false},
		{"overflow", func(s *pb.OrderState) { s.Stages[0].Quantity = math.MaxInt64 }, false},
		{"foreign currency", func(s *pb.OrderState) { s.Stages[0].Price.Currency = "usd" }, false},
		{"negative price", func(s *pb.OrderState) { s.Stages[0].Price = rub(-100) }, false},
		{"disagrees with total", func(s *pb.OrderState) { s.ExecutedOrderPrice = rub(2050) }, false},
		{"stages without fill", func(s *pb.OrderState) {
			s.LotsExecuted = 0
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := orderContractState()
			s.Stages = []*pb.OrderStage{{TradeId: "fill-1", Quantity: 1, Price: rub(100)}, {TradeId: "fill-2", Quantity: 1, Price: rub(102)}}
			tc.change(s)
			got, err := orderContractBroker().decodeOrderState(s, s.OrderId)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v got=%+v err=%v", tc.valid, got, err)
			}
			if tc.valid && got.FilledPrice != 101 {
				t.Fatalf("VWAP: %v", got.FilledPrice)
			}
		})
	}
}

func TestWorkingOrderListIsAtomic(t *testing.T) {
	for _, tc := range []struct {
		name   string
		states func() []*pb.OrderState
		valid  bool
		count  int
	}{
		{"explicit empty", func() []*pb.OrderState { return nil }, true, 0},
		{"valid partial", func() []*pb.OrderState { return []*pb.OrderState{orderContractState()} }, true, 1},
		{"nil member", func() []*pb.OrderState { return []*pb.OrderState{orderContractState(), nil} }, false, 0},
		{"duplicate", func() []*pb.OrderState { return []*pb.OrderState{orderContractState(), orderContractState()} }, false, 0},
		{"unknown direction", func() []*pb.OrderState {
			s := orderContractState()
			s.Direction = pb.OrderDirection_ORDER_DIRECTION_UNSPECIFIED
			return []*pb.OrderState{s}
		}, false, 0},
		{"no reserve price", func() []*pb.OrderState {
			s := orderContractState()
			s.InitialSecurityPrice = nil
			return []*pb.OrderState{s}
		}, false, 0},
		{"total reference", func() []*pb.OrderState {
			s := orderContractState()
			s.InitialSecurityPrice = nil
			s.InitialOrderPrice = rub(10200)
			return []*pb.OrderState{s}
		}, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := orderContractBroker().workingOrdersFromResponse(&investgo.GetOrdersResponse{GetOrdersResponse: &pb.GetOrdersResponse{Orders: tc.states()}})
			if (err == nil) != tc.valid || len(got) != tc.count {
				t.Fatalf("partial/invalid list: %+v %v", got, err)
			}
			if len(got) > 0 && (got[0].Price != 102 || got[0].FilledPrice != 101 || got[0].Shares != 100 ||
				got[0].FilledShares != 20 || got[0].ExecutionType != OrderTypeLimit) {
				t.Fatalf("wrong price/units: %+v", got)
			}
		})
	}
}

func TestWorkingOrderListRetainsUnpricedMarketSell(t *testing.T) {
	state := orderContractState()
	state.OrderType = pb.OrderType_ORDER_TYPE_MARKET
	state.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL
	state.InitialSecurityPrice = nil
	read := func() ([]Order, error) {
		response := &pb.GetOrdersResponse{Orders: []*pb.OrderState{state}}
		return orderContractBroker().workingOrdersFromResponse(&investgo.GetOrdersResponse{GetOrdersResponse: response})
	}
	orders, err := read()
	if err != nil || len(orders) != 1 || orders[0].Price != 0 || orders[0].FilledShares != 20 ||
		orders[0].FilledPrice != 101 || orders[0].ExecutionType != OrderTypeMarket {
		t.Fatalf("unpriced market sell did not keep its verified fill and remaining shares: %+v, %v", orders, err)
	}
	state.InitialSecurityPrice = rub(110)
	orders, err = read()
	if err != nil || len(orders) != 1 || orders[0].ExecutionType != OrderTypeMarket {
		t.Fatalf("the indicative price changed the market order type: %+v, %v", orders, err)
	}
	state.InitialSecurityPrice = nil
	state.Direction = pb.OrderDirection_ORDER_DIRECTION_BUY
	if _, err := read(); err == nil {
		t.Fatal("accepted an unpriced buy without a cash reserve")
	}
	state.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL
	state.OrderType = pb.OrderType_ORDER_TYPE_LIMIT
	if _, err := read(); err == nil {
		t.Fatal("accepted a working limit order without its price")
	}
}

func postedContract() (*investgo.PostOrderRequest, *pb.PostOrderResponse) {
	return &investgo.PostOrderRequest{OrderId: "client-1", InstrumentId: "figi-A", Quantity: 10, Direction: pb.OrderDirection_ORDER_DIRECTION_BUY, Price: quotationOf(102)},
		&pb.PostOrderResponse{OrderRequestId: "client-1", OrderId: "exchange-1", Figi: "figi-A", LotsRequested: 10, LotsExecuted: 2, Direction: pb.OrderDirection_ORDER_DIRECTION_BUY, ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL, ExecutedOrderPrice: rub(101)}
}

func TestPostedOrderUsesUnitPriceAndDistinguishesUnknownFee(t *testing.T) {
	for _, fee := range []*pb.MoneyValue{nil, rub(0), rub(1)} {
		req, response := postedContract()
		response.ExecutedCommission = fee
		o, err := decodePostedOrder(response, req, "A", orderContractBroker().figis["A"])
		if err != nil || o.Price != 101 || o.FilledShares != 20 || o.Shares != 100 || o.ID != "exchange-1" {
			t.Fatalf("unit fill price/identity: %+v %v", o, err)
		}
		if (o.Commission == nil) != (fee == nil) {
			t.Fatal("missing fee confused with broker zero")
		}
		if fee != nil && *o.Commission != float64(fee.Units) {
			t.Fatal("wrong fee")
		}
	}
}

func TestPostedOrderRejectsMalformedSuccess(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*pb.PostOrderResponse)
	}{
		{"request ID", func(s *pb.PostOrderResponse) { s.OrderRequestId = "other" }},
		{"instrument", func(s *pb.PostOrderResponse) { s.Figi = "other" }},
		{"empty instrument", func(s *pb.PostOrderResponse) { s.Figi = "" }},
		{"empty exchange ID", func(s *pb.PostOrderResponse) { s.OrderId = "" }},
		{"whitespace exchange ID", func(s *pb.PostOrderResponse) { s.OrderId = " " }},
		{"direction", func(s *pb.PostOrderResponse) { s.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL }},
		{"quantity", func(s *pb.PostOrderResponse) { s.LotsRequested = 9 }},
		{"overfill", func(s *pb.PostOrderResponse) { s.LotsExecuted = 11 }},
		{"status", func(s *pb.PostOrderResponse) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_UNSPECIFIED
		}},
		{"price", func(s *pb.PostOrderResponse) { s.ExecutedOrderPrice = nil }},
		{"fee", func(s *pb.PostOrderResponse) { s.ExecutedCommission = rub(-1) }},
		{"rejected with fills", func(s *pb.PostOrderResponse) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, response := postedContract()
			tc.change(response)
			if _, err := decodePostedOrder(response, req, "A", orderContractBroker().figis["A"]); err == nil || errors.Is(err, errBrokerRejected) {
				t.Fatalf("malformed success not uncertain: %v", err)
			}
		})
	}
}

func TestOrderQuantityBounds(t *testing.T) {
	for _, tc := range []struct {
		lots  int64
		lot   int
		valid bool
	}{
		{0, 10, true}, {1, 10, true}, {1<<53 - 1, 1, true}, {1 << 53, 1, false}, {1<<53 - 1, 10, false}, {math.MaxInt64, 10, false}, {1, 0, false}, {-1, 10, false},
	} {
		if _, err := checkedLotShares(tc.lots, tc.lot); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestSubmissionReplyUncertaintyPreventsFreshRetry(t *testing.T) {
	for _, kind := range []string{"nil envelope", "nil payload", "bad price", "wrong request", "rejection with wrong direction"} {
		t.Run(kind, func(t *testing.T) {
			b := orderContractBroker()
			req, payload := postedContract()
			response := &investgo.PostOrderResponse{PostOrderResponse: payload}
			switch kind {
			case "nil envelope":
				response = nil
			case "nil payload":
				response.PostOrderResponse = nil
			case "bad price":
				payload.ExecutedOrderPrice = nil
			case "wrong request":
				payload.OrderRequestId = "other"
			case "rejection with wrong direction":
				payload.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED
				payload.LotsExecuted = 0
				payload.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL
			}
			_, err := b.submittedOrderFromResponse(response, req, "A", b.figis["A"])
			var uncertain *UncertainExecutionError
			if !errors.As(err, &uncertain) || uncertain.RequestID != req.OrderId || b.uncertainOrder != req.OrderId {
				t.Fatalf("request identity/hold lost: %v", err)
			}
			// No services are configured: the repeat must stop before any RPC.
			_, err = b.Buy("A", 10, 100)
			if !errors.As(err, &uncertain) || uncertain.RequestID != req.OrderId {
				t.Fatalf("fresh retry allowed: %v", err)
			}
		})
	}
}

func TestSubmissionDefiniteRejectionDoesNotCreateUncertainty(t *testing.T) {
	b := orderContractBroker()
	req, payload := postedContract()
	payload.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED
	payload.LotsExecuted = 0
	_, err := b.submittedOrderFromResponse(&investgo.PostOrderResponse{PostOrderResponse: payload}, req, "A", b.figis["A"])
	if !errors.Is(err, errBrokerRejected) || b.uncertainOrder != "" {
		t.Fatalf("definite rejection: %v", err)
	}
}

func TestOrderReadsDisconnectedServices(t *testing.T) {
	for _, b := range []*Tinkoff{nil, {sandbox: true}, {sandbox: false}} {
		if _, err := b.WorkingOrders(); err == nil {
			t.Fatal("disconnected working list succeeded")
		}
		if _, err := b.OrderState("order-1"); err == nil {
			t.Fatal("disconnected state succeeded")
		}
		if _, err := b.OrderStatus("order-1"); err == nil {
			t.Fatal("disconnected status succeeded")
		}
	}
}
