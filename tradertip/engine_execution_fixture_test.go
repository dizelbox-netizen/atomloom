package main

import (
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

// Execution/accounting fixtures do not depend on the wall-clock session. Keep
// every financial default, and explicitly allow out-of-session fixture orders.
// Session tests use NewEngine with their exact risk configuration instead; no
// production adapter or risk gate has a test bypass or an injected clock.
func newExecutionTestEngine(cfg EngineConfig, br broker.Broker, journal *broker.Journal, rk *risk.Engine, cost execution.CostModel, regimeOn bool) *Engine {
	if rk == nil {
		riskConfig := risk.DefaultConfig()
		riskConfig.TradeOnGap = true
		rk = risk.New(riskConfig)
	}
	return NewEngine(cfg, br, journal, rk, cost, regimeOn)
}
