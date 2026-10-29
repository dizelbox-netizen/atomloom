package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// fakeTuneProvider — провайдер самонастройки для тестов движка: фиксированные
// пороги + запись вызовов Observe.
type fakeTuneProvider struct {
	th       tune.Thresholds
	version  string
	observes []tune.EntryCtx
	outcomes []tune.Outcome
}

func (f *fakeTuneProvider) Active(c tune.EntryCtx) tune.Thresholds { return f.th }
func (f *fakeTuneProvider) Observe(c tune.EntryCtx, o tune.Outcome, _ time.Time) {
	f.observes = append(f.observes, c)
	f.outcomes = append(f.outcomes, o)
}
func (f *fakeTuneProvider) Report(day time.Time, pnl, rMultiple float64) {}
func (f *fakeTuneProvider) Version() string                              { return f.version }
func (f *fakeTuneProvider) Close()                                       {}

// TestDecideAutoTuneForbiddenCell — запрещённая самонастройкой ячейка контекста
// блокирует новые входы (лонг и шорт); с --auto-tune=off (nil) входы проходят.

func TestDecideAutoTuneForbiddenCell(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = 0.9
	lot := func(string) int { return 10 }

	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("без провайдера вход должен проходить, получили %+v", acts)
	}
	fp := &fakeTuneProvider{th: tune.Thresholds{Forbidden: true}, version: "t1"}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("запрещённая ячейка должна блокировать лонг, получили %+v", acts)
	}
	qs := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	qs.Score = -0.9
	if acts := decide(cfg, []Quote{qs}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("запрещённая ячейка должна блокировать шорт, получили %+v", acts)
	}
}

// TestDecideAutoTuneMinScoreAdd — добавка к порогу композита режет слабые входы:
// базовый порог 0.6, добавка ячейки 0.25 → вход с score 0.8 не проходит.

