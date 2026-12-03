package main

import (
	"context"
	"path/filepath"
	"testing"

	"tradertip/internal/proactive"
)

func TestProactivePlacementDoesNotCountFailedOrUncertainRequests(t *testing.T) {
	for _, outcome := range []string{"rejected", "timeout", "accepted"} {
		t.Run(outcome, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "engine.json")
			b := &identityBroker{t: t, path: path, outcome: outcome}
			e := recoveryEngine(t, path, b, nil)
			cfg := proactive.DefaultCfg()
			cfg.RegistryPath = filepath.Join(dir, "branches.jsonl")
			e.cfg.Proactive = proactive.New(cfg)
			e.cfg.ProactBranches = map[string]string{}
			a := Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 101, ProactMul: .5}
			err := e.place(context.Background(), a, nil)
			if (err == nil) != (outcome == "accepted") {
				t.Fatal("unexpected mock placement result", err)
			}
			if outcome == "timeout" && e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1, Price: 100}) == nil {
				t.Fatal("uncertain submission no longer blocks new exposure")
			}
			want := 0
			if outcome == "accepted" {
				want = 1
			}
			if got := e.cfg.Proactive.Stats().Approved; got != want {
				t.Fatalf("%s request falsely counted as an admitted entry: got %d, want %d", outcome, got, want)
			}
			if len(e.cfg.ProactBranches) != 0 {
				t.Fatal("failed request contaminated pending strategy attribution")
			}
			if len(b.requests) != 1 {
				t.Fatal("unexpected retry")
			}
		})
	}
}
