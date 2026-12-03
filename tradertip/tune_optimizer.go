package main

// Слоёный оптимизатор автонастройки (06.10.2026, ТЗ «optimizer layered»).
// Замена плоского грида по 47 осям: слои (входы → выходы → риск → адаптация),
// внутри слоя чанки ≤ ChunkSize осей, перебор в чанке — байесовский TPE-сэмплер
// (чистый Go) или генетический алгоритм (фолбэк/выбор конфигом). Прогон валиден
// только при N_MIN сделках, DD ≤ DD_MAX и дневном убытке в лимите (fitnessOf);
// невалидные в топ не попадают никогда. После слоёв — walk-forward валидация
// топ-K кандидатов на сдвигающихся окнах, поиск плато и проверка чувствительности
// (анти-переобучение), реестр прогонов JSONL с дедупликацией.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/durablefile"
	"tradertip/internal/strategy"
)

// ─── Конфиг (data/tune/optimizer.json) ───────────────────────────────────────

type optCfg struct {
	Strategies          []string `json:"strategies,omitempty"`
	InitialCapital      float64  `json:"initial_capital,omitempty"`
	ProfileRuns         int      `json:"profile_runs"`
	RandomSeed          string   `json:"random_seed,omitempty"`
	SearchObjective     string   `json:"search_objective,omitempty"`
	TPESampler          string   `json:"tpe_sampler,omitempty"`
	ValidationShortlist string   `json:"validation_shortlist,omitempty"`
	Mode                string   `json:"mode"`       // layered (дефолт) | legacy — прежний картезианский грид
	Engine              string   `json:"engine"`     // tpe | ga
	Fit                 FitCfg   `json:"fit"`        // пороги валидности и штрафы
	OptDays             int      `json:"opt_days"`   // окно оптимизации, торговых дней
	ValDays             int      `json:"val_days"`   // валидационное окно, дней
	ShiftDays           int      `json:"shift_days"` // сдвиг окна walk-forward
	Folds               int      `json:"folds"`      // число walk-forward фолдов
	MinDays             int      `json:"min_days"`   // репрезентативность (меньше — запрет «production»)
	MaxRuns             int      `json:"max_total_runs"`
	MaxMinutes          int      `json:"max_time_minutes"`
	PopSize             int      `json:"ga_population"`
	Elitism             int      `json:"ga_elitism"`
	Generations         int      `json:"ga_generations"`
	SeedRandom          int      `json:"seed_random"`   // случайных стартовых точек в чанке
	SeedTop             int      `json:"seed_top"`      // сидов из ТОПа прежних прогонов (ненулевые сделки)
	ChunkSize           int      `json:"chunk_size"`    // активных осей на чанк (≤ 8)
	TopK                int      `json:"top_k"`         // кандидатов на walk-forward
	Finalize            string   `json:"finalize"`      // vote (медиана/большинство) | best
	SensPct             float64  `json:"sens_pct"`      // падение фитнеса при сдвиге ±1 шаг → переобучен
	PlateauPct          float64  `json:"plateau_pct"`   // плато: фитнес ≥ N% от максимума
	Stratify            bool     `json:"stratify"`      // профили «акция × период» (обороты+ATR%)
	MinTestFrac         float64  `json:"min_test_frac"` // доля фолдов с положительным test P/L (0.6)
	WFMinTrades         int      `json:"wf_min_trades"` // мин. сделок на окно WF для валидного вердикта (фаза 2, дефолт 5)
	// Диапазоны ATR-осей (ТЗ п.2: «диапазоны вынести в конфиг»); пусто — дефолт осей.
	ATRStopKs  []float64 `json:"atr_stop_ks"`
	ATRTakeKs  []float64 `json:"atr_take_ks"`
	ATRTrailKs []float64 `json:"atr_trail_ks"`
}

const (
	optSearchNetCapital   = "net_capital"
	optSearchGrossEdge    = "gross_edge"
	optBudgetedTPE        = "budgeted_v1"
	optDistinctTradePaths = "distinct_trades_v1"
)

func optimizerStrategySet(names []string) *strategy.Set {
	enabled := make(map[string]bool, len(names))
	for _, name := range names {
		enabled[name] = true
	}
	return strategy.NewSet(strategy.SetConfig{Enabled: enabled})
}

