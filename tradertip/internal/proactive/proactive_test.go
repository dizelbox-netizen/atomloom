package proactive

import (
	"testing"
	"time"

	"tradertip/internal/moex"
)

// mkBars — серия баров 5-м с заданными закрытиями и объёмами (с 11:00 МСК).
func mkBars(closes []float64, vols []float64) ([]barCtx, time.Time) {
	t0 := time.Date(2025, 3, 3, 11, 0, 0, 0, msk)
	out := make([]barCtx, len(closes))
	for i, c := range closes {
		v := 1000.0
		if i < len(vols) {
			v = vols[i]
		}
		out[i] = barCtx{t: t0.Add(time.Duration(i*5) * time.Minute), c: c, v: v}
	}
	return out, t0
}

func testCfg() Cfg {
	cfg := DefaultCfg()
	cfg.Forbidden = nil // в тестах триггеров окна не мешают
	return cfg
}

// TestBuildDayNoneBranch — ветка «ничего не делать» обязательна (ТЗ B2:
// «её отсутствие — ошибка»), уровни — вчерашние max/min/VWAP (+кластеры объёма).
func TestBuildDayNoneBranch(t *testing.T) {
	cfg := testCfg()
	agg := DayAgg{High: 110, Low: 100, VWAP: 105, ATR: 1.0, MedianVol: 1000, Close: 104}
	pl := BuildDay(cfg, "GAZP", "2025-03-03", agg, 0, 0, 1_000_000)
	if pl == nil {
		t.Fatal("план не построен")
	}
	hasNone := false
	kinds := map[string]bool{}
	for _, br := range pl.Branches {
		kinds[br.Kind] = true
		if br.Kind == "none" {
			hasNone = true
		}
	}
	if !hasNone {
		t.Fatalf("нет обязательной ветки «ничего не делать»: %v", kinds)
	}
	if !kinds["breakoutHigh"] || !kinds["breakoutLow"] || !kinds["pullbackLevel"] {
		t.Fatalf("ожидались ветки пробоя и отката: %v", kinds)
	}
	dirs := map[int]int{}
	for _, br := range pl.Branches {
		if br.Kind == "pullbackLevel" {
			dirs[br.Dir]++
		}
	}
	if dirs[1] != 1 || dirs[-1] != 1 {
		t.Fatalf("ожидались разворотные ветки в обе стороны: %v", dirs)
	}
	if len(pl.Levels) != 3 {
		t.Fatalf("уровни: %v", pl.Levels)
	}
}

// TestBuildDayNodeBranches — кластеры объёма (B1 v2): узел ниже VWAP становится
// поддержкой разворотной ветки, узел выше — сопротивлением.
func TestBuildDayNodeBranches(t *testing.T) {
	cfg := testCfg()
	agg := DayAgg{High: 110, Low: 100, VWAP: 105, ATR: 1.0, MedianVol: 1000, Close: 104,
		Nodes: []float64{102.0, 107.0}}
	pl := BuildDay(cfg, "GAZP", "2025-03-03", agg, 0, 0, 1_000_000)
	if pl == nil {
		t.Fatal("план не построен")
	}
	var long, short *Branch
	for _, br := range pl.Branches {
		if br.Kind != "pullbackLevel" || br.Level.Kind != "node" {
			continue
		}
		if br.Dir > 0 {
			long = br
		} else {
			short = br
		}
	}
	if long == nil || long.Level.Price != 102 {
		t.Fatalf("поддержка-узел 102 не найдена: %+v", long)
	}
	if short == nil || short.Level.Price != 107 {
		t.Fatalf("сопротивление-узел 107 не найдено: %+v", short)
	}
	if long.SizeMul != 1 || short.SizeMul != 1 {
		t.Fatalf("разворотные ветки торгуются полным размером: %+v %+v", long, short)
	}
}

