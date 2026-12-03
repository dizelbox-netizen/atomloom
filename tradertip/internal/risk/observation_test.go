package risk

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestRiskObservationMatchesOriginalUpdateAndEntry(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxDrawdown = .12
	at := time.Date(2026, 11, 10, 12, 0, 0, 0, MSK)
	a, b := New(cfg), New(cfg)
	for i, equity := range []float64{10000, 10200, 9900, 9500, 11000, 8000, 0, -100, 10000} {
		when := at.Add(time.Duration(i) * time.Hour)
		expected := a.Update(equity, when)
		actual, observation := b.UpdateObserved(equity, when)
		if !EqualObservedState(actual, expected) || VerifyUpdateObservation(observation) != nil {
			t.Fatal(i, actual, expected)
		}
		var round UpdateObservation
		raw, _ := json.Marshal(observation)
		if json.Unmarshal(raw, &round) != nil || VerifyUpdateObservation(round) != nil {
			t.Fatal("serialized observation did not replay", i)
		}
		entry, observed := b.CanEnterObserved(when)
		if entry != a.CanEnter(when) || VerifyEntryObservation(observed) != nil {
			t.Fatal("entry changed", i, entry)
		}
	}
}

func TestRiskObservationOwnsBlackoutsAndNativeRefusals(t *testing.T) {
	at := time.Date(2026, 11, 10, 12, 0, 0, 0, MSK)
	cfg := DefaultConfig()
	cfg.Blackouts = []string{"2026-11-11"}
	e := New(cfg)
	e.Update(10000, at)
	entry, observation := e.CanEnterObserved(at)
	if !entry.Allow {
		t.Fatal(entry)
	}
	observation.Config.Blackouts[0] = "2026-11-10"
	if !e.CanEnter(at).Allow || e.Config().Blackouts[0] != "2026-11-11" || VerifyEntryObservation(observation) == nil {
		t.Fatal("owned config or native check failed")
	}
	_, update := e.UpdateObserved(9500, at)
	if !update.After.Halted {
		t.Fatal("daily loss was not observed")
	}
	update.After.Halted = false
	if VerifyUpdateObservation(update) == nil {
		t.Fatal("rewritten risk result passed")
	}
}

func TestRiskObservationBudgetDoesNotAlterActualRule(t *testing.T) {
	at := time.Date(2026, 11, 10, 12, 0, 0, 0, MSK)
	cfg := DefaultConfig()
	cfg.Blackouts = make([]string, 4097)
	cfg.Blackouts[len(cfg.Blackouts)-1] = "2026-11-10"
	e := New(cfg)
	state, update := e.UpdateObserved(10000, at)
	if update.Issue == "" || VerifyUpdateObservation(update) == nil || !EqualObservedState(state, e.State()) {
		t.Fatal("oversized evidence became verified")
	}
	entry, observation := e.CanEnterObserved(at)
	if entry.Allow || entry != e.CanEnter(at) || observation.Issue == "" || VerifyEntryObservation(observation) == nil {
		t.Fatal("observation limit changed blackout rule")
	}
}

func TestRiskObservationConcurrentCallsRetainTheirAtomicInputs(t *testing.T) {
	e := New(DefaultConfig())
	at := time.Date(2026, 11, 10, 12, 0, 0, 0, MSK)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, update := e.UpdateObserved(10000+float64(i), at)
			if err := VerifyUpdateObservation(update); err != nil {
				t.Error(err)
			}
			_, entry := e.CanEnterObserved(at)
			if err := VerifyEntryObservation(entry); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
}

func TestRiskObservationReplayUsesExactPriorState(t *testing.T) {
	e := New(DefaultConfig())
	at := time.Date(2026, 11, 10, 12, 0, 0, 0, MSK)
	e.st = State{Day: at, Halted: true, HaltReason: "test retained halt", DayStart: 0}
	before := e.st
	_, observed := e.UpdateObserved(10000, at)
	if !reflect.DeepEqual(observed.Before, before) || VerifyUpdateObservation(observed) != nil || !observed.After.Halted {
		t.Fatal("recovery normalization replaced exact input")
	}
}
