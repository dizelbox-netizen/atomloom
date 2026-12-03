package main

import (
	"bytes"
	"testing"

	"tradertip/internal/sessionstrategy"
)

func TestSessionResearchRecordedCacheAndPortfolioKeepDecisionIdentity(t *testing.T) {
	raw, stocks, p, _ := cacheOrderFixture(t)
	for i := range stocks[0].Candles {
		c := &stocks[0].Candles[i]
		c.Open, c.Close, c.High, c.Low, c.Volume = 100, 100, 100.5, 99.5, 200000
	}
	c := &stocks[0].Candles[59]
	c.Close, c.High, c.Low, c.Volume = 101, 101.2, 99.9, 400000
	ind, err := sessionstrategy.NewOpeningRange(sessionstrategy.DefaultOpeningRangeConfig())
	if err != nil {
		t.Fatal(err)
	}
	store, _ := basketRegistryStore(t)
	cache := precomputeDeclaredBasketSignals(store, raw, ind, stocks, p)
	if cache.InputError != "" || cache.Attempt == nil || !cache.Attempt.Recorded || cache.Attempt.State != "TESTED" ||
		cache.Binding == nil || cache.Binding.DecisionID == "" || len(cache.Decisions["A"]) != 80 || cache.ByTk["A"][59].Sig != 1 {
		t.Fatal("session cache could not cross the recorded boundary", cache.InputError, cache.Attempt)
	}
	i, err := store.Inspect(cache.Attempt.ID)
	if err != nil {
		t.Fatal(err)
	}
	definition, err := store.Object(i.Inputs.Objects["definition"])
	if err != nil || !bytes.Contains(definition, []byte("opening-range-long-v1")) {
		t.Fatal("wrong strategy captured", err)
	}
	if err = verifyBasketCacheDependency(store, cache); err != nil {
		t.Fatal(err)
	}
	p.Signals = cache
	r := runBasketRecordedExperiment(store, raw, ind, stocks, p)
	if r.Full.InputError != "" || r.Attempt == nil || r.Attempt.State != "TESTED" || !r.Attempt.Recorded ||
		r.Full.Research == nil || r.Full.Research.StrategyID != cache.Binding.DefinitionID || r.Full.Research.LiveAuthorized {
		t.Fatal("recorded session result missing or overclaims authority", r.Full.InputError, r.Attempt)
	}
	cache.Decisions["A"][59].Reason = "changed_after_recording"
	if verifyBasketCacheDependency(store, cache) == nil {
		t.Fatal("recorded decision mutation undetected")
	}
	r = runBasketRecordedExperiment(store, raw, ind, stocks, p)
	if r.Full.InputError == "" || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State == "TESTED" {
		t.Fatal("mutated dependency reached an ordinary successful portfolio", r.Full.InputError, r.Attempt)
	}
}