func optimizerParams(c gridCombo, initial float64) backtest.BasketParams {
	p := gridParamsOf(c)
	p.IntradayCalendarMargins = true
	p.Initial = optimizerInitialCapital(initial)
	return p
}

func optimizerInitialCapital(initial float64) float64 {
	if initial > 0 {
		return initial
	}
	return gridPortfolio
}

func defaultOptCfg() optCfg {
	return optCfg{
		Mode: "layered", Engine: "tpe", Fit: defaultFitCfg(), SearchObjective: optSearchNetCapital, TPESampler: optBudgetedTPE,
		ValidationShortlist: optDistinctTradePaths,
		OptDays:             30, ValDays: 7, ShiftDays: 7, Folds: 3, MinDays: 25,
		MaxRuns: 900, MaxMinutes: 90, ProfileRuns: 60,
		PopSize: 30, Elitism: 5, Generations: 40,
		SeedRandom: 24, SeedTop: 8, ChunkSize: 6, TopK: 10,
		Finalize: "vote", SensPct: 20, PlateauPct: 95,
		Stratify: true, MinTestFrac: 0.6, WFMinTrades: 5,
	}
}

func optCfgPath(roots ...string) string {
	return filepath.Join(optimizerDataRoot(roots), "tune", "optimizer.json")
}

func saveOptCfg(cfg optCfg, roots ...string) error {
	optimizerConfigMu.Lock()
	defer optimizerConfigMu.Unlock()
	return saveOptimizerCfg(optimizerDataRoot(roots), cfg)
}

// ─── Слои осей (имена — из gridAxesAll) ──────────────────────────────────────

const gridHardExitAxis = "жёсткий выход до закрытия, мин"
const optimizerCandleMinutes = 5
const optimizerCandleDuration = optimizerCandleMinutes * time.Minute

var optLayerNames = [][]string{
	// Слой 1 — входные фильтры (ВСЕ модули перебираются категориально,
	// включая выключенные в прежнем гриде momentum/vwap/rvol-композит).
	{"min-score", "rvol", "композит-гейт", "тренд-фильтр SMA", "ширина рынка",
		"кап волатильности", "пик", "нож", "конфликт-вето", "мин-обороты",
		"мин-цена", "без входов первых, мин", "дедлайн входов, мин",
		"моментум-гейт", "vwap-фильтр", "rvol-против-композита",
		"ИИ: мин. rvol", "ИИ-early: мин. rvol", "гейт режима рынка",
		"ослабление ИИ против фона"},
	// Слой 2 — выходы и удержание (+ ATR-нормализация, + внутридневка).
	{"тейк-профит", "скользящий стоп", "мин-стоп", "стоп ×ATR", "тейк ×ATR", "трейл ×ATR",
		"контроль прибыли",
		"допуск контроля прибыли", "первый тейк", "сползание", "окно сползания, мин",
		"мин-прибыль выхода", "ранний убыток выхода", "совет при стопе",
		"внутридневной режим", "запрет входов до закрытия, мин",
		"фиксация прибыли до закрытия, мин", gridHardExitAxis,
		"выход по сильному сигналу", "порог прибыли вых-сигнала"},
	// Слой 3 — риск.
	{"риск на сделку", "дневной лимит убытка", "кап позиции от капитала",
		"панический стоп", "вол-стоп", "макс-позиций", "ребаланс"},
	// Слой 4 — адаптация.
	{"адаптация: серия убытков", "адаптация: масштаб серии", "адаптация: порог WR блока",
		"адаптация: мин. сливов", "адаптация: пробный вход", "адаптация: размер пробного",
		"кулдаун после убытка, баров", "кулдаун между входами, баров"},
}

// optLayerPlan — чанки слоёв в порядке round-robin: слой1[чанк0], слой2[чанк0], …,
// затем слой1[чанк1], … пока не исчерпаны все оси.
type optChunk struct {
	Layer int
	Idx   int
	Defs  []gridAxisDef
}

