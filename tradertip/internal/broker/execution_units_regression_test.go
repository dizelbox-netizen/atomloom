package broker

import (
	"testing"
)

func limitRegressionRequest(buy bool, limit float64, step float64) (*OrderRequest, figiInfo) {
	r := &OrderRequest{RequestID: "11111111-1111-4111-8111-111111111111", Ticker: "A", IsBuy: buy, Shares: 20, Limit: limit}
	return r, figiInfo{Figi: "offline-A", Lot: 10, MinStep: step}
}

func TestExecutionBrokerRegressionBuyMaximumCannotIncrease(t *testing.T) {
	r, info := limitRegressionRequest(true, 100.016, .01)
	q, err := buildPostOrderRequest(*r, info, "offline-account")
	if err != nil || quotationToFloat(q.Price) > r.Limit {
		t.Fatalf("buy maximum increased: request=%+v error=%v", q, err)
	}
}

func TestExecutionBrokerRegressionSellMinimumCannotDecrease(t *testing.T) {
	r, info := limitRegressionRequest(false, 100.014, .01)
	q, err := buildPostOrderRequest(*r, info, "offline-account")
	if err != nil || quotationToFloat(q.Price) < r.Limit {
		t.Fatalf("sell minimum decreased: request=%+v error=%v", q, err)
	}
}

func TestExecutionBrokerRegressionLimitRequiresKnownTick(t *testing.T) {
	r, info := limitRegressionRequest(true, 100, 0)
	if q, err := buildPostOrderRequest(*r, info, "offline-account"); err == nil {
		t.Fatalf("missing tick still constructed a limit: %+v", q)
	}
}

func TestExecutionBrokerRegressionNilCacheReadDoesNotPanic(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Errorf("nil cache getter panicked: %v", recovered)
		}
	}()
	var b *Tinkoff
	if b.Lot("A") != 0 {
		t.Fatal("nil broker invented a lot")
	}
	if _, ok := b.CachedInstrumentMetadata("A"); ok {
		t.Fatal("nil broker invented metadata")
	}
}
