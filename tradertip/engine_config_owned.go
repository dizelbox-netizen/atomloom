package main

import (
	"maps"

	"tradertip/internal/behavior"
	"tradertip/internal/proactive"
)

// The controller remains a runtime dependency with its own owned immutable
// configuration. All parameter and initial-state collections below are copied.
// This is not publication, validation or a clone of a broker/whole Engine.
func ownEngineConfig(c EngineConfig) EngineConfig {
	c.Behavior = behavior.CloneMap(c.Behavior)
	c.ProactiveRules = c.ProactiveRules.Clone()
	if c.ProactiveCfg != nil {
		pc := c.ProactiveCfg.Clone()
		c.ProactiveCfg = &pc
	}
	c.ProactBranches = maps.Clone(c.ProactBranches)
	c.ProactExits = proactive.CloneEntryExits(c.ProactExits)
	c.ProactiveScaled = maps.Clone(c.ProactiveScaled)
	c.ProactivePeak = maps.Clone(c.ProactivePeak)
	c.BehaviorPriors = maps.Clone(c.BehaviorPriors)
	c.BlockedTickers = maps.Clone(c.BlockedTickers)
	return c
}
