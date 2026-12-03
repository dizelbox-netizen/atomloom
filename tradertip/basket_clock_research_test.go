package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

func clockResearchFixture(t *testing.T) ([]byte, []backtest.BasketStock, backtest.BasketParams) {
	t.Helper()
	raw, stocks, p := basketRequestFixture(t)
	var declaration basketResearchDeclaration
	if err := json.Unmarshal(raw, &declaration); err != nil {
		t.Fatal(err)
	}
	declaration.Liquidity.ParticipationWindowMinutes = 5
	declaration.Liquidity.ExecutionIntervalMinutes = 1
	declaration.Liquidity.EntryTTLMinutes = 5
	p.Liquidity, p.Risk.MaxDrawdown = declaration.Liquidity, declaration.MaxDrawdown
	first := stocks[0].Candles[0]
	var coarse, fine []moex.Candle
	for i := 0; i < 15; i++ {
		c := first
		c.Begin = first.Begin.Add(time.Duration(i) * time.Minute)
		fine = append(fine, c)
		if i%5 == 0 {
			c.Volume *= 5
			coarse = append(coarse, c)
		}
	}
	stocks[0].Candles, stocks[0].ExecutionCandles, stocks[0].IntervalMinutes = coarse, fine, 5
	raw, err := json.Marshal(declaration)
	if err != nil {
		t.Fatal(err)
	}
	return raw, stocks, p
}

func TestBasketClockResearchCapturePreservesBothTapes(t *testing.T) {
	raw, stocks, p := clockResearchFixture(t)
	parts, err := basketAttemptParts(raw, basketRequestControl{}, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	frozen, cfg, err := frozenBasketAttempt(parts)
	if err != nil || cfg.Liquidity.ExecutionIntervalMinutes != 1 || len(frozen[0].Candles) != 3 || len(frozen[0].ExecutionCandles) != 15 {
		t.Fatal("recorded snapshot lost execution observations", err)
	}
	want, _ := json.Marshal(stocks[0].ExecutionCandles)
	got, _ := json.Marshal(frozen[0].ExecutionCandles)
	if !bytes.Equal(want, got) {
		t.Fatal("physical observations changed in capture")
	}
	stocks[0].ExecutionCandles[6].Close = 50
	if frozen[0].ExecutionCandles[6].Close != 100 {
		t.Fatal("frozen physical tape aliases the caller")
	}
}

func TestBasketClockResearchRecordedRunDetachesPhysicalTape(t *testing.T) {
	raw, stocks, p := clockResearchFixture(t)
	store, _ := basketRegistryStore(t)
	changed := false
	callback := func() {
		if !changed {
			changed = true
			stocks[0].ExecutionCandles[6].Open = 50
			stocks[0].ExecutionCandles[6].High = 50
			stocks[0].ExecutionCandles[6].Low = 50
			stocks[0].ExecutionCandles[6].Close = 50
		}
	}
	r := runBasketRecordedExperiment(store, raw, basketRegistryControl{before: callback}, stocks, p)
	if !changed || r.Full.InputError != "" || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "TESTED" || r.Clock == nil || len(r.Trades) != 1 || r.Cash != p.Initial {
		t.Fatal("recorded dual-clock experiment did not use its captured input", r.Full.InputError, r.Attempt)
	}
	state, err := store.Inspect(r.Attempt.ID)
	if err != nil {
		t.Fatal(err)
	}
	observations, err := store.Object(state.Inputs.Objects["observations"])
	if err != nil || !bytes.Contains(observations, []byte(`"ExecutionCandles"`)) {
		t.Fatal("minute tape absent from durable content", err)
	}
}

func TestBasketClockResearchDeclarationRequiresCompleteClock(t *testing.T) {
	raw, _, _ := clockResearchFixture(t)
	if _, err := parseBasketResearchDeclaration(raw); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*backtest.BasketLiquidity){
		func(c *backtest.BasketLiquidity) { c.EntryTTLMinutes = 0 },
		func(c *backtest.BasketLiquidity) { c.ExecutionIntervalMinutes = 0 },
		func(c *backtest.BasketLiquidity) { c.ParticipationWindowMinutes = 0 },
		func(c *backtest.BasketLiquidity) { c.ExecutionIntervalMinutes = -1 },
	} {
		var declaration basketResearchDeclaration
		json.Unmarshal(raw, &declaration)
		change(declaration.Liquidity)
		mutated, _ := json.Marshal(declaration)
		if _, err := parseBasketResearchDeclaration(mutated); err == nil {
			t.Fatal("incomplete clock accepted at application boundary")
		}
	}
}
