package main

import (
	"context"
	"fmt"
	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
)

// Bind to actual SDK bootstrap identity, not merely a requested command-line
// flag/account. No broker RPC, release write, capital or execution mode change.
func loadAISandboxGeneration(ctx context.Context, ai *aistrat.AIStrategy, br broker.Broker, kind string, sandbox, live bool) error {
	if ai == nil || br == nil || kind != "tinkoff" || !sandbox || live {
		return aistrat.ErrSandboxModelNotAdmitted
	}
	identity, ok := br.(interface {
		Live() bool
		SelectedAccountID() string
	})
	if !ok || identity.Live() {
		return fmt.Errorf("actual sandbox broker identity unavailable")
	}
	return ai.LoadSandboxAdmissionContext(ctx, aistrat.SandboxAccountScope{Broker: "tinkoff", Account: identity.SelectedAccountID()})
}
