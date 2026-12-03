package main

import (
	"time"
	"tradertip/internal/proactive"
)

func originalProactiveExit(cfg EngineConfig, ticker string, long bool, at time.Time) *proactive.Branch {
	p := cfg.ProactExits[ticker]
	if p == nil || !p.Matches(ticker, cfg.ProactBranches[ticker], long, at) {
		return nil
	}
	return p.Branch()
}
