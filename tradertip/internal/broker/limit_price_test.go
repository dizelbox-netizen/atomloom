package broker

import (
	"math"
	"math/big"
	"strconv"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func TestLimitQuotationHandCalculatedPrices(t *testing.T) {
	for _, tc := range []struct {
		price, tick float64
		buy         bool
		units       int64
		nano        int32
	}{
		{100.014, .01, true, 100, 10000000}, {100.014, .01, false, 100, 20000000},
		{100.016, .01, true, 100, 10000000}, {100.016, .01, false, 100, 20000000},
		{100.014, .5, true, 100, 0}, {100.014, .5, false, 100, 500000000},
		{.29, .01, true, 0, 290000000}, {.29, .01, false, 0, 290000000},
		{1.000000001, 1e-9, true, 1, 1}, {1.000000001, 1e-9, false, 1, 1},
		{.0000000019, 1e-9, true, 0, 1}, {.0000000019, 1e-9, false, 0, 2},
		{.001, .01, false, 0, 10000000},
	} {
		q, err := limitQuotation(tc.price, tc.tick, tc.buy)
		if err != nil || q.Units != tc.units || q.Nano != tc.nano {
			t.Fatalf("price=%g tick=%g buy=%v: %v %v", tc.price, tc.tick, tc.buy, q, err)
		}
	}
}

func TestLimitQuotationExactBoundsAndGrid(t *testing.T) {
	for _, tick := range []float64{.01, .5, 1e-9, .03} {
		for _, price := range []float64{100.01, 100.014, 100.016, .29, math.Nextafter(100, 0), math.Nextafter(100, 101)} {
			for _, buy := range []bool{false, true} {
				q, err := limitQuotation(price, tick, buy)
				if err != nil { // only the .29 buy below a .5 tick is unexecutable
					if !(buy && price < tick) {
						t.Fatal(err)
					}
					continue
				}
				actual := new(big.Rat).Add(new(big.Rat).SetInt64(q.Units), new(big.Rat).SetFrac64(int64(q.Nano), 1e9))
				bound, _ := new(big.Rat).SetString(strconv.FormatFloat(price, 'f', -1, 64))
				step, _ := new(big.Rat).SetString(strconv.FormatFloat(tick, 'f', -1, 64))
				if buy && actual.Cmp(bound) > 0 || !buy && actual.Cmp(bound) < 0 || !new(big.Rat).Quo(actual, step).IsInt() {
					t.Fatalf("limit bound/grid violated: requested=%v actual=%v tick=%v", bound, actual, step)
				}
				if new(big.Rat).Abs(new(big.Rat).Sub(actual, bound)).Cmp(step) >= 0 {
					t.Fatal("skipped an executable tick")
				}
			}
		}
	}
}

func TestLimitQuotationRejectsInvalidOrUnrepresentableInputs(t *testing.T) {
	for _, price := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1), math.MaxFloat64} {
		for _, buy := range []bool{false, true} {
			if q, err := limitQuotation(price, .01, buy); err == nil || q != nil {
				t.Fatal("invalid price constructed a quotation", price, q)
			}
		}
	}
	for _, tick := range []float64{0, -1, math.NaN(), math.Inf(1), .0000000001, .0000000011} {
		if q, err := limitQuotation(100, tick, true); err == nil || q != nil {
			t.Fatal("unknown/unrepresentable tick admitted", tick, q)
		}
	}
	if q, err := limitQuotation(.001, .01, true); err == nil || q != nil {
		t.Fatal("positive buy limit below first tick became an order", q)
	}
}

func TestSDKMarketOrderDoesNotRequirePriceTick(t *testing.T) {
	for _, buy := range []bool{false, true} {
		r := OrderRequest{RequestID: "11111111-1111-4111-8111-111111111111", Ticker: "A", Shares: 20, IsBuy: buy}
		req, err := buildPostOrderRequest(r, figiInfo{Figi: "offline-A", Lot: 10}, "offline-account")
		if err != nil || req.Price != nil || req.OrderType != pb.OrderType_ORDER_TYPE_MARKET || req.Quantity != 2 || req.OrderId != r.RequestID {
			t.Fatal("market contract changed", req, err)
		}
	}
}

func TestCachedLotUnknownIsNotUnitLot(t *testing.T) {
	for _, b := range []*Tinkoff{nil, {}, {figis: map[string]figiInfo{"A": {Lot: -1}}}} {
		if b.Lot("A") != 0 {
			t.Fatal("missing lot became known")
		}
		if _, ok := b.CachedInstrumentMetadata("A"); ok {
			t.Fatal("missing instrument metadata became known")
		}
	}
}

type constructedCapitalBroker struct {
	Broker
	positions []Position
	quote     Quote
	cash      float64
}

func (b *constructedCapitalBroker) Positions() ([]Position, error)  { return b.positions, nil }
func (b *constructedCapitalBroker) Balance() (float64, error)       { return b.cash, nil }
func (b *constructedCapitalBroker) Quote(string) (Quote, error)     { return b.quote, nil }
func (b *constructedCapitalBroker) WorkingOrders() ([]Order, error) { return nil, nil }

func TestConstructedOrderCapitalUsesFinalRoundedPrice(t *testing.T) {
	input := OrderRequest{RequestID: "11111111-1111-4111-8111-111111111111", Ticker: "A", Shares: 20, Limit: 100.014}
	req, err := buildPostOrderRequest(input, figiInfo{Figi: "offline-A", Lot: 10, MinStep: .01}, "offline-account")
	if err != nil {
		t.Fatal(err)
	}
	b := &constructedCapitalBroker{quote: Quote{Bid: 100, Ask: 100.01, At: time.Now()}, cash: 10000}
	// The old input price fits 2000.30 RUB; the constructed sell minimum
	// 100.02 * 20 = 2000.40 does not. This is a fake preflight, no short/order.
	if err := checkCapitalWithBroker(b, 2000.30, input.Ticker, input.Shares, input.Limit, input.IsBuy); err != nil {
		t.Fatal("control must distinguish the old price", err)
	}
	if err := checkConstructedOrderCapital(b, 2000.30, input, req); err == nil {
		t.Fatal("rounded request escaped capital limit")
	}
	if err := checkConstructedOrderCapital(b, 2000.40, input, req); err != nil {
		t.Fatal("exact allowed notional rejected", err)
	}
}

func TestConstructedOrderCapitalPreservesMarketReduction(t *testing.T) {
	b := &constructedCapitalBroker{positions: []Position{{Ticker: "A", Qty: 20, AvgPrice: 100}}}
	r := OrderRequest{RequestID: "11111111-1111-4111-8111-111111111111", Ticker: "A", Shares: 20}
	req, err := buildPostOrderRequest(r, figiInfo{Figi: "offline-A", Lot: 10}, "offline-account")
	if err != nil || checkConstructedOrderCapital(b, 0, r, req) != nil {
		t.Fatal("verified market reduction changed", err)
	}
	if err := checkConstructedOrderCapital(b, 0, r, nil); err == nil {
		t.Fatal("missing constructed request accepted")
	}
}
