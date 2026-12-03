package backtest

import (
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func cacheRegressionSetup() (*strategy.Set, []BasketStock, BasketParams) {
	set := strategy.NewSet(strategy.SetConfig{})
	stocks, p := dataContractStocks(), entryCausalParams()
	p.Signals = PrecomputeSignals(set, stocks, p)
	return set, stocks, p
}

func requireCacheInputRejected(t *testing.T, ind interface{}, stocks []BasketStock, p BasketParams) {
	t.Helper()
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError == "" || r.Dates != 0 || r.EntryExecution.Filled != 0 || r.Cash != 10000 {
		t.Fatalf("inconsistent cache reached ordinary simulation: error=%q rows=%d fills=%d cash=%v", r.Full.InputError, r.Dates, r.EntryExecution.Filled, r.Cash)
	}
}

func TestBasketCacheRegressionDifferentHistoryCannotReuseSameLength(t *testing.T) {
	set, stocks, p := cacheRegressionSetup()
	stocks[0].Candles[2].Close = 111
	stocks[0].Candles[2].High = 111
	requireCacheInputRejected(t, set, stocks, p)
}

func TestBasketCacheRegressionDifferentTimesCannotReuseSameLength(t *testing.T) {
	set, stocks, p := cacheRegressionSetup()
	for i := range stocks[0].Candles {
		stocks[0].Candles[i].Begin = stocks[0].Candles[i].Begin.Add(time.Hour)
	}
	requireCacheInputRejected(t, set, stocks, p)
}

func TestBasketCacheRegressionDifferentStrategyCannotReuseSignals(t *testing.T) {
	_, stocks, p := cacheRegressionSetup()
	c := strategy.NewComposite()
	c.BuyThr = .99
	set := strategy.NewSet(strategy.SetConfig{Composite: c})
	requireCacheInputRejected(t, set, stocks, p)
}

func TestBasketCacheRegressionDifferentWindowCannotReuseSignals(t *testing.T) {
	set, stocks, p := cacheRegressionSetup()
	p.EvalWindow = 400
	requireCacheInputRejected(t, set, stocks, p)
}

func TestBasketCacheRegressionMutatedValuesCannotPass(t *testing.T) {
	set, stocks, p := cacheRegressionSetup()
	p.Signals.ByTk["A"][0].Sig = 1
	p.Signals.ByTk["A"][0].Score = 1
	requireCacheInputRejected(t, set, stocks, p)
}

func TestBasketCacheRegressionUnboundManualCacheCannotPass(t *testing.T) {
	set, stocks, p := cacheRegressionSetup()
	p.Signals = &SignalCache{ByTk: p.Signals.ByTk}
	requireCacheInputRejected(t, set, stocks, p)
}

func TestBasketCacheRegressionUnverifiableConsumerCannotPass(t *testing.T) {
	_, stocks, p := cacheRegressionSetup()
	requireCacheInputRejected(t, entryOnceCausal{}, stocks, p)
}
