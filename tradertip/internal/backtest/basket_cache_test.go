package backtest

import (
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestBasketCacheValidBindingAndUncachedExecutionAgree(t *testing.T) {
	at := dataContractStocks()[0].Candles[0].Begin
	var cs []moex.Candle
	for i := 0; i < 80; i++ {
		cs = append(cs, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 100+float64(i), 101+float64(i)))
	}
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}
	c := strategy.NewComposite()
	c.Fast, c.Slow, c.MACDFast, c.MACDSlow, c.MACDSignal = 2, 3, 2, 3, 2
	c.BuyThr, c.SellThr = .01, .01
	newSet := func() *strategy.Set {
		return strategy.NewSet(strategy.SetConfig{Composite: c, Enabled: map[string]bool{"композит": true}})
	}
	p := entryCausalParams()
	p.EntryJournal = true
	a := RunBasket(newSet(), stocks, p)
	p.Signals = PrecomputeSignals(newSet(), stocks, p)
	b := RunBasket(newSet(), stocks, p)
	check := b.InputAudit.SignalCache
	if a.EntryExecution.Filled == 0 || a.Full.InputError != "" || b.Full.InputError != "" || check == nil || !check.DeclaredBindingsConsistent || check.SourceIndependentlyAttested || b.InputAudit.EconomicsValidated {
		t.Fatalf("valid execution or binding unavailable/overclaimed: direct=%+v cached=%+v", a, b)
	}
	if a.Cash != b.Cash || a.Full.Capital != b.Full.Capital || !reflect.DeepEqual(a.Positions, b.Positions) || !reflect.DeepEqual(a.EntryEvents, b.EntryEvents) {
		t.Fatalf("cache changed valid execution: direct=%+v cached=%+v", a, b)
	}
}

func TestBasketCacheEveryCachedValueIsBound(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*CachedBar)
	}{
		{"signal", func(c *CachedBar) { c.Sig = 1 }},
		{"score", func(c *CachedBar) { c.Score = .1 }},
		{"sell veto", func(c *CachedBar) { c.MinOppSell = -.1 }},
		{"buy veto", func(c *CachedBar) { c.MaxOppBuy = .1 }},
		{"sell count", func(c *CachedBar) { c.NStrongSell = 1 }},
		{"buy count", func(c *CachedBar) { c.NStrongBuy = 1 }},
		{"bounce", func(c *CachedBar) { c.Bounce = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set, stocks, p := cacheRegressionSetup()
			tc.change(&p.Signals.ByTk["A"][0])
			r := RunBasket(set, stocks, p)
			if r.InputAudit.FailureCodes["cache_values_mismatch"] != 1 || r.Dates != 0 {
				t.Fatalf("modified field reached execution: %+v", r.InputAudit)
			}
		})
	}
}

func TestBasketCacheDigestBindsEachObservationAndMetadataField(t *testing.T) {
	base := signalCacheDataID(dataContractStocks())
	for _, change := range []func(*BasketStock){
		func(s *BasketStock) { s.Ticker = "B" },
		func(s *BasketStock) { s.Lot = 10 },
		func(s *BasketStock) { s.WarmupBars = 1 },
		func(s *BasketStock) { s.IntervalMinutes = 5 },
		func(s *BasketStock) { s.Candles[0].Begin = s.Candles[0].Begin.Add(time.Minute) },
		func(s *BasketStock) { s.Candles[0].Open++ },
		func(s *BasketStock) { s.Candles[0].High++ },
		func(s *BasketStock) { s.Candles[0].Low-- },
		func(s *BasketStock) { s.Candles[0].Close++ },
		func(s *BasketStock) { s.Candles[0].Volume++ },
	} {
		s := dataContractStocks()
		change(&s[0])
		if signalCacheDataID(s) == base {
			t.Fatal("changed input observation omitted from cache identity")
		}
	}
}

func TestBasketCacheDigestIgnoresBasketOrderingAndTimeZoneRepresentation(t *testing.T) {
	s := dataContractStocks()
	b := dataContractStocks()[0]
	b.Ticker = "B"
	s = append(s, b)
	base := signalCacheDataID(s)
	s[0], s[1] = s[1], s[0]
	for i := range s[0].Candles {
		s[0].Candles[i].Begin = s[0].Candles[i].Begin.UTC()
	}
	if signalCacheDataID(s) != base {
		t.Fatal("equivalent instrument ordering/time instants changed identity")
	}
}

