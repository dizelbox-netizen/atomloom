package main

import (
	"strings"
	"testing"
)

func TestBasketRegistryMissingSessionBlocksBeforeStrategy(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	basketResearchConfig.mu.Lock()
	previous := basketResearchConfig.raw
	basketResearchConfig.raw = string(raw)
	basketResearchConfig.mu.Unlock()
	defer func() {
		basketResearchConfig.mu.Lock()
		basketResearchConfig.raw = previous
		basketResearchConfig.mu.Unlock()
	}()
	calls := 0
	r := runBasketExperiment(basketRequestControl{&calls}, stocks, p)
	if calls != 0 || r.Dates != 0 || !strings.Contains(r.Full.InputError, "--basket-research-session") {
		t.Fatalf("unregistered research attempt executed: calls=%d dates=%d reason=%q", calls, r.Dates, r.Full.InputError)
	}
}