// TestBuildDayNarrow — суженный режим после убыточного дня: бумаги вне топ-N
// не входят в план.
func TestBuildDayNarrow(t *testing.T) {
	cfg := testCfg()
	agg := DayAgg{High: 110, Low: 100, VWAP: 105, ATR: 1.0, MedianVol: 1000, Close: 109}
	// Вчерашний убыток 1% капитала > NarrowLossPct 0.5%, ранг бумаги 7 ≥ TopN 5.
	if pl := BuildDay(cfg, "SMLT", "2025-03-03", agg, 7, -0.01*1_000_000, 1_000_000); pl != nil {
		t.Fatalf("в суженном режиме бумага вне топ-N не должна попасть в план: %+v", pl)
	}
	// Обычный день — план есть.
	if pl := BuildDay(cfg, "SMLT", "2025-03-03", agg, 7, 0, 1_000_000); pl == nil {
		t.Fatal("обычный режим: план должен строиться")
	}
}

// TestBranchTriggerOK — предикат пробоя: удержание T баров + объём + дистанция.
func TestBranchTriggerOK(t *testing.T) {
	cfg := testCfg()
	br := &Branch{Kind: "breakoutHigh", Dir: 1, Level: Level{Kind: "prevHigh", Price: 100}, atr: 1.0, medianVol: 1000}
	// Пробой с удержанием 2 бара и объёмом — ок.
	recent, _ := mkBars([]float64{100.5, 100.8}, []float64{1500, 1500})
	if ok, why := br.TriggerOK(cfg, recent); !ok {
		t.Fatalf("пробой с удержанием должен сработать: %s", why)
	}
	// Цена вернулась под уровень — нет удержания.
	recent, _ = mkBars([]float64{100.5, 99.5}, []float64{1500, 1500})
	if ok, _ := br.TriggerOK(cfg, recent); ok {
		t.Fatal("без удержания выше уровня ветка не должна срабатывать")
	}
	// Объём не подтвердил.
	recent, _ = mkBars([]float64{100.5, 100.5}, []float64{500, 500})
	if ok, _ := br.TriggerOK(cfg, recent); ok {
		t.Fatal("без объёма ветка не должна срабатывать")
	}
	// Слишком далеко от уровня (MaxDistATR=1.0, ATR=1.0).
	brFar := &Branch{Kind: "breakoutHigh", Dir: 1, Level: Level{Price: 100}, atr: 1.0, medianVol: 1000}
	recent, _ = mkBars([]float64{102.5, 102.5}, []float64{1500, 1500})
	if ok, _ := brFar.TriggerOK(cfg, recent); ok {
		t.Fatal("вход дальше MaxDistATR от уровня должен отказывать")
	}
	// Ветка «ничего не делать» не триггерится никогда.
	none := &Branch{Kind: "none", Dir: 0}
	if ok, _ := none.TriggerOK(cfg, recent); ok {
		t.Fatal("ветка «ничего не делать» не должна срабатывать")
	}
}

// TestPullbackTriggerOK — предикат разворотной ветки: ход от уровня + возврат
// к нему + удержание по нужную сторону; объём не требуется.
func TestPullbackTriggerOK(t *testing.T) {
	cfg := testCfg()
	br := &Branch{Kind: "pullbackLevel", Dir: 1, Level: Level{Kind: "prevVWAP", Price: 95}, atr: 1.0, medianVol: 1000}
	// Откат с 96.5 к поддержке 95 с удержанием — ок (объём фоновый).
	recent, _ := mkBars([]float64{96.5, 96.2, 95.8, 95.4, 95.3}, nil)
	if ok, why := br.TriggerOK(cfg, recent); !ok {
		t.Fatalf("откат к поддержке должен сработать: %s", why)
	}
	// Флэт у уровня без хода — «отката нет».
	recent, _ = mkBars([]float64{95.1, 95.05, 95.0, 95.05, 95.1}, nil)
	if ok, _ := br.TriggerOK(cfg, recent); ok {
		t.Fatal("без хода от уровня ветка отката не должна срабатывать")
	}
	// Уровень пробит вниз — отказ.
	recent, _ = mkBars([]float64{96.5, 96.0, 95.5, 94.9, 94.8}, nil)
	if ok, _ := br.TriggerOK(cfg, recent); ok {
		t.Fatal("пробитая поддержка не может быть поддержкой отката")
	}
	// Слишком далеко от уровня.
	recent, _ = mkBars([]float64{98.0, 97.5, 97.0, 96.6, 96.5}, nil)
	if ok, _ := br.TriggerOK(cfg, recent); ok {
		t.Fatal("цена дальше MaxDistATR от уровня — отказ")
	}
	// Зеркало для шорта: откат вверх к сопротивлению 105 с удержанием под ним.
	brS := &Branch{Kind: "pullbackLevel", Dir: -1, Level: Level{Price: 105}, atr: 1.0, medianVol: 1000}
	recent, _ = mkBars([]float64{103.5, 103.8, 104.2, 104.6, 104.7}, nil)
	if ok, why := brS.TriggerOK(cfg, recent); !ok {
		t.Fatalf("откат к сопротивлению (шорт) должен сработать: %s", why)
	}
}

