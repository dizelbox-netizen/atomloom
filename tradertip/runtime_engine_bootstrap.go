package main

import (
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

// Bind the persistent account before attaching any provider capable of latching
// a safety hold. Changing a journal path after its first event is deliberately
// rejected by the independent accounting source; startup must not create that
// ambiguity. RestoreState and behavior Apply still run after module attachment.
func newRuntimeEngine(statePath string, cfg EngineConfig, br broker.Broker, journal *broker.Journal, rk *risk.Engine, cost execution.CostModel, regimeOn bool) *Engine {
	e := NewEngine(cfg, br, journal, rk, cost, regimeOn)
	e.SetStatePath(statePath)
	if statePath == "" {
		e.HoldNewEntries("runtime startup requires a persistent account journal")
	}
	return e
}
