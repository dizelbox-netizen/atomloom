package main

import (
	"bytes"
	"encoding/json"
	"fmt"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
)

func rejectedBasketCache(reason string) *backtest.SignalCache {
	return &backtest.SignalCache{ByTk: map[string][]backtest.CachedBar{}, InputError: reason}
}

func precomputeBasketResearchSignals(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.SignalCache {
	if e := requireBasketResearchDeclaration(); e != nil {
		return rejectedBasketCache(e.Error())
	}
	return precomputeDeclaredBasketSignals(basketResearchSession.Snapshot(), basketResearchConfig.Snapshot(), ind, stocks, p)
}

func precomputeDeclaredBasketSignals(store *researchstore.Store, raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) (cache *backtest.SignalCache) {
	if store == nil {
		return rejectedBasketCache("recorded research session required for signal computation")
	}
	attempt, e := store.Begin("SIGNAL_CACHE")
	if e != nil {
		return rejectedBasketCache("signal STARTED persistence failed")
	}
	finish := func(c *backtest.SignalCache, status string) *backtest.SignalCache {
		encoded, e := json.Marshal(c)
		if e != nil {
			c = rejectedBasketCache("signal result serialization failed")
			encoded, _ = json.Marshal(c)
			status = "FAILED"
		}
		reason := ""
		if status != "TESTED" {
			reason = "signal computation rejected or failed"
		}
		terminal, e := attempt.Finish(status, encoded, reason)
		if e != nil {
			c = rejectedBasketCache("signal terminal persistence failed")
			c.Attempt = &backtest.BasketAttempt{ID: attempt.ID(), CodeID: store.CodeID(), State: "INCOMPLETE"}
			return c
		}
		c.Attempt = &backtest.BasketAttempt{ID: attempt.ID(), CodeID: store.CodeID(), State: status, TerminalHash: terminal, Recorded: true}
		return c
	}
	defer func() {
		if recover() != nil {
			cache = finish(rejectedBasketCache("signal snapshot or strategy exception"), "FAILED")
		}
	}()
	p.Signals = nil
	p.ResearchProfile = nil
	p.RequireResearchProfile = false
	p.RequireMetadataCoverage = true
	parts, e := basketAttemptParts(raw, ind, stocks, p)
	if e != nil {
		return finish(rejectedBasketCache(e.Error()), "FAILED")
	}
	if e = attempt.Capture(parts); e != nil {
		return finish(rejectedBasketCache("signal input persistence failed"), "FAILED")
	}
	frozen, params, e := frozenBasketAttempt(parts)
	if e != nil {
		return finish(rejectedBasketCache("signal snapshot reconstruction failed"), "FAILED")
	}
	d, e := parseBasketResearchDeclaration(parts["declaration"])
	if e != nil {
		return finish(rejectedBasketCache(e.Error()), "REJECTED")
	}
	// Signal validation consumes the same declared physical execution clock as
	// the portfolio. Preserve the captured caller inputs and derive a detached
	// effective configuration from those retained declaration bytes.
	params, e = bindBasketLiquidity(d, params)
	if e != nil {
		return finish(rejectedBasketCache(e.Error()), "REJECTED")
	}
	prepared, e := prepareBasketSources(d, frozen)
	if e != nil {
		return finish(rejectedBasketCache(e.Error()), "REJECTED")
	}
	for _, s := range prepared {
		if len(s.AI) > 0 {
			return finish(rejectedBasketCache("research AI observation provenance adapter required"), "REJECTED")
		}
	}
	cache = backtest.PrecomputeSignals(ind, prepared, params)
	if cache == nil {
		return finish(rejectedBasketCache("signal strategy Set adapter required"), "REJECTED")
	}
	if cache.InputError != "" {
		return finish(cache, "REJECTED")
	}
	var definition bytes.Buffer
	if json.Compact(&definition, parts["definition"]) != nil || cache.Binding == nil || researchstore.Hash(definition.Bytes()) != cache.Binding.DefinitionID {
		return finish(rejectedBasketCache("signal definition changed from captured input"), "FAILED")
	}
	return finish(cache, "TESTED")
}

// A persisted dependency is checked against the exact original cached result,
// not only its self-declared hashes. There is no rebinding or legacy fallback.
func verifyBasketCacheDependency(store *researchstore.Store, cache *backtest.SignalCache) error {
	if cache == nil {
		return nil
	}
	if store == nil || cache.Attempt == nil {
		return fmt.Errorf("recorded signal cache dependency required")
	}
	ref := cache.Attempt
	if !ref.Recorded || ref.State != "TESTED" || ref.CodeID != store.CodeID() || cache.InputError != "" {
		return fmt.Errorf("signal cache dependency is rejected, incomplete or from another declared code")
	}
	state, e := store.Inspect(ref.ID)
	if e != nil {
		return fmt.Errorf("signal cache dependency evidence unavailable")
	}
	if state.State != "TESTED" || state.Start.Kind != "SIGNAL_CACHE" || state.Terminal == nil {
		return fmt.Errorf("signal cache dependency kind or state invalid")
	}
	terminal, e := json.Marshal(state.Terminal)
	if e != nil || researchstore.Hash(terminal) != ref.TerminalHash {
		return fmt.Errorf("signal cache receipt differs from its terminal")
	}
	saved, e := store.Object(state.Terminal.ResultHash)
	if e != nil {
		return e
	}
	copyCache := *cache
	copyCache.Attempt = nil
	encoded, e := json.Marshal(copyCache)
	if e != nil || !bytes.Equal(encoded, saved) {
		return fmt.Errorf("signal cache differs from persisted computation")
	}
	return nil
}
