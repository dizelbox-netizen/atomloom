package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func proactiveExitOpenFixture(t *testing.T, path string) (*Engine, time.Time) {
	t.Helper()
	at := time.Now().In(risk.MSK)
	c := proactiveRuntimeController(t, at)
	acts := proactiveRuntimeActions(c, at)
	if len(acts) != 1 || acts[0].ProactBranch == "" {
		t.Fatal("branch fixture", acts)
	}
	e := recoveryEngine(t, path, &partialThenFullBroker{}, nil)
	e.cfg.Proactive = c
	// Quantity and price stay within the unchanged fixture risk limits.
	a := acts[0]
	a.Shares = 10
	a.Price = 100
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	return e, at
}

func proactiveExitActions(e *Engine, at, opened time.Time) []Action {
	q := mkQuote("SBER", 99.8, 0, 0, strategy.Hold)
	q.PosSince = opened
	cfg := e.cfg
	return decide(cfg, []Quote{q}, map[string]int{"SBER": 5}, 10000, 10000, constLot(""), nil, at, map[string]float64{"SBER": 100}, nil, 0, nil, nil, nil)
}

func requirePinnedFlatExit(t *testing.T, acts []Action) {
	t.Helper()
	for _, a := range acts {
		if !a.IsBuy && a.Shares == 5 && strings.Contains(a.Reason, "флет-выход ветки") {
			return
		}
	}
	t.Fatal("original entry exit plan was lost or replaced", acts)
}

func TestProactiveExitOriginalPlanSurvivesSessionRollover(t *testing.T) {
	e, at := proactiveExitOpenFixture(t, "")
	next := at.AddDate(0, 0, 1)
	e.cfg.Proactive.BeginDay(next.Format("2006-01-02"))
	e.cfg.Proactive.Feed("SBER", next.Format("2006-01-02"), next, 99.8, 100, nil)
	requirePinnedFlatExit(t, proactiveExitActions(e, next, at))
}

func TestProactiveExitOriginalPlanSurvivesRestartWithoutCurrentPlan(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	e, at := proactiveExitOpenFixture(t, path)
	_ = e
	r := recoveryEngine(t, path, &partialThenFullBroker{}, nil)
	r.cfg.Proactive = proactive.NewIsolated(proactive.DefaultCfg())
	r.RestoreState()
	requirePinnedFlatExit(t, proactiveExitActions(r, at.Add(time.Hour), at))
}
