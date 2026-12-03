package main

import (
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
)

func TestConfigIsolationRegressionEngineCollections(t *testing.T) {
	passport := &behavior.StockBehavior{Ticker: "SBER", Gaps: []behavior.GapStat{{Lo: -2, Hi: -1, N: 100, Mean: 1}}}
	cfg := EngineConfig{Behavior: map[string]*behavior.StockBehavior{"SBER": passport}, BlockedTickers: map[string]bool{"SBER": true}}
	e := NewEngine(cfg, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	passport.Gaps[0].Mean = -5
	cfg.BlockedTickers["SBER"] = false
	if e.cfg.Behavior["SBER"].Gaps[0].Mean != 1 || !e.cfg.BlockedTickers["SBER"] {
		t.Fatal("caller changed engine configuration through collections")
	}
}

func TestConfigIsolationRegressionBehaviorSetter(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	input := map[string]*behavior.StockBehavior{"SBER": {Ticker: "SBER", StreakUp: []behavior.StreakStat{{K: 2, N: 200, Mean: 1}}}}
	e.SetBehavior(input)
	input["SBER"].StreakUp[0].Mean = -2
	delete(input, "SBER")
	if e.cfg.Behavior["SBER"] == nil || e.cfg.Behavior["SBER"].StreakUp[0].Mean != 1 {
		t.Fatal("behavior setter retained producer-owned state")
	}
}

func TestConfigIsolationRegressionRulesSetter(t *testing.T) {
	r := &proactive.Rules{Schema: proactive.RulesSchema, Rules: []proactive.Rule{{Name: "S2_scale_out", Action: "exit_partial", ScalePct: .5}}}
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	e.SetProactiveRules(r)
	r.Enable("S2_scale_out")
	r.Rules[0].ScalePct = .9
	if e.proactiveRules.Enabled("S2_scale_out") || e.proactiveRules.ScalePct("S2_scale_out") != .5 {
		t.Fatal("producer activated or changed attached rules")
	}
}

func TestConfigIsolationRegressionProactiveParameters(t *testing.T) {
	pc := proactive.DefaultCfg()
	pc.MCSim = 0
	e := NewEngine(EngineConfig{ProactiveCfg: &pc}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	pc.MCSim = 99
	pc.Forbidden[0].From = 500
	if e.cfg.ProactiveCfg.MCSim != 0 || e.cfg.ProactiveCfg.Forbidden[0].From == 500 {
		t.Fatal("caller changed engine's proactive configuration")
	}
}

func TestConfigIsolationRegressionSessionInputAndGetter(t *testing.T) {
	cfg := intraday.DefaultConfig()
	cfg.HoldOvernight = []string{"SBER"}
	s := intraday.New(cfg)
	cfg.HoldOvernight[0] = "GAZP"
	if s.Config().HoldOvernight[0] != "SBER" {
		t.Fatal("constructor input changed reported session policy")
	}
	view := s.Config()
	view.HoldOvernight[0] = "LKOH"
	if s.Config().HoldOvernight[0] != "SBER" || !s.HoldOvernight("SBER") || s.HoldOvernight("LKOH") {
		t.Fatal("getter aliases session policy or disagrees with execution")
	}
}

func TestConfigIsolationRegressionControllerWindow(t *testing.T) {
	cfg := proactive.DefaultCfg()
	cfg.Enabled = true
	cfg.Forbidden = []proactive.ForbiddenWin{{From: 0, To: 10, Reason: "original"}}
	c := proactive.New(cfg)
	at := time.Date(2026, 9, 3, 10, 5, 0, 0, risk.MSK)
	c.SetBudget(.03, 1_000_000)
	c.Feed("SBER", "2026-09-03", at, 100, 1000, map[string]proactive.DayAgg{"2026-09-02": {High: 105, Low: 95, VWAP: 100, ATR: 1, MedianVol: 1000, Close: 100}})
	ok, why, _, _ := c.Filter("SBER", "2026-09-03", at, 100, 1, 0)
	if ok || !strings.Contains(why, "original") {
		t.Fatal("fixture did not exercise the forbidden window", why)
	}
	cfg.Forbidden[0] = proactive.ForbiddenWin{From: 100, To: 110, Reason: "changed"}
	after, reason, _, _ := c.Filter("SBER", "2026-09-03", at, 100, 1, 0)
	if ok != after || why != reason {
		t.Fatal("external slice mutation changed forbidden-window decisions")
	}
}

func TestConfigIsolationRegressionAIConstructor(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.DataDir = t.TempDir()
	cfg.Shape.PathHorizons = []int{6, 12}
	want := cfg.StrategyNames[0]
	s := aistrat.NewAIStrategy(cfg, nil)
	cfg.StrategyNames[0] = "changed"
	cfg.Shape.AmpByH[0] = 99
	cfg.Shape.PathHorizons[0] = 99
	got := s.Config()
	if got.StrategyNames[0] != want || got.Shape.AmpByH[0] == 99 || got.Shape.PathHorizons[0] != 6 {
		t.Fatal("AI constructor retained mutable feature-order or forecast parameters")
	}
}

func TestConfigIsolationRegressionAIGetter(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.DataDir = t.TempDir()
	cfg.Shape.PathHorizons = []int{6, 12}
	s := aistrat.NewAIStrategy(cfg, nil)
	view := s.Config()
	view.StrategyNames[0] = "changed"
	view.Shape.AmpByH[0] = 99
	view.Shape.PathHorizons[0] = 99
	got := s.Config()
	if got.StrategyNames[0] != cfg.StrategyNames[0] || got.Shape.AmpByH[0] == 99 || got.Shape.PathHorizons[0] != 6 {
		t.Fatal("AI getter exposed mutable feature-order or forecast parameters")
	}
}