// TestFilterPlanReasons — все причины отказа filter_by_plan (ТЗ B4:
// «отказ — всегда с фиксацией причины»).
func TestFilterPlanReasons(t *testing.T) {
	cfg := DefaultCfg() // с запрещёнными окнами по умолчанию
	c := New(cfg)
	c.SetBudget(0.03, 1_000_000)
	t0 := time.Date(2025, 3, 3, 10, 5, 0, 0, msk) // внутри запрещённого окна 10:00–10:15
	aggs := map[string]DayAgg{"2025-02-28": {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}}
	c.Feed("GAZP", "2025-03-03", t0, 96, 1500, aggs)
	if ok, reason, _, _ := c.Filter("GAZP", "2025-03-03", t0, 96, 1, 0); ok || reason != "окно запрещено: первый установочный всплеск" {
		t.Fatalf("запрещённое окно: ok=%v reason=%q", ok, reason)
	}
	// Бумага вне плана.
	if ok, reason, _, _ := c.Filter("LKOH", "2025-03-03", t0.Add(time.Hour), 7000, 1, 0); ok || reason != "бумага вне плана дня" {
		t.Fatalf("вне плана: ok=%v reason=%q", ok, reason)
	}
	// Лимит сделок дня.
	c2 := New(testCfg())
	c2.SetBudget(0.03, 1_000_000)
	t1 := time.Date(2025, 3, 3, 11, 0, 0, 0, msk)
	c2.Feed("GAZP", "2025-03-03", t1, 96, 1500, aggs)
	for i := 0; i < c2.cfg.MaxTradesPerDay; i++ {
		c2.OnEntry("GAZP", nil)
	}
	if ok, reason, _, _ := c2.Filter("GAZP", "2025-03-03", t1, 96, 1, 0); ok || reason != "лимит сделок дня" {
		t.Fatalf("лимит сделок: ok=%v reason=%q", ok, reason)
	}
	// Бюджет дня исчерпан (дневной убыток ≥ лимита).
	c3 := New(testCfg())
	c3.SetBudget(0.03, 1_000_000)
	c3.Feed("GAZP", "2025-03-03", t1, 96, 1500, aggs)
	c3.OnClose("GAZP", "2025-03-03", -0.031*1_000_000, nil, 1)
	if ok, reason, _, _ := c3.Filter("GAZP", "2025-03-03", t1, 96, 1, 0); ok || reason != "бюджет дня исчерпан" {
		t.Fatalf("бюджет дня: ok=%v reason=%q", ok, reason)
	}
	// Сигнал вне уровней плана в ЖЁСТКОМ режиме = ветка «ничего не делать».
	cfgHard := DefaultCfg()
	cfgHard.SoftMode = false
	c4 := New(cfgHard)
	c4.SetBudget(0.03, 1_000_000)
	c4.Feed("GAZP", "2025-03-03", t1, 96, 1500, aggs) // цена 96 между 90 и 100 — уровней не касается
	if ok, reason, _, _ := c4.Filter("GAZP", "2025-03-03", t1, 96, 1, 0); ok || reason != "ветка: ничего не делать (сигнал вне уровней плана)" {
		t.Fatalf("ветка none: ok=%v reason=%q", ok, reason)
	}
	// Подтверждение ИИ (мягкое): нейросеть против направления — вход остаётся,
	// но платит размером (×AIAgainstMul).
	c5 := New(testCfg())
	c5.SetBudget(0.03, 1_000_000)
	c5.Feed("GAZP", "2025-03-03", t1, 96, 1500, aggs)
	if ok, _, _, mul := c5.Filter("GAZP", "2025-03-03", t1, 96, 1, -0.6); !ok || mul != testCfg().SoftSizeMul*testCfg().AIAgainstMul {
		t.Fatalf("ИИ против: ok=%v mul=%v, ожидался %v", ok, mul, testCfg().SoftSizeMul*testCfg().AIAgainstMul)
	}
	if ok, _, _, mul := c5.Filter("GAZP", "2025-03-03", t1, 96, 1, 0.6); !ok || mul != testCfg().SoftSizeMul {
		t.Fatalf("ИИ за: mul=%v, ожидался %v", mul, testCfg().SoftSizeMul)
	}
}

