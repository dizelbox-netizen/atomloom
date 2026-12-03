package main

import (
	"math"
	"math/rand"
	"os"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

// optTestCandles — n дневных баров от 2026-01-01 (объём задаёт профиль ликвидности).
func optTestCandles(n, vol float64) []moex.Candle {
	out := make([]moex.Candle, int(n))
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	for i := range out {
		p := 100 + float64(i)
		out[i] = moex.Candle{Open: p, Close: p, High: p * 1.01, Low: p * 0.99,
			Volume: int(vol), Begin: base.Add(time.Duration(i) * 24 * time.Hour)}
	}
	return out
}

// TestOptChunksCoverage — все оси покрыты чанками ≤ 8 осей, слои 1–4,
// имена не повторяются; слой 1 включает выключенные в прежнем гриде модули
// (momentum/vwap/rvol-композит — дефект ТЗ).
func TestOptChunksCoverage(t *testing.T) {
	chunks := optChunks(gridAxesAll(false), 6)
	seen := map[string]bool{}
	layer1 := map[string]bool{}
	for _, ch := range chunks {
		if len(ch.Defs) > 8 {
			t.Fatalf("чанк слоя %d: %d осей > 8", ch.Layer, len(ch.Defs))
		}
		if ch.Layer < 1 || ch.Layer > 4 {
			t.Fatalf("слой %d вне 1..4", ch.Layer)
		}
		for _, d := range ch.Defs {
			if seen[d.Name] {
				t.Fatalf("ось %q встречается дважды", d.Name)
			}
			seen[d.Name] = true
			if ch.Layer == 1 {
				layer1[d.Name] = true
			}
		}
	}
	if len(seen) < 40 {
		t.Fatalf("покрыто осей %d, ожидалось ≥ 40", len(seen))
	}
	for _, n := range []string{"моментум-гейт", "vwap-фильтр", "rvol-против-композита"} {
		if !layer1[n] {
			t.Fatalf("слой 1 не содержит ось %q", n)
		}
	}
}

// TestOptGetSetRoundtrip — прочитанное значение оси равно записанному.
func TestOptGetSetRoundtrip(t *testing.T) {
	base := gridBaseCombo()
	for _, d := range gridAxesAll(false) {
		vals := optAxisVals(d)
		if len(vals) == 0 {
			t.Fatalf("ось %q без домена", d.Name)
		}
		c := base
		optSetAxis(&c, d, vals[len(vals)-1])
		if got := optGet(c, d); math.Abs(got-vals[len(vals)-1]) > 1e-9 {
			t.Fatalf("ось %q: записали %v, прочитали %v", d.Name, vals[len(vals)-1], got)
		}
	}
}

// TestTPESample — суррогат предпочитает систематически лучшее значение оси.
func TestTPESample(t *testing.T) {
	var chunk optChunk
	for _, ch := range optChunks(gridAxesAll(false), 6) {
		if ch.Layer == 1 {
			chunk = ch
			break
		}
	}
	axis := chunk.Defs[0]
	vals := optAxisVals(axis)
	rnd := rand.New(rand.NewSource(1))
	hist := make([]optHistItem, 0, 60)
	for i := 0; i < 60; i++ {
		v := vals[rnd.Intn(len(vals))]
		f := -1e18
		if v == vals[0] {
			f = 1000
		}
		hist = append(hist, optHistItem{vals: map[string]float64{axis.Name: v}, fitness: f, valid: f > 0})
	}
	good := 0
	for i := 0; i < 50; i++ {
		s := tpeSample(chunk, hist, 0.1, rand.New(rand.NewSource(int64(i))))
		if s[axis.Name] == vals[0] {
			good++
		}
	}
	if good < 40 {
		t.Fatalf("суррогат выбрал лучшее значение лишь в %d/50 случаях", good)
	}
}

// TestGAEvolveElitism — элита гарантированно выживает.
func TestGAEvolveElitism(t *testing.T) {
	var chunk optChunk
	for _, ch := range optChunks(gridAxesAll(false), 6) {
		if ch.Layer == 1 {
			chunk = ch
			break
		}
	}
	base := gridBaseCombo()
	pop := []map[string]float64{
		optRandomCombo(chunk, rand.New(rand.NewSource(1))),
		optRandomCombo(chunk, rand.New(rand.NewSource(2))),
	}
	next := gaEvolve(chunk, pop, []float64{100, -1e18}, 1, rand.New(rand.NewSource(3)))
	if len(next) == 0 {
		t.Fatal("пустое поколение")
	}
	got, want := applyVals(base, chunk, next[0]), applyVals(base, chunk, pop[0])
	for _, d := range chunk.Defs {
		if optGet(got, d) != optGet(want, d) {
			t.Fatalf("элита потеряна на оси %q", d.Name)
		}
	}
}

// TestWFWindows — разбиение walk-forward окон: свежий фолд первый, сдвиг назад.
func TestWFWindows(t *testing.T) {
	days := make([]string, 60)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range days {
		days[i] = base.Add(time.Duration(i) * 24 * time.Hour).Format("2006-01-02")
	}
	folds := wfWindows(days, 30, 7, 7, 3)
	if len(folds) != 3 {
		t.Fatalf("фолдов %d, хочу 3", len(folds))
	}
	// fold 0: opt = дни [23..52] (30 дней), val = [53..59] (7 дней); сдвиг фолда 1 — 7 дней назад.
	if folds[0].OptStart != days[23] || folds[0].OptEnd != days[52] ||
		folds[0].ValStart != days[53] || folds[0].ValEnd != days[59] {
		t.Fatalf("fold0 = %+v", folds[0])
	}
	if folds[1].OptStart != days[16] || folds[1].ValStart != days[46] {
		t.Fatalf("fold1 = %+v", folds[1])
	}
	if got := wfWindows(days[:20], 30, 7, 7, 3); len(got) != 0 {
		t.Fatalf("на 20 днях окно 30 дней не должно помещаться: %+v", got)
	}
}

// TestOptRegistryDedup — реестр прогонов: запись и чтение ключей.
func TestOptRegistryDedup(t *testing.T) {
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	optRegistryAppend(map[string]any{"key": "a", "valid": true})
	optRegistryAppend(map[string]any{"key": "b", "valid": false})
	seen := optRegistrySeen()
	if !seen["a"] || !seen["b"] {
		t.Fatalf("реестр не читается: %v", seen)
	}
	key := optComboKey(gridBaseCombo())
	optRegistryAppend(map[string]any{"key": key})
	if !optRegistrySeen()[key] {
		t.Fatal("комбинация не записана в реестр")
	}
}

// TestOptCfgRoundtrip — конфиг переживает сохранение (частичный JSON поверх дефолтов).
func TestOptCfgRoundtrip(t *testing.T) {
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	cfg := defaultOptCfg()
	cfg.MaxRuns = 555
	cfg.Engine = "ga"
	if err := saveOptCfg(cfg); err != nil {
		t.Fatal(err)
	}
	got, err := readOptCfg("data")
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxRuns != 555 || got.Engine != "ga" || got.Fit.NMin != 50 {
		t.Fatalf("конфиг потерян: %+v", got)
	}
	if err := os.WriteFile(optCfgPath(), []byte(`{"mode":"legacy"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = readOptCfg("data")
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != "legacy" || got.MaxRuns != 900 { // частичный файл → дефолтные поля
		t.Fatalf("частичный конфиг: %+v", got)
	}
}

// TestOptProfiles — кластеризация бумаг по обороту.
func TestOptProfiles(t *testing.T) {
	uni := []optLoaded{
		{ticker: "BLUE", candles: optTestCandles(20, 1e9)},
		{ticker: "MID", candles: optTestCandles(20, 1e6)},
		{ticker: "THIN", candles: optTestCandles(20, 1e3)},
	}
	got := optProfiles(uni)
	if got["BLUE"] != "голубые фишки" {
		t.Fatalf("BLUE: %q", got["BLUE"])
	}
	if got["THIN"] != "волатильный малый кап" {
		t.Fatalf("THIN: %q", got["THIN"])
	}
	if got["MID"] != "средний оборот" {
		t.Fatalf("MID: %q", got["MID"])
	}
}

// TestOptFoldSlice — срез фолда: прогрев, границы, выравнивание ИИ-массива.
func TestOptFoldSlice(t *testing.T) {
	ai := make([]float64, 100)
	for i := range ai {
		ai[i] = float64(i)
	}
	bsp := []backtest.BasketStock{{Ticker: "SBER", Candles: optTestCandles(100, 1e6), AI: ai, IntervalMinutes: 5}}
	// Окно: opt с 61-го дня (2026-03-03), val 5 дней с 2026-04-01.
	f := wfFold{OptStart: "2026-03-02", OptEnd: "2026-03-31", ValStart: "2026-04-01", ValEnd: "2026-04-05"}
	slice := optFoldSlice(bsp, f, 240)
	if len(slice) != 1 {
		t.Fatalf("срез пуст: %+v", slice)
	}
	s := slice[0]
	if s.IntervalMinutes != 5 {
		t.Fatalf("source interval lost in optimization fold: %+v", s)
	}
	if s.WarmupBars != 60 { // бары до optStart (60 полных дней до 2026-03-02)
		t.Fatalf("WarmupBars = %d, хочу 60", s.WarmupBars)
	}
	if len(s.Candles) != 90 { // прогрев 60 + 30 дней разработки; validation не входит
		t.Fatalf("длина среза %d, хочу 95", len(s.Candles))
	}
	if len(s.AI) != len(s.Candles) || s.AI[0] != 0 || s.AI[len(s.AI)-1] != 89 {
		t.Fatalf("ИИ не выровнен: длина %d", len(s.AI))
	}
}

// TestOptProfileRules — пороги профилей превращаются в пер-тикерные правила
// только при ужесточении против базы.
func TestOptProfileRules(t *testing.T) {
	prof := []optProfile{
		{Name: "голубые фишки", Tickers: []string{"SBER", "GAZP"}, Th: map[string]float64{"min-score": 0.9}},
		{Name: "средний оборот", Tickers: []string{"FEES"}, Th: map[string]float64{"min-score": 0.5}}, // слабее базы
	}
	rules := optProfileRules(prof, 0.65)
	if len(rules) != 2 {
		t.Fatalf("правил %d, хочу 2 (ослабляющий профиль отброшен)", len(rules))
	}
	for _, r := range rules {
		if r.Ticker == "" || r.BestTh <= 0.65 || r.KeptN <= 0 {
			t.Fatalf("битое правило %+v", r)
		}
	}
}

// TestOptApplyATRRanges — диапазоны ATR-осей переопределяются конфигом.
func TestOptApplyATRRanges(t *testing.T) {
	cfg := defaultOptCfg()
	cfg.ATRStopKs = []float64{0.5, 1.5}
	defs := optApplyATRRanges(gridAxesAll(false), cfg)
	for _, d := range defs {
		if d.Name == "стоп ×ATR" {
			if len(d.Floats) != 2 || d.Floats[0] != 0.5 {
				t.Fatalf("диапазон стоп ×ATR не из конфига: %v", d.Floats)
			}
			return
		}
	}
	t.Fatal("ось стоп ×ATR не найдена")
}

func TestOptimizerPassesSignalAndExitSettingsToSimulator(t *testing.T) {
	combo := gridCombo{
		ATRStopK: 1.5, ATRTakeK: 3, ATRTrailK: 2,
		MarketRegimeGate: 2, AIEarlyRelaxSize: .35,
		ExitSignalStrong: .9, ExitSignalProfit: .012,
	}
	params := optimizerParams(combo, 1e6)
	if params.ATRStopK != combo.ATRStopK || params.ATRTakeK != combo.ATRTakeK || params.ATRTrailK != combo.ATRTrailK ||
		params.MarketRegimeGate != combo.MarketRegimeGate || params.AIEarlyRelaxSize != combo.AIEarlyRelaxSize ||
		params.ExitSignalStrong != combo.ExitSignalStrong || params.ExitSignalProfit != combo.ExitSignalProfit {
		t.Fatalf("optimizer settings were lost before simulation: %+v", params)
	}
}

func TestOptimizerEarlierExitChecksOnlyAfterOvernightCarry(t *testing.T) {
	axes := gridAxesAll(false)
	base := optRes{Cfg: optimizerIntradayMargins(gridBaseCombo())}
	if checks := optEarlierExitCandidates(base, axes); len(checks) != 0 {
		t.Fatalf("flat base spends budget on exit timing: %+v", checks)
	}
	base.OvernightCarryViolations = 4
	checks := optEarlierExitCandidates(base, axes)
	if len(checks) != 2 {
		t.Fatalf("want two earlier values from the exit axis, got %d", len(checks))
	}
	for i, minutes := range []int{10, 20} {
		expected := base.Cfg
		expected.IntradayExitMin = minutes
		if checks[i] != optimizerIntradayMargins(expected) {
			t.Fatalf("earlier exit changed another setting: %+v", checks[i])
		}
	}
	base.Cfg.Intraday = false
	if checks := optEarlierExitCandidates(base, axes); len(checks) != 0 {
		t.Fatalf("overnight profile entered intraday search: %+v", checks)
	}
	if check := optExitTimingResult(base); check.NetRub != nil || check.OvernightCarries != 4 {
		t.Fatalf("unverified calculation projected a financial result: %+v", check)
	}
}
