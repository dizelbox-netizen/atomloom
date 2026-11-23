// Грид-поиск (перебор комбинаций) для системы самонастройки: одноразовый режим
// --tune-grid-days N. Прогоняет корзинный бэктест (RunBasket) на локальных
// raw-барах для сетки входных порогов и ищет конфигурации, устойчивые на
// отложенном (тестовом) окне — «walk-forward руками»: перебор идёт на train-окне,
// а вердикт выносится только по тестовому окну, которое в переборе не участвовало.
//
// Артефакт: data/tune/grid-report.json (все конфиги + метрики train/test).
// Живые данные симуляции (sim-history, tune-config-sim.json) НЕ трогаются.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

// Флаги грида (регистрируются рядом с --tune-sim-days).
var (
	tuneGridDays    = flag.Int("tune-grid-days", 0, "грид-перебор комбинаций порогов входа на raw-барах за N дней (train+test); 0 — выкл")
	tuneGridTest    = flag.Int("tune-grid-test", 10, "последних торговых дней — тестовое окно (вердикт); остальное — train")
	tuneGridTop     = flag.Int("tune-grid-top", 40, "ограничить вселенную топ-K бумаг по объёму (0 — все 112)")
	tuneGridWorkers = flag.Int("tune-grid-workers", 4, "параллельных прогонов RunBasket")
)

// gridCfg — одна конфигурация перебора (только входные пороги; риск/выходы — база).
type gridCfg struct {
	MinScore    float64
	MaxPos      int
	MinTurnover float64
	TrendBars   int
}

func gridConfigs() []gridCfg {
	var out []gridCfg
	for _, ms := range []float64{0.75, 1.0} {
		for _, mp := range []int{3, 8} {
			for _, mt := range []float64{20000, 150000} {
				for _, tb := range []int{20, 60} {
					out = append(out, gridCfg{MinScore: ms, MaxPos: mp, MinTurnover: mt, TrendBars: tb})
				}
			}
		}
	}
	return out
}

// gridWin — метрики одного окна (train или test).
type gridWin struct {
	N      int     `json:"n"`
	PnL    float64 `json:"pnl"`
	PF     float64 `json:"pf"`
	WinPct float64 `json:"winPct"`
}

// gridRes — результат одного конфига.
type gridRes struct {
	MeasurementScope string                       `json:"measurementScope"`
	Development      *gridWindowResult            `json:"development,omitempty"`
	Validation       *gridWindowResult            `json:"validation,omitempty"`
	FrozenChoice     *gridFrozenChoice            `json:"frozenChoice,omitempty"`
	Selection        gridComboRes                 `json:"selection"`
	Error            string                       `json:"error,omitempty"`
	Research         *backtest.BasketResearchInfo `json:"research,omitempty"`
	ResearchArtifact json.RawMessage              `json:"researchArtifact,omitempty"`
	Cfg              gridCfg                      `json:"cfg"`
	Train            gridWin                      `json:"train"`
	Test             gridWin                      `json:"test"`
	Pass             bool                         `json:"pass"` // тест: PnL ≥ 0 и PF ≥ 1 (зеркало tune.PFFloor)
	Secs             float64                      `json:"secs"`
}

