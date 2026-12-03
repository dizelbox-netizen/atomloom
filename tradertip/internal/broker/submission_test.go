package broker

import (
	"math"
	"testing"

	"github.com/google/uuid"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func TestSDKRequestRetainsPersistedIdentityAndOrderDetails(t *testing.T) {
	for _, buy := range []bool{true, false} {
		for _, limit := range []float64{0, 100.014} {
			r := OrderRequest{RequestID: uuid.NewString(), Ticker: "A", IsBuy: buy, Shares: 20, Limit: limit}
			req, err := buildPostOrderRequest(r, figiInfo{Figi: "figi-A", Lot: 10, MinStep: .01}, "selected-account")
			if err != nil {
				t.Fatal(err)
			}
			if req.OrderId != r.RequestID || req.InstrumentId != "figi-A" || req.AccountId != "selected-account" || req.Quantity != 2 {
				t.Fatalf("request identity/units changed: %+v", req)
			}
			wantDir := pb.OrderDirection_ORDER_DIRECTION_SELL
			if buy {
				wantDir = pb.OrderDirection_ORDER_DIRECTION_BUY
			}
			if req.Direction != wantDir {
				t.Fatal("direction changed")
			}
			if limit == 0 {
				if req.OrderType != pb.OrderType_ORDER_TYPE_MARKET || req.Price != nil {
					t.Fatal("market request became a limit order")
				}
			} else {
				want := 100.02
				if buy {
					want = 100.01
				}
				if req.OrderType != pb.OrderType_ORDER_TYPE_LIMIT || math.Abs(quotationToFloat(req.Price)-want) > 1e-9 {
					t.Fatal("limit bound not preserved")
				}
			}
		}
	}
}

func TestSDKRequestRejectsInvalidIdentityAndUnrepresentableInputs(t *testing.T) {
	for _, kind := range []string{"missing ID", "nil UUID", "not canonical", "negative shares", "fractional lots", "overflow", "NaN price", "negative price", "rounds to zero", "price overflow", "missing account", "missing instrument"} {
		t.Run(kind, func(t *testing.T) {
			r := OrderRequest{RequestID: uuid.NewString(), Ticker: "A", IsBuy: true, Shares: 20, Limit: 100}
			info := figiInfo{Figi: "figi-A", Lot: 10, MinStep: .01}
			account := "selected"
			switch kind {
			case "missing ID":
				r.RequestID = ""
			case "nil UUID":
				r.RequestID = uuid.Nil.String()
			case "not canonical":
				r.RequestID = "{" + r.RequestID + "}"
			case "negative shares":
				r.Shares = -10
			case "fractional lots":
				r.Shares = 11
			case "overflow":
				r.Shares = int(^uint(0) >> 1)
				info.Lot = 1
			case "NaN price":
				r.Limit = math.NaN()
			case "negative price":
				r.Limit = -1
			case "rounds to zero":
				r.Limit = .001
			case "price overflow":
				r.Limit = math.MaxFloat64
			case "missing account":
				account = ""
			case "missing instrument":
				info.Figi = ""
			}
			if _, err := buildPostOrderRequest(r, info, account); err == nil {
				t.Fatal("invalid SDK request accepted")
			}
		})
	}
}

func TestExplicitSubmissionKeepsLiveAuthorizationAndUncertaintyGates(t *testing.T) {
	r := OrderRequest{RequestID: uuid.NewString(), Ticker: "A", IsBuy: true, Shares: 10, Limit: 100}
	for _, b := range []*Tinkoff{nil, {}, {sandbox: true, uncertainOrder: "unresolved-client-id"}, {sandbox: true, accID: "selected", figis: map[string]figiInfo{"A": {Figi: "figi-A", Lot: 10}}}} {
		if _, err := b.SubmitOrder(r); err == nil {
			t.Fatal("disconnected/unauthorised/unresolved submission accepted")
		}
	}
}