func TestBasketCacheUniverseAndEmptyInstrumentPresenceAreBound(t *testing.T) {
	set, stocks, p := cacheRegressionSetup()
	p.Signals.ByTk["EXTRA"] = nil
	r := RunBasket(set, stocks, p)
	if r.InputAudit.FailureCodes["cache_universe_mismatch"] != 1 {
		t.Fatalf("extra cache ticker was ignored: %+v", r.InputAudit)
	}
	stocks = []BasketStock{{Ticker: "EMPTY", Lot: 1, IntervalMinutes: 1}}
	p = entryCausalParams()
	p.Signals = PrecomputeSignals(set, stocks, p)
	r = RunBasket(set, stocks, p)
	if r.Full.InputError != "" || r.InputAudit.SignalCache == nil || !r.InputAudit.SignalCache.DeclaredBindingsConsistent {
		t.Fatalf("valid empty tape lost binding: %+v", r)
	}
	delete(p.Signals.ByTk, "EMPTY")
	r = RunBasket(set, stocks, p)
	if r.InputAudit.FailureCodes["cache_universe_mismatch"] != 1 {
		t.Fatalf("absent empty instrument indistinguishable from declared one: %+v", r.InputAudit)
	}
}

func TestBasketCacheInvalidBindingAndValuesAreRejected(t *testing.T) {
	for _, change := range []func(*SignalCache){
		func(c *SignalCache) { c.Binding.Schema = "unknown" },
		func(c *SignalCache) { c.Binding.DataID = "bad" },
		func(c *SignalCache) { c.Binding.DefinitionID = "bad" },
		func(c *SignalCache) { c.Binding.ValuesID = "bad" },
		func(c *SignalCache) { c.ByTk["A"][0].Sig = 3 },
		func(c *SignalCache) { c.ByTk["A"][0].Score = math.NaN() },
		func(c *SignalCache) { c.ByTk["A"][0].MinOppSell = math.Inf(1) },
		func(c *SignalCache) { c.ByTk["A"][0].MaxOppBuy = 2 },
	} {
		set, stocks, p := cacheRegressionSetup()
		change(p.Signals)
		requireCacheInputRejected(t, set, stocks, p)
	}
}

func TestBasketCacheConstructorRejectsInvalidDefinitionAndNegativeWindow(t *testing.T) {
	s := dataContractStocks()
	p := entryCausalParams()
	var absent *strategy.Set
	c := PrecomputeSignals(absent, s, p)
	if c == nil || c.InputError == "" || c.Binding != nil {
		t.Fatalf("nil strategy constructed a trusted cache: %+v", c)
	}
	p.EvalWindow = -1
	c = PrecomputeSignals(strategy.NewSet(strategy.SetConfig{}), s, p)
	if c.InputError == "" || c.Binding != nil {
		t.Fatalf("negative window was normalized silently: %+v", c)
	}
}

func TestBasketCacheDefinitionChangeAfterPrecomputeIsRejected(t *testing.T) {
	comp := strategy.NewComposite()
	set := strategy.NewSet(strategy.SetConfig{Composite: comp})
	s, p := dataContractStocks(), entryCausalParams()
	p.Signals = PrecomputeSignals(set, s, p)
	comp.Veto = "RSI2"
	r := RunBasket(set, s, p)
	if r.InputAudit.FailureCodes["cache_strategy_mismatch"] != 1 || r.Dates != 0 {
		t.Fatalf("strategy mutated after precompute passed: %+v", r.InputAudit)
	}
}

func TestBasketCacheBreakoutRuntimeStateAndReturnedAuditDoNotAlias(t *testing.T) {
	set, stocks, p := cacheRegressionSetup()
	set.SetBreakoutWindow(false)
	r := RunBasket(set, stocks, p)
	if r.Full.InputError != "" || r.InputAudit.SignalCache == nil {
		t.Fatalf("runtime window invalidated static definition: %+v", r)
	}
	id := r.InputAudit.SignalCache.Binding.DataID
	p.Signals.Binding.DataID = "changed"
	if r.InputAudit.SignalCache.Binding.DataID != id {
		t.Fatal("returned audit aliased mutable caller binding")
	}
}

func TestBasketCacheUnrelatedExecutionParametersMayReuseSignalValues(t *testing.T) {
	set, stocks, p := cacheRegressionSetup()
	p.Cost.CommissionPct = .001
	p.Cost.SpreadPct = .002
	p.Risk.MaxPosShare = .05
	p.LossCooldown = 5
	r := RunBasket(set, stocks, p)
	if r.Full.InputError != "" || r.InputAudit.SignalCache == nil || !r.InputAudit.SignalCache.DeclaredBindingsConsistent {
		t.Fatalf("execution-only parameters invalidated unrelated candle signals: %+v", r)
	}
}