func runTuneGrid(dataRoot string, days int) error {
	if err := requireBasketResearchDeclaration(); err != nil {
		return err
	}
	if *tuneGridWorkers <= 0 {
		return fmt.Errorf("positive grid worker count required")
	}
	cfgs := gridConfigs()
	budgetCfg, cfgErr := readOptCfg(dataRoot)
	if cfgErr != nil {
		return fmt.Errorf("optimizer configuration unavailable: %w", cfgErr)
	}
	maxRuns := budgetCfg.MaxRuns
	if maxRuns > len(cfgs)+1 {
		maxRuns = len(cfgs) + 1
	}
	budget, err := newGridSearchBudget(maxRuns, budgetCfg.MaxMinutes)
	if err != nil {
		return err
	}
	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	if err := json.Unmarshal(cb, &stocks); err != nil {
		return fmt.Errorf("config.json: %w", err)
	}
	lots := map[string]int{}
	if b, err := os.ReadFile(filepath.Join(dataRoot, "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json")); err == nil {
		var lm map[string]struct {
			Lot int `json:"lot"`
		}
		if json.Unmarshal(b, &lm) == nil {
			for tk, m := range lm {
				lots[tk] = m.Lot
			}
		}
	}

	// Свечи грузим ОДИН раз для всех конфигов.
	type loaded struct {
		ticker  string
		lot     int
		candles []moex.Candle
		volume  float64
	}
	var uni []loaded
	for _, s := range stocks {
		candles := simDayCandles(s.Ticker, days+40)
		if len(candles) == 0 {
			continue
		}
		vol := 0.0
		for _, c := range candles {
			vol += float64(c.Volume) * c.Close // оборот в ₽ (не акции) — против копеечных бумаг в топе
		}
		lot := lots[s.Ticker]
		uni = append(uni, loaded{s.Ticker, lot, candles, vol})
	}
	stocksAll := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		stocksAll = append(stocksAll, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: 5, WarmupBars: 240})
	}
	plan, err := newGridResearchPlan(stocksAll, *tuneGridTest, *tuneGridTop)
	if err != nil {
		return err
	}
	cutDay := plan.Window.ValStart
	plan.Budget = &budget.spec

	jobs := make(chan int, len(cfgs))
	results := make([]gridRes, len(cfgs))
	for i, c := range cfgs {
		results[i] = gridRes{Cfg: c, MeasurementScope: gridResearchScope, Error: "not admitted within declared budget", Selection: gridComboRes{Error: "not admitted within declared budget"}}
	}
	var wg sync.WaitGroup
	worker := func() {
		defer wg.Done()
		for ci := range jobs {
			c := cfgs[ci]
			t0 := time.Now()
			riskCfg := risk.Config{PerTradeRisk: 0.008, MaxPosShare: 0.05, MaxShortShare: 0.05, UseVolStop: true, MaxDailyLoss: 0.02}
			p := backtest.BasketParams{
				Initial: 1_000_000,
				Cost:    execution.CostModel{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005},
				Risk:    riskCfg, Trailing: true, MinStopPct: 0.01,
				TakeProfit: true, ManageWinners: true, ManageWinPct: 0.008,
				ScaleOut: true, ScaleFirst: 0.5, Intraday: true,
				GrindPct: 0.003, GrindMins: 30,
				Cooldown: 2, TrendBars: c.TrendBars, RVOLMin: 0.9, MinScore: c.MinScore,
				Short: false, Rebalance: true, TrimThresh: 1.5,
				LastEntryMinute: 1080, NoEntryFirstMin: 60,
				MinEntryPrice: 1.0, MinTurnover: c.MinTurnover, MaxOrderShare: 0.10,
				PanicStopPct: 0.02, MaxVol: 0.2,
				KnifePct: 0.05, PeakPct: 0.12, MinExitProfit: 0.01, EarlyExitLoss: 0.01,
				LossCooldown: 12, MinPositionRub: 1000,
				ContradictThr: 0.35, CompositeGate: 0.15, BounceRelaxGate: 0,
				RvolCompGate: true, RvolCompRvol: 3.0, RvolCompComp: 0,
				MomentumGate: false, BreadthMin: 0.45, VWAPFilter: false,
				MaxPositions: c.MaxPos,
			}
			combo := gridCombo{MinScore: c.MinScore, MaxPositions: c.MaxPos, MinTurnover: c.MinTurnover, TrendBars: c.TrendBars}
			selected := evaluateGridDevelopmentParams(plan, combo, p, nil, runBasketExperiment)
			selected.Desc = fmt.Sprintf("CLI ms %.2f pos %d turnover %.0f trend %d; fixed parameters in profile", c.MinScore, c.MaxPos, c.MinTurnover, c.TrendBars)
			result := gridRes{Cfg: c, MeasurementScope: gridResearchScope, Selection: selected, Development: selected.Development, Research: selected.Research, ResearchArtifact: selected.ResearchArtifact, Error: selected.Error, Secs: time.Since(t0).Seconds()}
			if m := selected.Development; m != nil && m.Metrics != nil {
				v := m.Metrics
				result.Train = gridWin{N: v.Trades, PnL: v.EquityPnL, PF: ratioGridPF(v.ProfitFactor, v.ProfitFactorState)}
				if v.Trades > 0 {
					result.Train.WinPct = 100 * float64(v.Wins) / float64(v.Trades)
				}
			}
			results[ci] = result

		}
	}
	for w := 0; w < *tuneGridWorkers; w++ {
		wg.Add(1)
		go worker()
	}
	for i := range cfgs {
		if !budget.take() {
			break
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	sort.SliceStable(results, func(i, j int) bool { return better(&results[i].Selection, &results[j].Selection) })
	if len(results) == 0 || !gridCandidateUsable(&results[0].Selection) {
		_ = saveGridReport(results, cutDay)
		return fmt.Errorf("no eligible completed development result; rejected attempts retained")
	}
	frozen, err := freezeGridChoice(basketResearchSession.Snapshot(), plan, &results[0].Selection)
	if err != nil {
		return err
	}
	validation := &gridWindowResult{Scope: "separate_frozen_choice_validation_not_untouched_final_test", Error: "declared time budget exhausted before validation"}
	if budget.takeValidation() {
		validation = validateGridChoice(basketResearchSession.Snapshot(), plan, frozen, runBasketExperiment)
	}
	first := &results[0]
	first.FrozenChoice = frozen
	first.Validation = validation
	attachGridValidation(&first.Selection, frozen, validation)
	if validation.Metrics != nil {
		m := validation.Metrics
		first.Test = gridWin{N: m.Trades, PnL: m.EquityPnL, PF: ratioGridPF(m.ProfitFactor, m.ProfitFactorState)}
		if m.Trades > 0 {
			first.Test.WinPct = 100 * float64(m.Wins) / float64(m.Trades)
		}
		first.Pass = validation.eligible() && m.EquityPnL > 0
	}
	for i, r := range results {
		fmt.Printf("%2d. development n=%d equity P/L=%+.2f; %s\n", i+1, r.Train.N, r.Train.PnL, r.Error)
	}
	fmt.Println("Validation evaluated only for the frozen development choice; independent final test and trading approval absent.")
	if err = saveGridReport(results, cutDay); err != nil {
		return err
	}

	return nil
}

// gridSplit делит сделки на train (до cutDay) и test (с cutDay).
func gridSplit(list []backtest.Trade, barT []time.Time, cutDay string) (gridWin, gridWin) {
	var tr, te []float64
	for _, t := range list {
		if t.EntryTime < 0 || t.EntryTime >= len(barT) {
			continue
		}
		day := barT[t.EntryTime].Format("2006-01-02")
		pnl := t.ReturnPct * t.Margin / 100
		if day < cutDay {
			tr = append(tr, pnl)
		} else {
			te = append(te, pnl)
		}
	}
	return gridMetrics(tr), gridMetrics(te)
}

func gridMetrics(pnls []float64) gridWin {
	w := gridWin{N: len(pnls)}
	gw, gl := 0.0, 0.0
	wins := 0
	for _, v := range pnls {
		w.PnL += v
		if v >= 0 {
			gw += v
			wins++
		} else {
			gl -= v
		}
	}
	if gl > 0 {
		w.PF = gw / gl
	}
	if len(pnls) > 0 {
		w.WinPct = 100 * float64(wins) / float64(len(pnls))
	}
	return w
}

func gateWord(pass bool) string {
	if pass {
		return "✓ ГЕЙТ"
	}
	return "—"
}

func saveGridReport(results []gridRes, cutDay string) error {
	rep := map[string]interface{}{
		"builtAt":          time.Now().Format(time.RFC3339),
		"measurementScope": gridResearchScope,
		"cutDay":           cutDay,
		"universeTop":      *tuneGridTop,
		"results":          results,
	}
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join("data", "tune", "grid-report.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