// optApplyATRRange — подмена диапазонов ATR-осей из конфига (ТЗ п.2:
// «диапазоны вынести в конфиг»; пустое — встроенные значения осей).
func optApplyATRRanges(defs []gridAxisDef, cfg optCfg) []gridAxisDef {
	over := map[string][]float64{
		"стоп ×ATR": cfg.ATRStopKs, "тейк ×ATR": cfg.ATRTakeKs, "трейл ×ATR": cfg.ATRTrailKs,
	}
	out := make([]gridAxisDef, len(defs))
	for i, d := range defs {
		if vals, ok := over[d.Name]; ok && len(vals) > 0 {
			d.Floats = vals
		}
		out[i] = d
	}
	return out
}

func optChunks(defs []gridAxisDef, chunkSize int) []optChunk {
	byName := map[string]gridAxisDef{}
	for _, d := range defs {
		byName[d.Name] = d
	}
	var perLayer [][]gridAxisDef
	for _, names := range optLayerNames {
		var axes []gridAxisDef
		for _, n := range names {
			if d, ok := byName[n]; ok {
				axes = append(axes, d)
			}
		}
		if len(axes) > 0 {
			perLayer = append(perLayer, axes)
		}
	}
	maxChunks := 0
	for _, axes := range perLayer {
		if n := (len(axes) + chunkSize - 1) / chunkSize; n > maxChunks {
			maxChunks = n
		}
	}
	var out []optChunk
	for ci := 0; ci < maxChunks; ci++ {
		for li, axes := range perLayer {
			lo, hi := ci*chunkSize, (ci+1)*chunkSize
			if lo >= len(axes) {
				continue
			}
			if hi > len(axes) {
				hi = len(axes)
			}
			out = append(out, optChunk{Layer: li + 1, Idx: ci, Defs: axes[lo:hi]})
		}
	}
	return out
}

// optGet — текущее значение оси в комбинации (числовой унификатор: bool → 0/1).
func optGet(c gridCombo, d gridAxisDef) float64 {
	if d.Get != nil {
		return d.Get(c)
	}
	switch d.Name {
	case "тейк-профит":
		return b2f(c.TakeProfit)
	case "скользящий стоп":
		return b2f(c.Trailing)
	case "контроль прибыли":
		return b2f(c.ManageWinners)
	case "каскадный тейк":
		return b2f(c.ScaleOut)
	case "моментум-гейт":
		return b2f(c.MomentumGate)
	case "vwap-фильтр":
		return b2f(c.VWAPFilter)
	case "rvol-против-композита":
		return b2f(c.RvolCompGate)
	case "вол-стоп":
		return b2f(c.UseVolStop)
	case "ребаланс":
		return b2f(c.Rebalance)
	case "внутридневной режим":
		return b2f(c.Intraday)
	case "окно сползания, мин":
		return float64(c.GrindMins)
	case "кулдаун после убытка, баров":
		return float64(c.LossCooldown)
	case "кулдаун между входами, баров":
		return float64(c.Cooldown)
	case "тренд-фильтр SMA":
		return float64(c.TrendBars)
	case "без входов первых, мин":
		return float64(c.NoEntryFirstMin)
	case "дедлайн входов, мин":
		return float64(c.LastEntryMinute)
	case "макс-позиций":
		return float64(c.MaxPositions)
	case "адаптация: серия убытков":
		return float64(c.AdvStreak)
	case "адаптация: мин. сливов":
		return float64(c.AdvMinTrades)
	case "запрет входов до закрытия, мин":
		return float64(c.IntradayCutoffMin)
	case "фиксация прибыли до закрытия, мин":
		return float64(c.IntradayProfitMin)
	case gridHardExitAxis:
		return float64(c.IntradayExitMin)
	}
	return 0
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// optAxisVals — домен оси: список значений (bool → 0/1).
func optAxisVals(d gridAxisDef) []float64 {
	if len(d.Floats) > 0 {
		return d.Floats
	}
	if len(d.Ints) > 0 {
		out := make([]float64, len(d.Ints))
		for i, v := range d.Ints {
			out[i] = float64(v)
		}
		return out
	}
	if len(d.Bools) > 0 {
		out := make([]float64, len(d.Bools))
		for i, v := range d.Bools {
			out[i] = b2f(v)
		}
		return out
	}
	return nil
}

func optSetAxis(c *gridCombo, d gridAxisDef, v float64) {
	switch {
	case len(d.Floats) > 0 && d.SetF != nil:
		d.SetF(c, v)
	case len(d.Ints) > 0 && d.SetI != nil:
		d.SetI(c, int(v))
	case len(d.Bools) > 0 && d.SetB != nil:
		d.SetB(c, v >= 0.5)
	}
}

// ─── Сэмплеры: TPE-суррогат и генетический алгоритм ─────────────────────────

// optHistItem — запись истории чанка для суррогата.
type optHistItem struct {
	vals    map[string]float64 // имя оси → значение
	fitness float64
	valid   bool
}

// tpeSample — TPE-сэмпл по независимым осям: разбиваем историю на «хорошие»
// (топ gamma) и «плохие», для каждой оси выбираем значение, максимизирующее
// (good+1)/(bad+1) — аналог log l(x)/g(x). С вероятностью eps — случайный выбор
// (исследование). Работает и по валидным, и по невалидным прогонам: невалидные
// с фитнесом FitInvalid автоматически уходят в «плохие».
func tpeSample(chunk optChunk, hist []optHistItem, eps float64, rnd *rand.Rand) map[string]float64 {
	sorted := append([]optHistItem(nil), hist...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].fitness > sorted[j].fitness })
	g := len(sorted) / 4
	if g < 3 {
		g = len(sorted) / 2
	}
	if g < 1 {
		g = 1
	}
	if g > len(sorted) {
		g = len(sorted)
	}
	good, bad := sorted[:g], sorted[g:]
	out := map[string]float64{}
	for _, d := range chunk.Defs {
		vals := optAxisVals(d)
		if len(vals) == 0 {
			continue
		}
		if rnd.Float64() < eps || len(hist) < 3 {
			out[d.Name] = vals[rnd.Intn(len(vals))]
			continue
		}
		bestV, bestScore := vals[0], math.Inf(-1)
		for _, v := range vals {
			cg, cb := 1, 1
			for _, h := range good {
				if h.vals[d.Name] == v {
					cg++
				}
			}
			for _, h := range bad {
				if h.vals[d.Name] == v {
					cb++
				}
			}
			if s := float64(cg) / float64(cb); s > bestScore {
				bestV, bestScore = v, s
			}
		}
		out[d.Name] = bestV
	}
	return out
}