// TestFilterPlanApprove — пробой уровня с удержанием и объёмом разрешается
// веткой breakoutHigh (урезанный размер — продолжения анти-отбирают входы);
// статистика ветки накапливается.
func TestFilterPlanApprove(t *testing.T) {
	c := New(testCfg())
	c.SetBudget(0.03, 1_000_000)
	t1 := time.Date(2025, 3, 3, 11, 0, 0, 0, msk)
	aggs := map[string]DayAgg{"2025-02-28": {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}}
	// Цена удерживается выше вчерашнего максимума два бара с объёмом.
	c.Feed("GAZP", "2025-03-03", t1.Add(-5*time.Minute), 100.5, 1500, aggs)
	c.Feed("GAZP", "2025-03-03", t1, 100.8, 1500, aggs)
	ok, reason, br, mul := c.Filter("GAZP", "2025-03-03", t1, 100.8, 1, 0)
	if !ok || br == nil || br.Kind != "breakoutHigh" {
		t.Fatalf("пробой должен разрешаться веткой: ok=%v reason=%q br=%+v", ok, reason, br)
	}
	if mul != c.cfg.BreakoutSizeMul {
		t.Fatalf("пробой: множитель %v, ожидался %v", mul, c.cfg.BreakoutSizeMul)
	}
	c.OnEntry("GAZP", br)
	if br.Stats.Fires != 1 || br.Stats.Trades != 1 {
		t.Fatalf("статистика ветки: %+v", br.Stats)
	}
}

// TestSoftModeApprove — мягкий режим: сигнал вне веток плана разрешается
// урезанным размером (контур подстраивает, а не режет).
func TestSoftModeApprove(t *testing.T) {
	c := New(testCfg()) // SoftMode=true по умолчанию
	c.SetBudget(0.03, 1_000_000)
	t1 := time.Date(2025, 3, 3, 11, 0, 0, 0, msk)
	aggs := map[string]DayAgg{"2025-02-28": {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}}
	c.Feed("GAZP", "2025-03-03", t1, 96, 1500, aggs)
	ok, reason, br, mul := c.Filter("GAZP", "2025-03-03", t1, 96, 1, 0)
	if !ok || br != nil {
		t.Fatalf("мягкий режим должен разрешить вход вне веток: ok=%v br=%+v", ok, br)
	}
	if reason != "" || mul != c.cfg.SoftSizeMul {
		t.Fatalf("мягкий режим: reason=%q mul=%v, ожидался %v", reason, mul, c.cfg.SoftSizeMul)
	}
	if st := c.Stats(); st.ApprovedSoft != 1 {
		t.Fatalf("статистика мягкого режима: %+v", st)
	}
}