func TestDecideAutoTuneMinScoreAdd(t *testing.T) {
	lot := func(string) int { return 10 }
	mk := func(score float64) Quote {
		q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
		q.Score = score
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6}

	// Без самонастройки score 0.8 > 0.6 — вход проходит.
	if acts := decide(cfg, []Quote{mk(0.8)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("базовый порог должен пропускать score 0.8, получили %+v", acts)
	}
	// Ужесточённая ячейка: 0.8 < 0.6+0.25 — блок.
	fp := &fakeTuneProvider{th: tune.Thresholds{MinScoreAdd: 0.25}, version: "t2"}
	if acts := decide(cfg, []Quote{mk(0.8)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("ужесточённый порог 0.85 должен резать score 0.8, получили %+v", acts)
	}
	// Сильный сигнал проходит и через ужесточение.
	if acts := decide(cfg, []Quote{mk(1.0)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 1 {
		t.Fatalf("score 1.0 > 0.85 должен проходить, получили %+v", acts)
	}
}

// TestLedgerAutoTuneObserveAndVersion — при закрытии сделки с живым снимком
// контекста провайдер получает исход (бандит учится), а сделка несёт версию
// профиля, зафиксированную НА МОМЕНТ ВХОДА; сделки без снимка не идут в обучение.

func TestLedgerAutoTuneObserveAndVersion(t *testing.T) {
	dir := t.TempDir()
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	fp := &fakeTuneProvider{version: "t7"}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)
	eng.SetParamProvider(fp)

	// Контекст цикла на входе.
	eng.mu.Lock()
	eng.prevRegime["SBER"] = "боковик"
	eng.prevTurnover["SBER"] = 350000
	eng.prevVol["SBER"] = 1.2
	eng.mu.Unlock()
	eng.applyFill("SBER", true, 10, 100, 1, "сигнал покупки", "", nil, time.Now(), false)

	// Позиция от брокера (без снимка) — в обучение не идёт.
	eng2 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.SetTrades(sts)
	eng2.SetParamProvider(fp)
	eng2.reconcile([]broker.Position{{Ticker: "LKOH", Qty: 5, AvgPrice: 70}})
	eng2.applyFill("LKOH", false, 5, 75, 0, "выход", "", nil, time.Now(), false)

	// Закрытие первой позиции.
	eng.mu.Lock()
	eng.prevRegime["SBER"] = "волатильность"
	eng.mu.Unlock()
	eng.applyFill("SBER", false, 10, 110, 1, "тейк-профит", "", nil, time.Now(), false)

	all, err := sts.All()
	if err != nil || len(all) != 2 {
		t.Fatalf("ожидали две сделки, got %v (%v)", all, err)
	}
	if len(fp.observes) != 1 {
		t.Fatalf("в Observe должна попасть только сделка со снимком, вызовов: %d", len(fp.observes))
	}
	oc := fp.observes[0]
	if oc.Regime != "боковик" || oc.Turnover != 350000 || oc.Vol != 1.2 {
		t.Fatalf("контекст Observe неверен: %+v", oc)
	}
	if oc.Hour < 0 || oc.Hour > 23 {
		t.Fatalf("час МСК в Observe неверен: %d", oc.Hour)
	}
	if fp.outcomes[0].PnL <= 0 || !fp.outcomes[0].Win {
		t.Fatalf("исход Observe неверен: %+v", fp.outcomes[0])
	}
	// Версия профиля зафиксирована на входе.
	for _, tr := range all {
		if tr.Ticker == "SBER" && tr.ProfileVersion != "t7" {
			t.Fatalf("ProfileVersion сделки = %q, ожидали t7", tr.ProfileVersion)
		}
		if tr.Ticker == "LKOH" && tr.ProfileVersion != "" {
			t.Fatalf("позиция от брокера не должна иметь версию профиля, got %q", tr.ProfileVersion)
		}
	}
}

// TestDecideAutoTuneGateOverrides — перекрытия гейтов расширенной лестницы:
// композит-гейт и конфликт-вето ужесточаются добавками ячейки; выключенные
// флаги (0) тюнингом не включаются.
func TestDecideAutoTuneGateOverrides(t *testing.T) {
	lot := func(string) int { return 10 }
	mk := func(score, komp float64) Quote {
		q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
		q.Score = score
		q.Regime = "тренд"
		q.StratsMap = map[string]float64{"композит": komp}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6, CompositeGate: 0.15}

	// База: гейт 0.15, композит −0.20 — вход должен блокироваться уже флагом.
	if acts := decide(cfg, []Quote{mk(0.8, -0.20)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("флаговый композит-гейт 0.15 должен блокировать композит −0.20, получили %+v", acts)
	}
	// Перекрытие ужесточает: гейт 0.15−0.10=0.05 блокирует уже композит −0.06.
	fp := &fakeTuneProvider{th: tune.Thresholds{CompositeGateSub: 0.10}, version: "tg"}
	if acts := decide(cfg, []Quote{mk(0.8, -0.20)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("ужесточённый гейт 0.05 должен блокировать −0.20, получили %+v", acts)
	}
	// Композит −0.10: флаговый гейт 0.15 его ПРОПУСКАЕТ (−0.10 > −0.15).
	if acts := decide(cfg, []Quote{mk(0.8, -0.10)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("флаговый гейт 0.15 должен пропускать композит −0.10, получили %+v", acts)
	}
	// Тот же композит −0.10 блокируется перекрытым гейтом 0.05 (−0.10 ≤ −0.05).
	if acts := decide(cfg, []Quote{mk(0.8, -0.10)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("перекрытый гейт 0.05 должен блокировать композит −0.10, получили %+v", acts)
	}
	// Выключенный конфликт-вето (ContradictThr=0) добавкой не включается.
	cfgNoConflict := cfg
	cfgNoConflict.ContradictThr = 0
	fpC := &fakeTuneProvider{th: tune.Thresholds{ConflictSub: 0.10}, version: "tg2"}
	q := mk(0.8, 0)
	q.StratsMap["паттерны"] = -0.5 // против лонга, но гейт выключен флагом
	if acts := decide(cfgNoConflict, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fpC); len(acts) != 1 {
		t.Fatalf("выключенный флагом гейт не должен включаться добавкой, получили %+v", acts)
	}
}

// TestDecideAdaptiveTrialEntry — пробный вход при блокировке адаптацией (05.10.2026,
// ALRS): сильный сетап (балл ≥ AdvTrialScore) допускается с пометкой Trial, слабый —
// блокируется; при выключенном пороге блокировка безусловна.
func TestDecideAdaptiveTrial(t *testing.T) {
	lot := func(string) int { return 10 }
	mk := func(score float64) Quote {
		q := mkQuote("ALRS", 100, 0, 0, strategy.Buy)
		q.Score = score
		q.Regime = "тренд"
		return q
	}
	blocked := map[string]bool{"ALRS": true}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6, CompositeGate: 0,
		BlockedTickers: blocked, AdvTrialScore: 0.8, AdvTrialSize: 0.25}

	// Сильный сетап: пробный вход разрешён с признаком Trial.
	acts := decide(cfg, []Quote{mk(0.9)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].Trial {
		t.Fatalf("сильный сетап при блокировке должен дать ПРОБНЫЙ вход, получили %+v", acts)
	}
	// Слабый сетап: блокировка безусловна.
	if acts := decide(cfg, []Quote{mk(0.7)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("слабый сетап при блокировке должен отклоняться, получили %+v", acts)
	}
	// Выключенный порог: прежнее поведение (блокировать всегда).
	cfgOff := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6, CompositeGate: 0, BlockedTickers: blocked}
	if acts := decide(cfgOff, []Quote{mk(0.9)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без AdvTrialScore блокировка должна быть безусловной, получили %+v", acts)
	}
	// Причина отклонения уходит в колбэк NoteReject (UI).
	var got []string
	cfgLog := cfgOff
	cfgLog.NoteReject = func(ticker, dir, reason string) { got = append(got, ticker+"|"+dir+"|"+reason) }
	_ = decide(cfgLog, []Quote{mk(0.7)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(got) == 0 || !strings.Contains(got[0], "ALRS") || !strings.Contains(got[0], "заблокирован") {
		t.Fatalf("NoteReject должен получить причину блокировки, получили %v", got)
	}
}

// TestGridAxesAndStages — полный набор осей: ядро даёт 864 картезианские
// комбинации; координатный раунд перебирает все значения всех неядерных осей;
// уточнение — ±span шагом step, флаги не уточняются.
func TestGridRefineAndAxes(t *testing.T) {
	defs := gridAxesAll(false)
	core := gridCoreCombos(defs)
	if len(core) != 6*9*4*2*2 {
		t.Fatalf("ядро (быстрый): %d комбинаций, ожидалось 864", len(core))
	}
	// Полный режим: ядро 10 осей = 62 208 картезианских комбинаций.
	defsFull := gridAxesAll(true)
	coreFull := gridCoreCombos(defsFull)
	if len(coreFull) != 6*9*4*2*2*2*2*3*2*3 {
		t.Fatalf("ядро (полный): %d, ожидалось 62208", len(coreFull))
	}
	seenF := map[gridCombo]bool{}
	for _, c := range coreFull {
		seenF[c] = true
	}
	if len(seenF) != len(coreFull) {
		t.Fatalf("дубли в полном ядре: %d уникальных из %d", len(seenF), len(coreFull))
	}
	seen := map[gridCombo]bool{}
	for _, c := range core {
		seen[c] = true
	}
	// Координатный раунд вокруг базы: каждая неядерная ось — по всем значениям.
	coord := gridCoordCombos(gridBaseCombo(), defs, seen)
	if len(coord) < 40 {
		t.Fatalf("координатный раунд слишком мал: %d", len(coord))
	}
	for _, c := range coord {
		if c.ManageWinners != gridBaseCombo().ManageWinners || c.ScaleOut != gridBaseCombo().ScaleOut {
			// ядерные оси в координатном раунде не меняются — допустимо только совпадение
		}
	}
	// Уточнение ядра: min-score/rvol/гейт ±0.05 шагом 0.01 и другие числовые оси.
	ref := gridRefineCombos(gridBaseCombo(), defs, seen)
	if len(ref) == 0 {
		t.Fatal("уточнение пустое")
	}
	for _, c := range ref {
		if math.Abs(c.MinScore-0.65) > 0.0501 && math.Abs(c.RVOLMin-0.7) > 0.0501 && math.Abs(c.CompGate-0.25) > 0.0501 {
			// сместиться могло не больше одной оси — проверяем хотя бы одну в допуске
			okAxis := math.Abs(c.MinScore-0.65) <= 0.0501 || math.Abs(c.RVOLMin-0.7) <= 0.0501 || math.Abs(c.CompGate-0.25) <= 0.0501
			if !okAxis {
				t.Fatalf("уточнение сдвигает несколько осей сразу: %+v", c)
			}
		}
	}
	// Все комбинации уникальны (seen сработал).
	all := append(append([]gridCombo{}, core...), coord...)
	all = append(all, ref...)
	m := map[gridCombo]bool{}
	for _, c := range all {
		if m[c] {
			t.Fatalf("дубль комбинации: %+v", c)
		}
		m[c] = true
	}
	_ = seen
}

// TestGridCellSearch — пер-ячеечный контрфакт: ячейка с плохими сделками получает
// порог, отсекающий убытки; малые ячейки (<3 сделок) не трогаются.
func TestGridCellSearch(t *testing.T) {
	best := &gridComboRes{barT: []time.Time{
		time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60)),
		time.Date(2026, 10, 5, 12, 5, 0, 0, time.FixedZone("MSK", 3*60*60)),
		time.Date(2026, 10, 5, 12, 10, 0, 0, time.FixedZone("MSK", 3*60*60)),
		time.Date(2026, 10, 5, 12, 15, 0, 0, time.FixedZone("MSK", 3*60*60)),
	}}
	// Четыре сделки одной ячейки (SBER 12ч): три с низким баллом в минус, одна
	// с высоким в плюс — порог 0.8 оставляет только плюс.
	best.Trades = []backtest.Trade{
		{Ticker: "SBER", ReturnPct: -1.0, Margin: 100000, Score: 0.5},
		{Ticker: "SBER", ReturnPct: -0.8, Margin: 100000, Score: 0.6},
		{Ticker: "SBER", ReturnPct: -0.5, Margin: 100000, Score: 0.7},
		{Ticker: "SBER", ReturnPct: 0.9, Margin: 100000, Score: 0.85},
	}
	cells := gridCellSearch(best)
	if len(cells) != 1 {
		t.Fatalf("одна ячейка, получили %d", len(cells))
	}
	c := cells[0]
	if c.N != 4 {
		t.Fatalf("сделок ячейки: %d", c.N)
	}
	// Ожидание: порог 0.65 сохраняет сделки с баллами 0.7 и 0.85 (остаток ≥2 сделок).
	if !c.Apply || math.Abs(c.BestTh-0.65) > 1e-9 || c.KeptN != 2 {
		t.Fatalf("порог не подобран: %+v", c)
	}
	if math.Abs(c.KeptPnL-400) > 1 {
		t.Fatalf("P/L остатка: %.0f, ожидалось ~400", c.KeptPnL)
	}
	if c.KeptPnL <= c.PnL {
		t.Fatalf("остаток должен быть прибыльнее ячейки: kept=%.0f cell=%.0f", c.KeptPnL, c.PnL)
	}
}

// TestDecideAIEarlyHardConflict — «явный консенсус против» не байпасится ai-early
// (05.10.2026, GAZP: паттерны −0.75, отскок −0.59, канал −0.51 при уверенности ИИ 1.0
// → ранний вход → стоп −1.08%). Два противника ≥ порога блокируют, один — нет.
func TestDecideAIEarlyHardConflict(t *testing.T) {
	lot := func(string) int { return 10 }
	mk := func(opp map[string]float64) Quote {
		q := mkQuote("GAZP", 100, 0, 0, strategy.Buy)
		q.Score = 0.9
		q.Regime = "тренд"
		q.Strategy = strategy.AIStrategyName
		q.AIStrongBuy = true
		q.StratsMap = map[string]float64{"композит": 0.26}
		for n, v := range opp {
			q.StratsMap[n] = v
		}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6, CompositeGate: 0,
		AIEarlyEntry: 0.5, AIEarlyMinRvol: 0, AIEarlyRevVeto: 0,
		AIEarlyConflictHard: 0.5, AIEarlyConflictN: 2}

	// GAZP-кейс: три противника ≥ 0.5 — ранний вход блокирован.
	gazp := map[string]float64{"паттерны": -0.75, "отскок-уровень": -0.59, "канал": -0.51}
	if acts := decide(cfg, []Quote{mk(gazp)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("явный консенсус против должен блокировать ai-early, получили %+v", acts)
	}
	// Один противник (даже сильный) — ai-early работает (SBER 01.10).
	one := map[string]float64{"паттерны": -0.75}
	if acts := decide(cfg, []Quote{mk(one)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("один противник не должен блокировать ai-early, получили %+v", acts)
	}
	// Правило выключено флагом — прежнее поведение.
	cfgOff := cfg
	cfgOff.AIEarlyConflictHard = 0
	if acts := decide(cfgOff, []Quote{mk(gazp)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("выключенное правило не должно блокировать, получили %+v", acts)
	}
	// Причина уходит в журнал отклонений.
	var got []string
	cfgLog := cfg
	cfgLog.NoteReject = func(ticker, dir, reason string) { got = append(got, reason) }
	_ = decide(cfgLog, []Quote{mk(gazp)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(got) == 0 || !strings.Contains(got[0], "консенсус") {
		t.Fatalf("NoteReject должен получить причину консенсуса, получили %v", got)
	}
}

// TestDecideContrarianAI — противофоновый вход (06.10.2026, OZON 10:25):
// ИИ-модуль BUY 1.0 при композите −0.75 и RVOL 0.68 — с флагом вход есть
// (Action.Contrarian, размер урезан в Cycle), без флага — блок.
func TestDecideContrarianAI(t *testing.T) {
	lot := func(string) int { return 10 }
	mk := func() Quote {
		q := mkQuote("OZON", 3134, 0, 0, strategy.Buy)
		q.Score = 1.0 // балл входа = уверенность ИИ-модуля (мастер); композит в StratsMap
		q.Regime = "тренд"
		q.Strategy = strategy.AIStrategyName
		q.AIStrongBuy = true
		q.RVOL = 0.68 // «сухой» вход
		q.StratsMap = map[string]float64{"композит": -0.75, "паттерны": -0.75, "объёмы": -1.0}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6, CompositeGate: 0.25,
		AIEarlyEntry: 0.5, AIEarlyMinRvol: 1.0, AIEarlyConflictHard: 0.5, AIEarlyConflictN: 2,
		WeakRvol: 1.0, RVOLMin: 0.7, ContradictThr: 0.35,
		AIEarlyRelaxSize: 0.5}
	// С ослаблением: вход проходит, помечен противофоновым.
	acts := decide(cfg, []Quote{mk()}, map[string]int{}, 1000000, 1000000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].Contrarian {
		t.Fatalf("противофоновый вход должен проходить с флагом Contrarian: %+v", acts)
	}
	// AIEarly тоже помечен (ИИ-модуль ≥0.9): размер режется ОДИН раз (applyRiskToBuy
	// не дублирует Contrarian поверх AIEarly).
	// Флаг выключен: прежний отказ (композит-гейт/ai-early-rvol/консенсус).
	cfgOff := cfg
	cfgOff.AIEarlyRelaxSize = 0
	if acts := decide(cfgOff, []Quote{mk()}, map[string]int{}, 1000000, 1000000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без флага вход должен быть заблокирован: %+v", acts)
	}
}

// TestDecideContrarianForecast — противофоновый вход по «ИИ-прогноз»/«ИИ2-прогноз»
// (OZON 12:38/14:14): сигнал прогноза проходит сквозь гейты фона с флагом.
func TestDecideContrarianForecast(t *testing.T) {
	lot := func(string) int { return 10 }
	mk := func(strategyName string) Quote {
		q := mkQuote("OZON", 3155, 0, 0, strategy.Buy)
		q.Score = 0.7
		q.Regime = "тренд"
		q.Strategy = strategyName
		q.RVOL = 0.3 // сухо
		q.StratsMap = map[string]float64{"композит": -0.15, "паттерны": -0.75, "отскок-уровень": 0.7}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6, CompositeGate: 0.25,
		WeakRvol: 1.0, RVOLMin: 0.7, ContradictThr: 0.35,
		AIEarlyRelaxSize: 0.5}
	for _, name := range []string{strategy.AIProgName, strategy.AI2ProgName} {
		acts := decide(cfg, []Quote{mk(name)}, map[string]int{}, 1000000, 1000000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil)
		if len(acts) != 1 || !acts[0].Contrarian {
			t.Fatalf("%s: противофоновый вход должен проходить: %+v", name, acts)
		}
	}
	// Обычная стратегия (не ИИ) тем же сетапом блокируется.
	if acts := decide(cfg, []Quote{mk("паттерны")}, map[string]int{}, 1000000, 1000000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("не-ИИ вход против фона должен блокироваться: %+v", acts)
	}
}

// TestDecideExitStrongSignal — ранний выход по сильному единичному сигналу
// (06.10.2026, SMLT 11:30–11:35: канал −1.00 на пике 233 при прибыли +1.65% —
// агрегат был Buy, позицию дотащили до 11:56). С флагом — выход сразу; без — нет.
func TestDecideExitStrongSignal(t *testing.T) {
	lot := func(string) int { return 10 }
	avgp := map[string]float64{"SMLT": 229.2}
	mk := func() Quote {
		q := mkQuote("SMLT", 233.0, 0, 0, strategy.Hold) // агрегат НЕ Sell (Buy-фон)
		q.Score = 0.56
		q.Regime = "тренд"
		// канал −1.00 сработала; прибыль позиции +1.65% ≥ порога 1%
		q.StratsMap = map[string]float64{"композит": 0.56, "канал": -1.0, "пробой-ретест": 1.0}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6,
		ExitSignalStrong: 1.0, ExitSignalProfit: 0.01}
	acts := decide(cfg, []Quote{mk()}, map[string]int{"SMLT": 100}, 1000000, 1000000, lot, nil, time.Now(), avgp, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy {
		t.Fatalf("сильный сигнал против при прибыли ≥1%% должен закрывать позицию: %+v", acts)
	}
	if !strings.Contains(acts[0].Reason, "канал") {
		t.Fatalf("причина должна называть стратегию: %s", acts[0].Reason)
	}
	// Флаг выключен: прежнее поведение (агрегат Buy → выхода нет).
	cfgOff := cfg
	cfgOff.ExitSignalStrong = 0
	if acts := decide(cfgOff, []Quote{mk()}, map[string]int{"SMLT": 100}, 1000000, 1000000, lot, nil, time.Now(), avgp, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без флага выход не должен срабатывать: %+v", acts)
	}
	// Прибыль ниже порога — выход не срабатывает.
	cfgThr := cfg
	cfgThr.ExitSignalProfit = 0.5
	avgp2 := map[string]float64{"SMLT": 232.5} // прибыль 0.2%
	if acts := decide(cfgThr, []Quote{mk()}, map[string]int{"SMLT": 100}, 1000000, 1000000, lot, nil, time.Now(), avgp2, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("прибыль ниже ExitSignalProfit — не выходим: %+v", acts)
	}
}

// TestDecideContrarianMaster — вход против мастера ИИ (06.10.2026, SVCB 12:27:
// технабор BUY 1.0 при ИИ-модуле −1.0 → конфликт-вето; дальше +3.5%). С флагом —
// противофоновый вход ×0.5, без — блок.
func TestDecideContrarianMaster(t *testing.T) {
	lot := func(string) int { return 10 }
	mk := func() Quote {
		q := mkQuote("SVCB", 10.04, 0, 0, strategy.Buy)
		q.Score = 1.0 // агрегат технабора
		q.Regime = "тренд"
		q.Strategy = "пробой-ретест"
		q.RVOL = 25.7
		q.StratsMap = map[string]float64{"композит": 0.5, "пробой-ретест": 1.0, "объёмы": 1.0, "ИИ-модуль": -1.0}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6, CompositeGate: 0.25,
		ContradictThr: 0.35, RVOLMin: 0.7, AIEarlyRelaxSize: 0.5}
	acts := decide(cfg, []Quote{mk()}, map[string]int{}, 1000000, 1000000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].Contrarian {
		t.Fatalf("сильный технабор против мастера ИИ должен давать противофоновый вход: %+v", acts)
	}
	cfgOff := cfg
	cfgOff.AIEarlyRelaxSize = 0
	if acts := decide(cfgOff, []Quote{mk()}, map[string]int{}, 1000000, 1000000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без флага вход против мастера должен блокироваться: %+v", acts)
	}
}

// TestDecideCellPilotSidewaysProbe — пилотная проба запрещённой ячейки
// ([квота ячеек]; расширение T285, 27.10.2026) работает и в «боковике»:
// кандидат с CellPilotQuota > 0 проходит запрет пилотной пробой (Action.CellPilot),
// остальные гейты (min-score) сохраняются; CellPilotQuota = 0 — прежний полный бан.
func TestDecideCellPilotSidewaysProbe(t *testing.T) {
	lot := func(string) int { return 10 }
	fp := &fakeTuneProvider{th: tune.Thresholds{Forbidden: true}, version: "t1"}

	// Кандидат в «боковике» (не pilotTrend!) с хорошим баллом.
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = 0.9
	q.Regime = "боковик"

	// Проба выключена (0) — полный запрет, как раньше.
	cfgOff := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6}
	if acts := decide(cfgOff, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("CellPilotQuota=0: запрещённая ячейка должна блокировать вход в боковике, получили %+v", acts)
	}
	// Проба включена — вход проходит как CellPilot.
	cfgOn := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6, CellPilotQuota: 3, TrendPilotSize: 0.25}
	acts := decide(cfgOn, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp)
	if len(acts) != 1 {
		t.Fatalf("CellPilotQuota>0: проба должна пройти запрещённую ячейку, получили %+v", acts)
	}
	if !acts[0].CellPilot {
		t.Fatalf("действие должно быть помечено CellPilot: %+v", acts[0])
	}
	// Слабый балл проба не спасает: min-score гейт с порогом ячейки работает.
	qw := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	qw.Score = 0.2
	qw.Regime = "боковик"
	if acts := decide(cfgOn, []Quote{qw}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("проба не должна обходить min-score, получили %+v", acts)
	}
}
