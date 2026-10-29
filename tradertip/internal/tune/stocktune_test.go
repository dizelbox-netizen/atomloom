package tune

// Тесты индивидуальной самонастройки бумаг (14.10.2026): паспорт движения
// (классификация характеров), пер-тикерная калибровка с walk-forward гейтом,
// запись осей «тикер X» (только ужесточение) и аддитивное применение в Active.

import (
	"testing"
	"time"

	"tradertip/internal/moex"
)

// syntheticBars — 5-м свечи: восходящий тренд (трендовость высокая) или пила
// (чередование ходов), с указанной дневной размашистостью.
func syntheticBars(trend bool, days int) []moex.Candle {
	var cs []moex.Candle
	t0 := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	p := 100.0
	for d := 0; d < days; d++ {
		day := t0.AddDate(0, 0, d)
		// 78 баров 5м ≈ торговый день.
		for i := 0; i < 78; i++ {
			step := 0.05
			if !trend {
				// пила: каждый час ход разворачивается.
				if (i/6)%2 == 1 {
					step = -0.05
				}
			} else {
				step *= 1 // устойчивый ход вверх
			}
			p += step
			cs = append(cs, moex.Candle{
				Begin: day.Add(time.Duration(i*5) * time.Minute),
				Open:  p - step, High: p + 0.02, Low: p - 0.06, Close: p, Volume: 1000,
			})
		}
	}
	return cs
}

// TestStockProfileCharacter — паспорт различает трендовую бумагу и пилу.
func TestStockProfileCharacter(t *testing.T) {
	tr := ProfileOf("TREND", syntheticBars(true, 20))
	if tr.Trendiness < 0.56 || tr.Character() != "трендовая" {
		t.Fatalf("трендовая синтетика: trendiness=%.2f, характер %q", tr.Trendiness, tr.Character())
	}
	chop := ProfileOf("SAW", syntheticBars(false, 20))
	if ch := chop.Character(); ch != "пила" && ch != "средняя" {
		t.Fatalf("пила: revert=%.2f, характер %q", chop.RevertPct, ch)
	}
	if chop.RevertPct <= tr.RevertPct {
		t.Fatalf("у пилы возвратность должна быть выше, чем у тренда: %.2f vs %.2f", chop.RevertPct, tr.RevertPct)
	}
}

// stockPoints — кандидаты: у «плохой» бумаги профит только у сильных сигналов
// (score 0.95, запас от плавающей точки), слабые (0.62) — систематический минус.
func stockPoints(day string, n int, strongOnly bool) []StockPoint {
	pts := make([]StockPoint, 0, n)
	for i := 0; i < n; i++ {
		score := 0.62
		if i%2 == 1 {
			score = 0.95
		}
		fwd := -0.30
		if strongOnly && score >= 0.90 {
			fwd = 0.50
		}
		pts = append(pts, StockPoint{Day: day, Score: score, RVOL: 1.5, Fwd: fwd})
	}
	return pts
}

