package main

// Индивидуальная самонастройка бумаг (14.10.2026) — CLI --stock-tune=N.
//
// Ответ на запрос «автонастройка должна быть индивидуальной для каждой акции,
// а не группа из 50 параметров одинаково работающая для всех акций»: для
// каждой бумаги строится ПАСПОРТ её исторического движения (ликвидность,
// дневной размах, трендовость, возвратность — internal/tune/stocktune.go), на
// ЕЁ собственных кандидатах входа (Diagnose, сырой NET-форвард) калибруются
// индивидуальные пороги (min-score / RVOL / композит-гейт) с walk-forward
// гейтом: правило живёт, только если ужесточение улучшает OOS-ожидание на
// ОБОИХ непересекающихся тестовых окнах. Только ужесточение.
//
// Результат: data/tune/stock-tune.json + оси «тикер X» в tune-live.json.
// С 19.10.2026 применяется при старте движка И еженощно в 00:30 МСК
// (--stock-tune-daily: движок сам пересчитывает правила и горячо меняет оси;
// CLI --stock-tune остаётся ручным вариантом, запуск при остановленном движке).

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// runStockTuneCLI — пересчёт индивидуальных правил по бумагам.
func runStockTuneCLI(days, top, horizon int, dataDir string, ai *aistrat.AIStrategy) {
	rules, profiles, nCand, err := stockTuneBuild(days, top, horizon, ai)
	if err != nil {
		log.Fatalf("[stock-tune] %v", err)
	}
	// Отчёт.
	base := gridParamsOf(gridBaseCombo())
	fmt.Println("════════ ИНДИВИДУАЛЬНАЯ САМОНАСТРОЙКА БУМАГ ════════")
	fmt.Printf("данных %d дней, бумаг %d (топ по обороту ₽), кандидатов %d; база: min-score %.2f, rvol %.2f, композит-гейт %.2f\n",
		days, len(profiles), nCand, base.MinScore, base.RVOLMin, base.CompositeGate)
	fmt.Printf("бумаг с индивидуальными порогами: %d (гейт: улучшение OOS на обоих тестовых окнах)\n\n", len(rules))
	if len(rules) == 0 {
		fmt.Println("ни одна бумага не получила индивидуального ужесточения — данных/устойчивости недостаточно (честный исход, бумага остаётся на общих порогах)")
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].Ticker < rules[j].Ticker })
	for _, r := range rules {
		pf := profiles[r.Ticker]
		fmt.Printf("  %-6s [%s] ликв %.0f ₽/мин, дневной размах %.1f%%, трендовость %.2f, возвратность %.2f\n",
			r.Ticker, r.Character, pf.Liquidity, pf.RangePct, pf.Trendiness, pf.RevertPct)
		fmt.Printf("         ступени: min-score %+.2f, rvol %+.2f, композит-гейт −%.2f | OOS %+.2f%% → %+.2f%% (тест n=%d)\n",
			float64(r.MinScoreSteps)*0.05, float64(r.RVOLSteps)*0.10, float64(r.CompGateSteps)*0.05, r.BaseExp, r.TunedExp, r.TestN)
	}
	if err := tune.SaveStockTune(dataDir, rules); err != nil {
		log.Fatalf("[stock-tune] сохранение: %v", err)
	}
	log.Printf("[stock-tune] правила сохранены: %s — применяются к осям «тикер X» при старте и еженощно (stock-tune-daily)",
		filepath.Join(dataDir, "tune", "stock-tune.json"))
}

// stockTuneBuild — сбор данных, кандидатов и майнинг индивидуальных правил
// (общий код CLI --stock-tune и еженощного цикла движка, 19.10.2026).
// Ошибки возвращаются (CLI разворачивает в log.Fatalf, цикл — в журнал).
func stockTuneBuild(days, top, horizon int, ai *aistrat.AIStrategy) (rules []tune.StockRule, profiles map[string]tune.StockProfile, nCand int, err error) {
	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	if jerr := json.Unmarshal(cb, &stocks); jerr != nil || len(stocks) == 0 {
		return nil, nil, 0, fmt.Errorf("config.json не читается или пуст")
	}
	type loaded struct {
		ticker  string
		candles []moex.Candle
		minutes []aistrat.Bar
		volume  float64
	}
	var uni []loaded
	for _, s := range stocks {
		minutes := parseRawMinutes(s.Ticker, days+3)
		candles := aggregate5mBars(minutes)
		if len(candles) < 500 {
			continue
		}
		vol := 0.0
		for _, c := range candles {
			vol += float64(c.Volume) * c.Close // оборот в РУБЛЯХ
		}
		uni = append(uni, loaded{s.Ticker, candles, minutes, vol})
	}
	if len(uni) == 0 {
		return nil, nil, 0, fmt.Errorf("нет данных raw за %d дней (ai_strategy_data/raw)", days)
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].volume > uni[j].volume })
	if len(uni) > top {
		uni = uni[:top]
	}
	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		st := backtest.BasketStock{Ticker: u.ticker, Lot: 1, Candles: u.candles, WarmupBars: 240}
		if ai != nil {
			st.AI = aiSignalsFromMinutes(ai, u.ticker, u.minutes, u.candles)
		}
		bsp = append(bsp, st)
	}
	if horizon <= 0 {
		horizon = 30
	}
	log.Printf("[stock-tune] бумаг %d, горизонт %d баров — сбор кандидатов…", len(bsp), horizon)
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	base := gridParamsOf(gridBaseCombo())
	_, pts := backtest.DiagnoseFull(ind, bsp, base, horizon)
	if len(pts) == 0 {
		return nil, nil, 0, fmt.Errorf("кандидатов входа нет — пересчёт невозможен")
	}
	// Кандидаты по тикерам → StockPoint; паспорта бумаг — из их свечей.
	points := map[string][]tune.StockPoint{}
	for _, p := range pts {
		points[p.Ticker] = append(points[p.Ticker], tune.StockPoint{
			Day: p.Day, Score: p.Score, RVOL: p.RVOL, Fwd: p.Fwd,
		})
	}
	profiles = map[string]tune.StockProfile{}
	for _, u := range uni {
		profiles[u.ticker] = tune.ProfileOf(u.ticker, u.candles)
	}
	bScore, bRvol, bGate := base.MinScore, base.RVOLMin, base.CompositeGate
	rules = tune.MineStockRules(points, bScore, bRvol, bGate, 60)
	for i := range rules {
		if pf, ok := profiles[rules[i].Ticker]; ok {
			rules[i].Character = pf.Character()
		}
	}
	return rules, profiles, len(pts), nil
}
