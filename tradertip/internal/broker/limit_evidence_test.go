package broker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func TestLimitEvidenceAcknowledgementKeepsUncertainRequest(t *testing.T) {
	for _, buy := range []bool{true, false} {
		b := orderContractBroker()
		req, reply := postedContract()
		req.OrderType, req.Price = pb.OrderType_ORDER_TYPE_LIMIT, quotationOf(100)
		reply.ExecutedOrderPrice = rub(100)
		reply.ExecutedOrderPrice.Nano = 1
		if !buy {
			req.Direction, reply.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL, pb.OrderDirection_ORDER_DIRECTION_SELL
			reply.ExecutedOrderPrice.Units, reply.ExecutedOrderPrice.Nano = 99, 999999999
		}
		order, err := b.submittedOrderFromResponse(&investgo.PostOrderResponse{PostOrderResponse: reply}, req, "A", b.figis["A"])
		var uncertain *UncertainExecutionError
		if order != nil || !errors.As(err, &uncertain) || uncertain.RequestID != req.OrderId || b.uncertainOrder != req.OrderId {
			t.Errorf("buy=%v: out-of-limit acknowledgement became conclusive: %+v, %v", buy, order, err)
		}
	}
}

func TestLimitEvidenceWorkingListChecksStagesAndTotal(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		buy, totalReference, stages, market bool
		first, second, total                int64
		valid                               bool
	}{
		{"buy outside", true, false, false, false, 0, 0, 2020, false},
		{"sell outside", false, false, false, false, 0, 0, 1980, false},
		{"average hides expensive share", true, false, true, false, 99, 101, 2000, false},
		{"average hides cheap share", false, true, true, false, 99, 101, 2000, false},
		{"equal limit", true, true, false, false, 0, 0, 2000, true},
		{"better sell", false, false, true, false, 100, 102, 2020, true},
		{"market", true, false, true, true, 99, 101, 2000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, s := orderContractBroker(), orderContractState()
			s.InitialSecurityPrice, s.ExecutedOrderPrice = rub(100), rub(tc.total)
			if !tc.buy {
				s.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL
			}
			if tc.totalReference {
				s.InitialSecurityPrice, s.InitialOrderPrice = nil, rub(10000)
			}
			if tc.stages {
				s.Stages = []*pb.OrderStage{{Quantity: 1, Price: rub(tc.first)}, {Quantity: 1, Price: rub(tc.second)}}
			}
			if tc.market {
				s.OrderType = pb.OrderType_ORDER_TYPE_MARKET
			}
			orders, err := b.workingOrdersFromResponse(&investgo.GetOrdersResponse{GetOrdersResponse: &pb.GetOrdersResponse{Orders: []*pb.OrderState{s}}})
			if (err == nil) != tc.valid || !tc.valid && len(orders) != 0 {
				t.Fatalf("orders=%v, err=%v", orders, err)
			}
		})
	}
}

func TestLimitEvidenceOriginalRequestAndRoundedPrice(t *testing.T) {
	b, r, s := lookupFixture()
	r.Limit = 100.019
	s.InitialSecurityPrice = rub(100)
	s.InitialSecurityPrice.Nano = 10000000
	s.ExecutedOrderPrice = rub(2000)
	s.ExecutedOrderPrice.Nano = 200000001 // one nanoruble above 20 shares at the submitted limit of 100.01
	b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) { return s, nil }
	if _, err := b.LookupSubmission(context.Background(), r); err == nil || len(b.orderReferences) != 0 {
		t.Fatal("rounded wire limit was exceeded")
	}
	s.ExecutedOrderPrice.Nano--
	if _, err := b.LookupSubmission(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	o := SubmissionObservation{RequestID: r.RequestID, AccountID: "selected", RetrievedAt: time.Now(), Order: Order{ID: "id", Ticker: "A", IsBuy: true, Shares: 100, FilledShares: 20, Price: 100.01, FilledPrice: 101, Status: StatusPartial}}
	if err := o.Validate(r, time.Now()); !errors.Is(err, ErrSubmissionMismatch) {
		t.Fatal("unconfirmed receipt passed consumer boundary", err)
	}
}