// TestMineStockRulesFindsWeakSignals — бумага, где слабые сигналы сливают,
// получает индивидуальные ступени min-score; бумага без структуры — не получает.
func TestMineStockRules(t *testing.T) {
	points := map[string][]StockPoint{}
	// 20 дней: train 14, test 6 (два окна по 3 дня).
	for d := 1; d <= 20; d++ {
		day := time.Date(2026, 9, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		points["BAD"] = append(points["BAD"], stockPoints(day, 30, true)...)
		points["FLAT"] = append(points["FLAT"], stockPoints(day, 30, false)...)
	}
	rules := MineStockRules(points, 0.60, 0.9, 0.25, 30)
	var bad *StockRule
	for i := range rules {
		if rules[i].Ticker == "BAD" {
			bad = &rules[i]
		}
	}
	if bad == nil {
		t.Fatal("бумага BAD должна получить индивидуальные ступени min-score")
	}
	if bad.MinScoreSteps == 0 || bad.TunedExp <= bad.BaseExp {
		t.Fatalf("ступени/OOS некорректны: %+v", bad)
	}
	for _, r := range rules {
		if r.Ticker == "FLAT" {
			// FLAT без градиента по силе не получает порогов, но как СТАБИЛЬНО
			// убыточная (все кандидаты в минус на обоих окнах) — получает ЗАПРЕТ
			// (15.10.2026): не торговать бумагу без положительного ожидания.
			if !r.Forbid {
				t.Fatalf("FLAT должен получить запрет (стабильный лузер): %+v", r)
			}
			if r.MinScoreSteps+r.RVOLSteps+r.CompGateSteps != 0 {
				t.Fatalf("FLAT не должен получать порогов: %+v", r)
			}
		}
	}
	// Клампы: ступени не выходят за капы.
	if bad.MinScoreSteps > StockMaxMinScoreSteps || bad.RVOLSteps > StockMaxRVOLSteps || bad.CompGateSteps > StockMaxCompGateSteps {
		t.Fatalf("ступени вне капов: %+v", bad)
	}
}

// TestMineStockRulesForbid — бумага без градиента силы, но со СТАБИЛЬНО
// отрицательным ожиданием на обоих тестовых окнах, получает ЗАПРЕТ; ось
// тикера запрещается, Active отдаёт Forbidden (входы блокируются движком).
func TestMineStockRulesForbid(t *testing.T) {
	points := map[string][]StockPoint{}
	for d := 1; d <= 20; d++ {
		day := time.Date(2026, 9, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		points["LOSS"] = append(points["LOSS"], stockPoints(day, 30, false)...)
	}
	rules := MineStockRules(points, 0.60, 0.9, 0.25, 30)
	var fb *StockRule
	for i := range rules {
		if rules[i].Ticker == "LOSS" && rules[i].Forbid {
			fb = &rules[i]
		}
	}
	if fb == nil {
		t.Fatalf("стабильно убыточная бумага должна получить запрет: %+v", rules)
	}
	if fb.BaseExp >= 0 {
		t.Fatalf("ожидание запрета должно быть отрицательным: %+v", fb)
	}
	// Прикладной уровень: ось тикера запрещена, Active отдаёт Forbidden.
	p := newTestProvider(t, ModeApply)
	if n := p.ApplyStockTune([]StockRule{{Ticker: "LOSS", Forbid: true}}, time.Now()); n != 1 {
		t.Fatalf("запрет должен примениться, applied=%d", n)
	}
	if th := p.Active(EntryCtx{Hour: 10, Ticker: "LOSS"}); !th.Forbidden {
		t.Fatal("ось тикера с запретом должна отдавать Forbidden в Active")
	}
	if th := p.Active(EntryCtx{Hour: 10, Ticker: "OK"}); th.Forbidden {
		t.Fatal("запрет не должен распространяться на другие бумаги")
	}
}

// TestApplyStockTuneOnlyTightens — ось тикера не ослабляет уже стоящие ступени
// грида/бандита, клампится и видна в Active() аддитивно к ячейкам контекста.
func TestApplyStockTuneOnlyTightens(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	// Существующая ось тикера (от грида): min-score +2 ступени.
	p.tbl.Axes["тикер SBER"] = &CellState{MinScoreSteps: 2}
	rules := []StockRule{{Ticker: "SBER", Character: "пила", MinScoreSteps: 4, RVOLSteps: 3, CompGateSteps: 2, TestN: 100, BaseExp: -0.2, TunedExp: 0.1}}
	if n := p.ApplyStockTune(rules, time.Now()); n != 1 {
		t.Fatalf("правило должно примениться, applied=%d", n)
	}
	st := p.tbl.Axes["тикер SBER"]
	if st.MinScoreSteps != 4 || st.RVOLSteps != 3 || st.Gates.CompositeGateSub < 0.1 {
		t.Fatalf("ось тикера не обновлена: %+v", st)
	}
	// Слабое правило не ослабляет существующую ось.
	p.ApplyStockTune([]StockRule{{Ticker: "SBER", MinScoreSteps: 1, RVOLSteps: 1}}, time.Now())
	if p.tbl.Axes["тикер SBER"].MinScoreSteps != 4 {
		t.Fatalf("ослабление запрещено: %+v", p.tbl.Axes["тикер SBER"])
	}
	// Active: индивидуальная ось аддитивна к ячейке контекста.
	p.tbl.Axes["час 10"] = &CellState{MinScoreSteps: 1}
	th := p.Active(EntryCtx{Hour: 10, Regime: "боковик", Turnover: 500000, Vol: 1.0, Ticker: "SBER"})
	want := float64(4+1) * StepMinScore
	if th.MinScoreAdd != want {
		t.Fatalf("индивидуальная ось должна складываться с ячейкой: got %.2f want %.2f", th.MinScoreAdd, want)
	}
	if th.RVOLAdd != 3*StepRVOL {
		t.Fatalf("rvol-ступень тикера не дошла: %.2f", th.RVOLAdd)
	}
	if th.CompositeGateSub < 0.1 {
		t.Fatalf("композит-гейт тикера не дошёл: %.2f", th.CompositeGateSub)
	}
	// Клампы аддитивности.
	// Клампы аддитивности (кап — «жёсткий» максимум, T285 27.10.2026).
	p.tbl.Axes["час 10"].MinScoreSteps = 8
	th = p.Active(EntryCtx{Hour: 10, Ticker: "SBER"})
	if th.MinScoreAdd > HardMinScoreAdd+1e-9 {
		t.Fatalf("кламп HardMinScoreAdd нарушен: %.2f", th.MinScoreAdd)
	}
}

// TestSaveLoadStockTune — roundtrip файла правил.
func TestSaveLoadStockTune(t *testing.T) {
	dir := t.TempDir()
	rules := []StockRule{{Ticker: "GEMC", Character: "пила", MinScoreSteps: 3, CompGateSteps: 2, TestN: 80}}
	if err := SaveStockTune(dir, rules); err != nil {
		t.Fatal(err)
	}
	got := LoadStockTune(dir)
	if len(got) != 1 || got[0].Ticker != "GEMC" || got[0].CompGateSteps != 2 {
		t.Fatalf("roundtrip не удался: %+v", got)
	}
	if LoadStockTune(t.TempDir()) != nil {
		t.Fatal("без файла — nil")
	}
}

// TestApplyStockTuneReplaceLiftsStaleForbid — семантика ЗАМЕНЫ (19.10.2026):
// своя ось (StockSrc) заменяется новым правилом целиком, включая снятие
// запрета, потерявшего OOS-оправдание (иначе запрет-«вампир» вечен: у
// запрещённой бумаги нет сделок, purge контура 1 её ось не снимает);
// ось, выпавшая из набора правил, удаляется; чужой голый запрет (наследие
// старого stock-tune) снимается; чужая ось со ступенями (грид) не трогается.
func TestApplyStockTuneReplaceLiftsStaleForbid(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Axes["тикер AAA"] = &CellState{Forbidden: true, StockSrc: true}         // свой запрет
	p.tbl.Axes["тикер BBB"] = &CellState{Forbidden: true}                         // чужой голый запрет
	p.tbl.Axes["тикер CCC"] = &CellState{Forbidden: true, MinScoreSteps: 2, N: 7} // чужая с содержимым
	rules := []StockRule{{Ticker: "DDD", MinScoreSteps: 2, TestN: 50}}
	if n := p.ApplyStockTune(rules, time.Now()); n != 3 {
		t.Fatalf("ожидалось 3 изменения (AAA снят, BBB снят, DDD создан), got %d", n)
	}
	if _, ok := p.tbl.Axes["тикер AAA"]; ok {
		t.Fatal("свой запрет должен сниматься при пересчёте без правила")
	}
	if _, ok := p.tbl.Axes["тикер BBB"]; ok {
		t.Fatal("голый чужой запрет (наследие старого stock-tune) должен сниматься")
	}
	if st := p.tbl.Axes["тикер CCC"]; st == nil || !st.Forbidden {
		t.Fatalf("чужая ось с содержимым не должна сниматься: %+v", st)
	}
	if st := p.tbl.Axes["тикер DDD"]; st == nil || !st.StockSrc || st.MinScoreSteps != 2 {
		t.Fatalf("новое правило не записано своей осью: %+v", st)
	}
	// Идемпотентность: то же правило — ноль изменений (журнал не спамится).
	if n := p.ApplyStockTune(rules, time.Now()); n != 0 {
		t.Fatalf("повторное применение не должно менять таблицу, got %d", n)
	}
	// Ослабление правила заменяет СВОЮ ось (для своих ослабление разрешено).
	rules[0].MinScoreSteps = 1
	if n := p.ApplyStockTune(rules, time.Now()); n != 1 {
		t.Fatalf("ослабление своей оси должно применяться, got %d", n)
	}
	if p.tbl.Axes["тикер DDD"].MinScoreSteps != 1 {
		t.Fatalf("своя ось должна заменяться новым правилом: %+v", p.tbl.Axes["тикер DDD"])
	}
	// Запрет ставится своей оси и снимается вместе с правилом.
	if n := p.ApplyStockTune([]StockRule{{Ticker: "DDD", Forbid: true, TestN: 50}}, time.Now()); n != 1 {
		t.Fatalf("запрет не применён, got %d", n)
	}
	if !p.tbl.Axes["тикер DDD"].Forbidden {
		t.Fatalf("запрет не поставлен: %+v", p.tbl.Axes["тикер DDD"])
	}
	if n := p.ApplyStockTune(nil, time.Now()); n != 1 {
		t.Fatalf("ось без правила должна удаляться (снятие запрета-вампира), got %d", n)
	}
	if _, ok := p.tbl.Axes["тикер DDD"]; ok {
		t.Fatal("ось удалена, но всё ещё в таблице")
	}
}
