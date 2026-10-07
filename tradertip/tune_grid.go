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
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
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
	Cfg   gridCfg `json:"cfg"`
	Train gridWin `json:"train"`
	Test  gridWin `json:"test"`
	Pass  bool    `json:"pass"` // тест: PnL ≥ 0 и PF ≥ 1 (зеркало tune.PFFloor)
	Secs  float64 `json:"secs"`
}

func runTuneGrid(dataRoot string, days int) error {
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
		if len(candles) < 500 {
			continue
		}
		vol := 0.0
		for _, c := range candles {
			vol += float64(c.Volume) * c.Close // оборот в ₽ (не акции) — против копеечных бумаг в топе
		}
		lot := lots[s.Ticker]
		if lot <= 0 {
			lot = 1
		}
		uni = append(uni, loaded{s.Ticker, lot, candles, vol})
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].volume > uni[j].volume })
	if *tuneGridTop > 0 && len(uni) > *tuneGridTop {
		uni = uni[:*tuneGridTop]
	}
	log.Printf("[tune-grid] вселенная: %d бумаг (топ по объёму), дней %d (из них тест %d), конфигов %d, воркеров %d",
		len(uni), days, *tuneGridTest, len(gridConfigs()), *tuneGridWorkers)

	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		bsp = append(bsp, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, WarmupBars: 240})
	}

	// Общая шкала баров — только для маппинга «индекс сделки → день входа».
	barT := make([]time.Time, 0, 1<<20)
	for _, u := range uni {
		for _, c := range u.candles {
			barT = append(barT, c.Begin)
		}
	}
	sort.Slice(barT, func(i, j int) bool { return barT[i].Before(barT[j]) })

	// Граница train/test: последние K различных дней шкалы — тест.
	daySet := map[string]bool{}
	var dayList []string
	for _, t := range barT {
		d := t.Format("2006-01-02")
		if !daySet[d] {
			daySet[d] = true
			dayList = append(dayList, d)
		}
	}
	sort.Strings(dayList)
	cutIdx := len(dayList) - *tuneGridTest
	if cutIdx < 1 {
		return fmt.Errorf("тестовое окно шире данных: дней %d, тест %d", len(dayList), *tuneGridTest)
	}
	cutDay := dayList[cutIdx]
	log.Printf("[tune-grid] train до %s включительно, test с %s", dayList[cutIdx-1], cutDay)

	cfgs := gridConfigs()
	jobs := make(chan int, len(cfgs))
	results := make([]gridRes, len(cfgs))
	var wg sync.WaitGroup
	worker := func() {
		defer wg.Done()
		for ci := range jobs {
			c := cfgs[ci]
			t0 := time.Now()
			ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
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
			res := backtest.RunBasket(ind, bsp, p)
			log.Printf("[tune-grid] DEBUG конфиг %d: сделок=%d ret=%.2f%%", ci+1, len(res.Trades), res.Full.TotalRetPct)
			r := gridRes{Cfg: c}
			r.Train, r.Test = gridSplit(res.Trades, barT, cutDay)
			r.Pass = r.Test.PnL >= 0 && r.Test.PF >= 1.0
			r.Secs = time.Since(t0).Seconds()
			results[ci] = r
			log.Printf("[tune-grid] конфиг %d/%d: ms=%.2f pos=%d turn=%.0f trend=%d | train n=%d pnl=%+.0f pf=%.2f | test n=%d pnl=%+.0f pf=%.2f %s",
				ci+1, len(cfgs), c.MinScore, c.MaxPos, c.MinTurnover, c.TrendBars,
				r.Train.N, r.Train.PnL, r.Train.PF, r.Test.N, r.Test.PnL, r.Test.PF, gateWord(r.Pass))
		}
	}
	for w := 0; w < *tuneGridWorkers; w++ {
		wg.Add(1)
		go worker()
	}
	for i := range cfgs {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		if results[i].Test.PnL != results[j].Test.PnL {
			return results[i].Test.PnL > results[j].Test.PnL
		}
		return results[i].Test.PF > results[j].Test.PF
	})
	passed := 0
	fmt.Println()
	for i, r := range results {
		if r.Pass {
			passed++
		}
		fmt.Printf("%2d. ms=%.2f pos=%2d turn=%6.0f trend=%2d | train n=%4d pnl=%+9.0f pf=%.2f | test n=%4d pnl=%+9.0f pf=%5.2f %s\n",
			i+1, r.Cfg.MinScore, r.Cfg.MaxPos, r.Cfg.MinTurnover, r.Cfg.TrendBars,
			r.Train.N, r.Train.PnL, r.Train.PF, r.Test.N, r.Test.PnL, r.Test.PF, gateWord(r.Pass))
	}
	fmt.Printf("\nИтог: прошли тест-гейт (PnL≥0 и PF≥1 на отложенном окне): %d из %d\n", passed, len(results))
	if err := saveGridReport(results, cutDay); err != nil {
		log.Printf("WARN grid-report: %v", err)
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
		"builtAt":     time.Now().Format(time.RFC3339),
		"cutDay":      cutDay,
		"universeTop": *tuneGridTop,
		"results":     results,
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
