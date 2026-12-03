package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestBasketPolicyCacheThresholdMatchesUncached(t *testing.T) {
	makeSet := func() *strategy.Set {
		c := strategy.NewComposite()
		c.Fast, c.Slow, c.MACDFast, c.MACDSlow, c.MACDSignal = 2, 3, 2, 3, 2
		c.BuyThr, c.SellThr = .01, .01
		return strategy.NewSet(strategy.SetConfig{Composite: c, Enabled: map[string]bool{"композит": true}})
	}
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	var input []strategy.Candle
	for i := 0; i < 32; i++ {
		price := 100 + float64(i)
		cs = append(cs, moex.Candle{Begin: at.Add(time.Duration(i) * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 100000})
		input = append(input, strategy.Candle{High: price, Low: price, Close: price, Volume: 100000})
	}
	set := makeSet()
	sig, rawScore, _ := set.AggregateFrom(set.EvaluateAll(input[:31]))
	if sig != strategy.Buy {
		t.Fatal("nontrivial boundary control has no buy")
	}
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, WarmupBars: 31, Candles: cs}}
	p := entryCausalParams()
	p.EntryJournal = true
	cache := PrecomputeSignals(makeSet(), stocks, p)
	threshold := rawScore
	if float64(cache.ByTk["A"][30].Score) > rawScore {
		threshold = math.Nextafter(rawScore, math.Inf(1))
	}
	p.MinScore = threshold
	plain := RunBasket(makeSet(), stocks, p)
	p.Signals = cache
	cached := RunBasket(makeSet(), stocks, p)
	if plain.Full.InputError != "" || cached.Full.InputError != "" || plain.EntryExecution.Filled != cached.EntryExecution.Filled || plain.Cash != cached.Cash {
		t.Fatalf("rounding changed a threshold decision: raw=%.17g cached=%.17g threshold=%.17g fills=%d/%d cash=%v/%v", rawScore, cache.ByTk["A"][30].Score, threshold, plain.EntryExecution.Filled, cached.EntryExecution.Filled, plain.Cash, cached.Cash)
	}
}