// gaEvolve — одно поколение ГА: элитизм + турнирная селекция + одноточечный
// кроссовер + гауссовская мутация с шагом «сосед по домену оси».
func gaEvolve(chunk optChunk, pop []map[string]float64, fits []float64, elite int, rnd *rand.Rand) []map[string]float64 {
	type ind struct {
		g map[string]float64
		f float64
	}
	arr := make([]ind, len(pop))
	for i := range pop {
		arr[i] = ind{pop[i], fits[i]}
	}
	sort.SliceStable(arr, func(i, j int) bool { return arr[i].f > arr[j].f })
	next := make([]map[string]float64, 0, len(pop))
	for i := 0; i < elite && i < len(arr); i++ {
		next = append(next, arr[i].g)
	}
	tour := func() map[string]float64 {
		a, b := arr[rnd.Intn(len(arr))], arr[rnd.Intn(len(arr))]
		if a.f >= b.f {
			return a.g
		}
		return b.g
	}
	for len(next) < len(pop) {
		p1, p2 := tour(), tour()
		child := map[string]float64{}
		names := make([]string, 0, len(chunk.Defs))
		for _, d := range chunk.Defs {
			names = append(names, d.Name)
		}
		cut := 0
		if len(names) > 1 {
			cut = rnd.Intn(len(names))
		}
		for i, n := range names {
			if i <= cut {
				child[n] = p1[n]
			} else {
				child[n] = p2[n]
			}
		}
		// Мутация: замена одного гена на соседа по домену (гауссовский шаг
		// на категориальном домене = сдвиг на ±1 позицию).
		if len(names) > 0 && rnd.Float64() < 0.3 {
			n := names[rnd.Intn(len(names))]
			var d *gridAxisDef
			for i := range chunk.Defs {
				if chunk.Defs[i].Name == n {
					d = &chunk.Defs[i]
				}
			}
			if d != nil {
				child[n] = optNeighbor(*d, child[n], rnd.Intn(2)*2-1)
			}
		}
		next = append(next, child)
	}
	return next
}

