package broker

import (
	"context"
	"math"
	"testing"
)

func TestEvidenceClientRejectsNilContextBeforeSDK(t *testing.T) {
	if _, err := NewEvidenceClient(nil, EvidenceConfig{Token: "fixture", AccountID: "fixture"}); err == nil {
		t.Fatal("nil connection context accepted")
	}
}

func TestEvidenceClientCannotSelectOrCreateAnAccount(t *testing.T) {
	for _, cfg := range []EvidenceConfig{
		{}, {Token: "fixture"}, {Token: "fixture", AccountID: " "},
		{Token: "fixture", AccountID: "fixture", Endpoint: "unknown"},
		{Token: "fixture", AccountID: "fixture", RPS: math.NaN()},
		{Token: "fixture", AccountID: "fixture", RPS: math.Inf(1)},
		{Token: "fixture", AccountID: "fixture", RPS: -1},
	} {
		// Invalid configuration must be rejected before dialing or any SDK call.
		if validateEvidenceConfig(cfg) == nil {
			t.Fatal("invalid collection configuration accepted")
		}
		if _, err := NewEvidenceClient(context.Background(), cfg); err == nil {
			t.Fatal("unsafe connection allowed")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewEvidenceClient(ctx, EvidenceConfig{Token: "fixture", AccountID: "fixture"}); err == nil {
		t.Fatal("cancelled connection allowed")
	}
	if _, ok := any(&EvidenceClient{}).(Broker); ok {
		t.Fatal("read client exposes trading capability")
	}
}
