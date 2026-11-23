package main

// Individual stock research proposes development hypotheses and records later
// forward-label diagnostics. It does not approve or apply a trading policy.

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// runStockTuneCLI — пересчёт индивидуальных правил по бумагам.
func runStockTuneCLI(days, top, horizon int, dataDir string, ai *aistrat.AIStrategy) {
	rules, profiles, nCand, err := stockTuneBuild(days, top, horizon, ai, dataDir)
	if err != nil {
		log.Fatalf("[stock-tune] %v", err)
	}
	// Отчёт.
	base := gridParamsOf(gridBaseCombo())
	fmt.Println("════════ ИНДИВИДУАЛЬНАЯ САМОНАСТРОЙКА БУМАГ ════════")
	fmt.Printf("данных %d дней, бумаг %d (топ по обороту ₽), кандидатов %d; база: min-score %.2f, rvol %.2f, композит-гейт %.2f\n",
		days, len(profiles), nCand, base.MinScore, base.RVOLMin, base.CompositeGate)
	fmt.Printf("гипотез development: %d (поздние окна содержат только диагностику forward labels)\n\n", len(rules))
	if len(rules) == 0 {
		fmt.Println("ни одна бумага не получила индивидуального ужесточения — данных/устойчивости недостаточно (честный исход, бумага остаётся на общих порогах)")
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].Ticker < rules[j].Ticker })
	for _, r := range rules {
		pf := profiles[r.Ticker]
		fmt.Printf("  %-6s [%s] ликв %.0f ₽/мин, дневной размах %.1f%%, трендовость %.2f, возвратность %.2f\n",
			r.Ticker, r.Character, pf.Liquidity, pf.RangePct, pf.Trendiness, pf.RevertPct)
		fmt.Printf("         ступени: min-score %+.2f, rvol %+.2f, композит-гейт −%.2f | %s\n",
			float64(r.MinScoreSteps)*0.05, float64(r.RVOLSteps)*0.10, float64(r.CompGateSteps)*0.05, stockRuleDiagnosticText(r))
	}
	if err := tune.SaveStockTune(dataDir, rules); err != nil {
		log.Fatalf("[stock-tune] сохранение: %v", err)
	}
	log.Printf("[stock-tune] правила сохранены: %s — исследовательские предложения; применение требует независимого выпуска",
		filepath.Join(dataDir, "tune", "stock-tune.json"))
}

// stockTuneBuild — сбор данных, кандидатов и майнинг индивидуальных правил
// (общий код CLI --stock-tune и еженощного цикла движка, 19.10.2026).
// Ошибки возвращаются (CLI разворачивает в log.Fatalf, цикл — в журнал).
func stockTuneBuild(days, top, horizon int, ai *aistrat.AIStrategy, roots ...string) (rules []tune.StockRule, profiles map[string]tune.StockProfile, nCand int, err error) {
	if e := requireBasketResearchDeclaration(); e != nil {
		return nil, nil, 0, e
	}
	cb, e := os.ReadFile("config.json")
	if e != nil {
		return nil, nil, 0, fmt.Errorf("stock research configuration unavailable")
	}
	var configured []struct {
		Ticker string `json:"ticker"`
	}
	if json.Unmarshal(cb, &configured) != nil || len(configured) == 0 {
		return nil, nil, 0, fmt.Errorf("stock research instrument list empty or invalid")
	}
	var stocks []backtest.BasketStock
	for _, s := range configured {
		minutes := parseRawMinutes(s.Ticker, days+3)
		candles := aggregate5mBars(minutes)
		if len(candles) == 0 {
			continue
		}
		source := backtest.BasketStock{Ticker: s.Ticker, Candles: candles, IntervalMinutes: 5, WarmupBars: 240}
		if ai != nil {
			source.AI = aiSignalsFromMinutes(ai, s.Ticker, minutes, candles)
		}
		stocks = append(stocks, source)
	}
	if horizon <= 0 {
		horizon = 30
	}
	cfg, cfgErr := readOptCfg(optimizerDataRoot(roots))
	if cfgErr != nil {
		return nil, nil, 0, fmt.Errorf("optimizer configuration unavailable: %w", cfgErr)
	}
	report := runStockResearch(basketResearchSession.Snapshot(), basketResearchConfig.Snapshot(), stocks, gridParamsOf(gridBaseCombo()), stockResearchSettings{Top: top, Horizon: horizon, MaxTrials: cfg.MaxRuns, MaxMinutes: cfg.MaxMinutes, PortfolioReplay: true}, func() *strategy.Set { return strategy.NewSet(strategy.SetConfig{}) }, runStockDiagnostic)
	if report.Error != "" {
		return nil, nil, 0, fmt.Errorf("stock research rejected: %s", report.Error)
	}
	if report.Development != nil {
		nCand = report.Development.Signals
	}
	return report.Rules, report.Profiles, nCand, nil
}