// optNeighbor — соседнее значение в домене оси (шаг мутации = диапазон/число ступеней).
func optNeighbor(d gridAxisDef, cur float64, dir int) float64 {
	vals := optAxisVals(d)
	if len(vals) < 2 {
		return cur
	}
	idx := 0
	best := math.Abs(vals[0] - cur)
	for i, v := range vals {
		if absF(v-cur) < best {
			idx, best = i, absF(v-cur)
		}
	}
	j := idx + dir
	if j < 0 {
		j = 0
	}
	if j >= len(vals) {
		j = len(vals) - 1
	}
	return vals[j]
}

func absF(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// ─── Walk-forward окна ───────────────────────────────────────────────────────

type wfFold struct {
	OptStart string `json:"optStart"`
	OptEnd   string `json:"optEnd"`
	ValStart string `json:"valStart"`
	ValEnd   string `json:"valEnd"` // даты (включительно границы полуинтервалов)
}

// wfWindows — фолды walk-forward: fold 0 — самые свежие данные (opt [D−opt−val, D−val),
// val [D−val, D)), каждый следующий сдвиг назад на shiftDays.
func wfWindows(dayList []string, optDays, valDays, shift, folds int) []wfFold {
	n := len(dayList)
	end := n - valDays // конец последнего opt-окна (исключая валидационный хвост)
	var out []wfFold
	for k := 0; k < folds; k++ {
		oe := end - k*shift
		os := oe - optDays
		if os < 0 {
			break
		}
		out = append(out, wfFold{
			OptStart: dayList[os], OptEnd: dayList[oe-1],
			ValStart: dayList[oe], ValEnd: dayList[min(oe+valDays, n)-1],
		})
	}
	return out
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ─── Реестр прогонов (JSONL) + дедупликация ─────────────────────────────────

func optRegistryPath(roots ...string) string {
	return filepath.Join(optimizerDataRoot(roots), "tune", "opt-runs.jsonl")
}

func optComboKey(c gridCombo) string {
	b, _ := json.Marshal(c)
	return string(b)
}

func optRegistryAppend(rec map[string]any, roots ...string) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	path, err := optimizerPath(optimizerDataRoot(roots), "opt-runs.jsonl")
	if err != nil {
		return err
	}
	optimizerRegistryMu.Lock()
	defer optimizerRegistryMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if n, err := f.Write(append(b, '\n')); err != nil {
		return err
	} else if n != len(b)+1 {
		return fmt.Errorf("short optimizer registry write")
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// optRegistrySeen — множество уже прогонанных комбинаций (дедупликация по файлу).
func optRegistrySeen(roots ...string) map[string]bool {
	seen := map[string]bool{}
	b, err := os.ReadFile(optRegistryPath(roots...))
	if err != nil {
		return seen
	}
	for _, line := range strings.Split(string(b), "\n") {
		var rec struct {
			Key string `json:"key"`
		}
		if json.Unmarshal([]byte(line), &rec) == nil && rec.Key != "" {
			seen[rec.Key] = true
		}
	}
	return seen
}

// ─── Состояние и задание ─────────────────────────────────────────────────────

type optRes struct {
	PFState                  string                       `json:"pfState,omitempty"`
	ValidationScope          string                       `json:"validationScope,omitempty"`
	DevelopmentPathSHA256    string                       `json:"developmentPathSha256,omitempty"`
	CapitalPnL               float64                      `json:"capitalPnl"`
	Execution                *optCapitalExecution         `json:"execution,omitempty"`
	EntryDecisions           *optEntryDecisions           `json:"entryDecisions,omitempty"`
	CapitalHorizon           *optCapitalHorizon           `json:"capitalHorizon,omitempty"`
	OpenPositions            []backtest.BasketPosition    `json:"openPositions,omitempty"`
	PendingExits             []backtest.BasketPendingExit `json:"pendingExits,omitempty"`
	OvernightCarryViolations int                          `json:"overnightCarryViolations,omitempty"`
	Validation               []optFoldResult              `json:"validation,omitempty"`
	CostStress               *optCostStress               `json:"costStress,omitempty"`
	Research                 *backtest.BasketResearchInfo `json:"research,omitempty"`
	ResearchArtifact         json.RawMessage              `json:"researchArtifact,omitempty"`
	Cfg                      gridCombo                    `json:"cfg"`
	Desc                     string                       `json:"desc"`
	Fitness                  float64                      `json:"fitness"`
	Valid                    bool                         `json:"valid"`
	Reason                   string                       `json:"reason,omitempty"`
	Expect                   float64                      `json:"expect"`
	GrossExpect              float64                      `json:"grossExpect,omitempty"` // брутто-эдж на сделку (цель, фаза 2)
	NetExpect                float64                      `json:"netExpect,omitempty"`   // нетто (финальная проверка)
	TStat                    float64                      `json:"tStat"`
	DD                       float64                      `json:"dd"`
	N                        int                          `json:"n"`
	NTest                    int                          `json:"nTest"`
	PF                       float64                      `json:"pf"`
	WinPct                   float64                      `json:"winPct"`
	PnL                      float64                      `json:"pnl"`
	TestPnL                  float64                      `json:"testPnl"`
	FoldsOK                  int                          `json:"foldsOk,omitempty"`
	Stable                   bool                         `json:"stable,omitempty"`
	// WFInsufficient/WFNote — walk-forward: на каком-то окне сделок меньше
	// минимума → «недостаточно данных», а не «пройдено» (фаза 2).
	WFInsufficient bool     `json:"wfInsufficient,omitempty"`
	WFFoldN        []int    `json:"wfFoldN,omitempty"`
	WFNote         string   `json:"wfNote,omitempty"`
	NoSignal       bool     `json:"noSignal,omitempty"` // брутто-эдж неотличим от нуля
	Sens           []string `json:"sens,omitempty"`     // переобученные оси (сдвиг ±1 шаг роняет фитнес)
}

// Undefined PF is an explicit nullable observation, not an infinite JSON number.
func (r optRes) MarshalJSON() ([]byte, error) {
	type alias optRes
	pf := &r.PF
	state := r.PFState
	if math.IsNaN(r.PF) || math.IsInf(r.PF, 0) {
		pf = nil
		if state == "" {
			state = "non_finite"
		}
	}
	return json.Marshal(struct {
		*alias
		PF      *float64 `json:"pf"`
		PFState string   `json:"pfState,omitempty"`
	}{(*alias)(&r), pf, state})
}

type optLayerLog struct {
	GA     *optimizerGASummary  `json:"ga,omitempty"`
	TPE    *optimizerTPESummary `json:"tpe,omitempty"`
	Layer  int                  `json:"layer"`
	Chunk  int                  `json:"chunk"`
	Names  string               `json:"names"`
	Runs   int                  `json:"runs"`
	Best   string               `json:"best,omitempty"`   // краткое описание лучшей
	Detail string               `json:"detail,omitempty"` // фитнес/ожидание
	Stop   string               `json:"stop,omitempty"`   // причина остановки слоя
}

type optProfile struct {
	Name    string             `json:"name"`
	Tickers []string           `json:"tickers"`
	Th      map[string]float64 `json:"th,omitempty"` // подобранные пороги входа профиля
}

type optExitTiming struct {
	MinutesBeforeClose int      `json:"minutesBeforeClose"`
	NetRub             *float64 `json:"netRub,omitempty"`
	OvernightCarries   int      `json:"overnightCarries"`
	Reason             string   `json:"reason,omitempty"`
}

type optExploration struct {
	NetRub   float64 `json:"netRub"`
	Closed   int     `json:"closed"`
	Required int     `json:"required"`
	Drawdown float64 `json:"drawdown"`
	Desc     string  `json:"desc"`
}

type optState struct {
	SandboxLimits  *optimizerSandboxLimits `json:"sandboxLimits,omitempty"`
	Source         *optimizerArchiveView   `json:"source,omitempty"`
	StartSource    *optimizerArchiveView   `json:"startSource,omitempty"`
	StartError     string                  `json:"startError,omitempty"`
	ResearchBudget *optimizerBudgetView    `json:"researchBudget,omitempty"`
	RunID          string                  `json:"runId,omitempty"`
	RetryOf        string                  `json:"retryOf,omitempty"`
	ReportSHA256   string                  `json:"reportSha256,omitempty"`
	Configuration  *optCfg                 `json:"configuration,omitempty"`
	Running        bool                    `json:"running"`
	ExternalRun    bool                    `json:"externalRun,omitempty"`
	Interrupted    bool                    `json:"interrupted,omitempty"`
	Phase          string                  `json:"phase"`
	PhaseNote      string                  `json:"phaseNote,omitempty"`
	Done           int                     `json:"done"`
	Total          int                     `json:"total"`
	Pct            float64                 `json:"pct"`
	EtaSec         float64                 `json:"etaSec"`
	Elapsed        float64                 `json:"elapsed"`
	Days           int                     `json:"days"`
	Error          string                  `json:"error,omitempty"`
	Cancelled      bool                    `json:"cancelled,omitempty"`
	Verdict        string                  `json:"verdict,omitempty"` // «НЕТ ВАЛИДНОЙ КОНФИГУРАЦИИ: …» или итог
	Best           *optRes                 `json:"best,omitempty"`
	Exploration    *optExploration         `json:"exploration,omitempty"`
	Top            []optRes                `json:"top,omitempty"`
	Layers         []optLayerLog           `json:"layers,omitempty"`
	ExitTiming     []optExitTiming         `json:"exitTiming,omitempty"`
	Profiles       []optProfile            `json:"profiles,omitempty"`
	Folds          []wfFold                `json:"folds,omitempty"`
	Warn           []string                `json:"warn,omitempty"`
	BuiltAt        string                  `json:"builtAt,omitempty"`
	Runs           int                     `json:"runs"`
	Skipped        int                     `json:"skipped"` // дедуплицировано
	// Mining — шаг 0 (07.10.2026): майнинг прибыльных ячеек контекста на
	// кандидатах фолда 0. Глобальный оптимум при крае ≈ 0 вырождается в
	// «минимум сделок»; прибыль, если есть, живёт в ячейках (бумага × час ×
	// диапазоны фильтров). Отчёт показывается в UI и используется вердиктом.
	Mining     *backtest.MiningReport `json:"mining,omitempty"`
	MiningText string                 `json:"miningText,omitempty"`
}

type optJob struct {
	control                     *optimizerResearchBudget
	active, finishing, finished bool
	reports                     optimizerReportWriter
	runStore                    *optimizerRunStore
	mu                          sync.Mutex
	st                          optState
	cancel                      context.CancelFunc
	d                           *dashboard
}

func (d *dashboard) optJobP() *optJob {
	d.optMu.Lock()
	defer d.optMu.Unlock()
	if d.optJob == nil {
		d.optJob = &optJob{d: d}
	}
	return d.optJob
}

func (g *optJob) snapshot() optState {
	g.mu.Lock()
	defer g.mu.Unlock()
	view := g.st
	if g.control != nil {
		view.ResearchBudget = g.control.snapshot()
		view.Runs = view.ResearchBudget.Started
	}
	return view
}

func (g *optJob) setPhase(phase, note string) {
	g.mu.Lock()
	g.st.Phase, g.st.PhaseNote = phase, note
	g.mu.Unlock()
}

func optReportPath(roots ...string) string {
	return filepath.Join(optimizerDataRoot(roots), "tune", "opt-live-report.json")
}

// optSaveReport persists one owned terminal snapshot in the selected store.
func optSaveReport(st optState, roots ...string) error {
	b, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	path, err := optimizerPath(optimizerDataRoot(roots), "opt-live-report.json")
	if err != nil {
		return err
	}
	return durablefile.Write(path, b, 0600)
}

func (g *optJob) fail(err string) {
	g.mu.Lock()
	g.st.Error, g.st.Phase = err, "ошибка"
	if !g.active && !g.finishing {
		g.st.Running = false
	}
	g.mu.Unlock()
	log.Printf("[opt] ошибка: %s", err)
}

func (g *optJob) cancelOpt() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.st.Running || g.cancel == nil || g.finishing || g.finished {
		return false
	}
	g.cancel()
	return true
}