// TestNarrowModeSizeMul — в суженном режиме вход разрешён только топ-N бумагам
// и с урезанным размером.
func TestNarrowModeSizeMul(t *testing.T) {
	cfg := testCfg()
	cfg.NarrowTopN = 1 // исключаем SMLT (вторую по приоритету) из топ-N
	c := New(cfg)
	c.SetBudget(0.03, 1_000_000)
	c.SetPriorities(map[string]float64{"GAZP": 10, "SMLT": 5})
	t1 := time.Date(2025, 3, 3, 11, 0, 0, 0, msk)
	aggs := map[string]DayAgg{"2025-02-28": {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}}
	// Вчерашний день убыточный → режим суженный.
	c.RollDay(-0.01 * 1_000_000)
	c.Feed("GAZP", "2025-03-03", t1, 100.5, 1500, aggs) // топ-1 — проходит
	c.Feed("SMLT", "2025-03-03", t1, 100.5, 1500, aggs) // вне топ-N — не в плане
	if ok, reason, _, _ := c.Filter("SMLT", "2025-03-03", t1, 100.5, 1, 0); ok || reason != "бумага вне плана дня" {
		t.Fatalf("суженный режим, бумага вне топ-N: ok=%v reason=%q", ok, reason)
	}
	t2 := t1.Add(5 * time.Minute)
	c.Feed("GAZP", "2025-03-03", t2, 100.8, 1500, aggs)
	ok, _, br, mul := c.Filter("GAZP", "2025-03-03", t2, 100.8, 1, 0)
	if !ok || br == nil {
		t.Fatalf("топ-бумага в суженном режиме должна проходить")
	}
	if mul != cfg.NarrowSizeMul*cfg.BreakoutSizeMul {
		t.Fatalf("суженный режим: множитель %v, ожидался %v", mul, cfg.NarrowSizeMul*cfg.BreakoutSizeMul)
	}
}

// TestExitCheckRules — правила веток выхода: флет и всплеск объёма (ТЗ B2).
func TestExitCheckRules(t *testing.T) {
	c := New(testCfg())
	br := &Branch{Kind: "breakoutHigh", Dir: 1, Exit: ExitPlan{StopATR: 2, TakeATR: 3, TrailATR: 2, FlatMins: 30, VolSpikeMult: 3}, atr: 1, medianVol: 1000}
	// Флет: 35 минут в позиции, прибыль меньше половины стопа (0.5×2×ATR = 1% при цене 100).
	if ok, why := c.ExitCheck(br, 100.5, 100, true, 7, 5, 1000); !ok {
		t.Fatalf("флет-выход должен сработать: %s", why)
	}
	// Прогресс есть (прибыль ≥ половины стопа) — не выходим.
	if ok, _ := c.ExitCheck(br, 101.5, 100, true, 7, 5, 1000); ok {
		t.Fatal("с прогрессом флет-выход не должен срабатывать")
	}
	// Всплеск объёма против позиции: объём 3500 ≥ 3×1000 при убытке.
	if ok, why := c.ExitCheck(br, 99.5, 100, true, 2, 5, 3500); !ok {
		t.Fatalf("всплеск объёма против позиции должен закрывать: %s", why)
	}
	// Тот же объём при прибыли — не выход.
	if ok, _ := c.ExitCheck(br, 101.0, 100, true, 2, 5, 3500); ok {
		t.Fatal("всплеск объёма при прибыли не должен закрывать")
	}
}

// TestSetRejectPLCounterfactual — контрфактический учёт отклонённых: сумма
// P/L и число прибыльных накапливаются (данные для валидации Части C).
func TestSetRejectPLCounterfactual(t *testing.T) {
	cfg := testCfg()
	cfg.SoftMode = false // проверяем жёсткий отказ
	c := New(cfg)
	t1 := time.Date(2025, 3, 3, 11, 0, 0, 0, msk)
	aggs := map[string]DayAgg{"2025-02-28": {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}}
	c.Feed("GAZP", "2025-03-03", t1, 96, 1500, aggs)
	// Отклонение (сигнал вне уровней) → контрфактический минус.
	ok, _, _, _ := c.Filter("GAZP", "2025-03-03", t1, 96, 1, 0)
	if ok {
		t.Fatal("ожидается отказ вне уровней")
	}
	c.SetRejectPL("GAZP", -0.004)
	c.SetRejectPL("GAZP", +0.012)
	st := c.Stats()
	if st.Rejected != 1 || st.RejectedPL < 0.0079 || st.RejectedPL > 0.0081 || st.RejectedWins != 1 {
		t.Fatalf("контрфактика: %+v", st)
	}
}

