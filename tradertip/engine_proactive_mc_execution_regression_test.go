package main

import (
	"context"
	"path/filepath"
	"testing"

	"tradertip/internal/proactive"
)

func TestMCExecutionMissingEvaluationCannotReachOrderBoundary(t *testing.T) {
	for _, multiplier := range []float64{0, .5} {
		br := &fakeBroker{}
		e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), br, nil)
		cfg := proactive.DefaultCfg()
		cfg.Enabled, cfg.MCSim = true, 128
		e.cfg.Proactive, e.cfg.ProactiveCfg = proactive.NewIsolated(cfg), &cfg
		err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, ProactMul: multiplier}, nil)
		if err == nil || br.buys != 0 {
			t.Errorf("entry bypassed enabled MC through direct placement: multiplier=%v buys=%d err=%v", multiplier, br.buys, err)
		}
	}
}