// TestVolumeNodes — кластеры объёма: бины с аномальным объёмом становятся
// узлами (уровень = объёмно-взвешенная средняя цена бина).
func TestVolumeNodes(t *testing.T) {
	t0 := time.Date(2025, 3, 3, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	for i := 0; i < 20; i++ { // фон: цена 100, объём 100
		cs = append(cs, moex.Candle{Begin: t0.Add(time.Duration(i*5) * time.Minute), Close: 100, High: 100.1, Low: 99.9, Volume: 100})
	}
	for i := 0; i < 6; i++ { // кластер: цена 102, объём 1000
		cs = append(cs, moex.Candle{Begin: t0.Add(time.Duration(20+i) * 5 * time.Minute), Close: 102, High: 102.1, Low: 101.9, Volume: 1000})
	}
	nodes := volumeNodes(cs, 24, 1.5)
	if len(nodes) != 2 {
		t.Fatalf("ожидались 2 узла, получены %v", nodes)
	}
	if nodes[0] != 100 || nodes[1] != 102 {
		t.Fatalf("узлы: %v", nodes)
	}
}

// mcIncr — приращения случайного блуждания с шагом ±step и вероятностью
// вверх p (доля шагов вверх в выборке).
func mcIncr(step float64, upFrac float64, total int) []float64 {
	out := make([]float64, 0, total)
	nUp := int(float64(total) * upFrac)
	for i := 0; i < total; i++ {
		if i < nUp {
			out = append(out, 1+step)
		} else {
			out = append(out, 1-step)
		}
	}
	return out
}

// TestMCSymmetricWalk — сходимость Монте-Карло на известном распределении
// (ТЗ «Тесты: Монте-Карло»): симметричное блуждание с равными барьерами даёт
// P(стоп раньше тейка) = 0.5 (симметричное разорение игрока).
func TestMCSymmetricWalk(t *testing.T) {
	incr := mcIncr(0.01, 0.5, 10000)
	res := RunMC(incr, 4000, 200, 0.05, 0.05, true, 42)
	if res.PStop < 0.47 || res.PStop > 0.53 {
		t.Fatalf("симметричное блуждание: P(стоп)=%.3f, ожидалось ~0.5", res.PStop)
	}
}

// TestMCBiasedWalk — смещённое вверх блуждание: лонг доходит до тейка заметно
// чаще (P(стоп) < 0.5), шорт против хода — почти наверняка стоп. Барьеры в
// процентах в мультипликативном блуждании несимметричны по шагам (вверх ближе),
// поэтому проверяем направленный порядок и широкую полосу, а не точную формулу.
func TestMCBiasedWalk(t *testing.T) {
	incr := mcIncr(0.01, 0.6, 10000)
	res := RunMC(incr, 4000, 200, 0.05, 0.05, true, 42)
	if res.PStop < 0.05 || res.PStop > 0.2 {
		t.Fatalf("смещённое вверх блуждание: P(стоп)=%.3f, ожидалось <0.2", res.PStop)
	}
	// Шорт против смещённого вверх блуждания — стоп почти наверняка.
	resS := RunMC(incr, 2000, 200, 0.05, 0.05, false, 42)
	if resS.PStop < 0.8 {
		t.Fatalf("шорт против восходящего блуждания: P(стоп)=%.3f, ожидалось >0.8", resS.PStop)
	}
}

// TestMCDeterminism — один seed: одинаковые входы дают идентичные оценки
// (воспроизводимость A/B).
func TestMCDeterminism(t *testing.T) {
	incr := mcIncr(0.01, 0.55, 5000)
	a := RunMC(incr, 500, 100, 0.03, 0.06, true, 777)
	b := RunMC(incr, 500, 100, 0.03, 0.06, true, 777)
	if a != b {
		t.Fatalf("одинаковый seed дал разные результаты: %+v vs %+v", a, b)
	}
}

// TestMCLittleData — короткая история не позволяет оценить модель. Значение
// PStop=0.5 сохраняется для чтения старого интерфейса; Available=false, и
// вызывающий торговый гейт обязан отказать во входе.
func TestMCLittleData(t *testing.T) {
	res := RunMC(mcIncr(0.01, 0.5, 20), 100, 78, 0.02, 0.04, true, 1)
	if res.PStop != 0.5 || res.Available || res.Issue == "" {
		t.Fatalf("мало данных: P(стоп)=%.3f, ожидался нейтральный 0.5", res.PStop)
	}
}
