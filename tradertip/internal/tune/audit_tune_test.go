package tune

// Файл audit_tune_test.go — Фаза 5 аудита: САМОНАСТРОЙКА (internal/tune)
// против независимой ре-деривации. Сверяются:
//   - WilsonUCB — против ручной формулы интервала Уилсона (95%, z=1.96);
//   - Active — никогда не возвращает добавки ниже нуля и аддитивно складывает
//     глобальную линию контура 2 и первое специфичное правило (ячейка/ось);
//   - «за раз меняется один параметр» — один Observe не может изменить два
//     состояния;
//   - лестница tighten/relax симметрична (спуск с максимума возвращает исходные
//     ступени и добавки гейтов — нет потерь от округления);
//   - экономика 4.2 блокирует ТОЛЬКО коррекции (добавки > 0), базовая пустая
//     таблица даёт нулевой вклад (эталонный пересчёт);
//   - рассинхрон контрактов: активные пороги ДВИЖКА (Active) учитывают
//     расширенную лестницу гейтов, а экономическая активнаяИтог (activeThresholds)
//     — нет (документированное ограничение методологии 4.2; при исправлении
//     обновить и этот тест-документ).

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/trades"
)

// refWilsonUCB — независимая запись интервала Уилсона (95%, z=1.96).
func refWilsonUCB(wins, n int) float64 {
	if n == 0 {
		return 0
	}
	z := 1.96
	p := float64(wins) / float64(n)
	nn := float64(n)
	denom := 1 + z*z/nn
	centre := p + z*z/(2*nn)
	radius := z * math.Sqrt(p*(1-p)/nn+z*z/(4*nn*nn))
	return (centre + radius) / denom
}

// TestAuditTuneWilsonUCBReference — против независимой формулы на решётке.
func TestAuditTuneWilsonUCBReference(t *testing.T) {
	for _, n := range []int{1, 2, 5, 10, 20, 50, 100, 1000} {
		for w := 0; w <= n; w += max(1, n/7) {
			got, want := WilsonUCB(w, n), refWilsonUCB(w, n)
			if math.Abs(got-want) > 1e-12 {
				t.Fatalf("WilsonUCB(%d,%d)=%.12f, эталон %.12f", w, n, got, want)
			}
			if got < -1e-9 || got > 1+1e-9 {
				t.Fatalf("WilsonUCB(%d,%d)=%v — вне [0,1] (эпсилон 1e-9 на 100%%-выборке)", w, n, got)
			}
		}
	}
	// Свойство: больше данных при том же винрейте — уже интервал.
	if WilsonUCB(5, 10) <= WilsonUCB(50, 100) {
		t.Fatal("UCB обязан сужаться с ростом выборки при одинаковом винрейте")
	}
	if w := WilsonUCB(0, 0); w != 0 {
		t.Fatalf("UCB(0,0)=%v, ожидали 0 (нет данных)", w)
	}
}

// TestAuditTuneActiveNeverWeakens — Active() возвращает добавки ≥ 0 и аддитивно
// комбинирует глобальную линию с первым специфичным правилом по иерархии.
// Инвариант «флаги — жёсткий дефолт» (движок прибавляет добавки к флагу,
// поэтому отрицательная добавка означала бы ослабление ниже флага).
func TestAuditTuneActiveNeverWeakens(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	// Глобальная линия контура 2: +0.10 к min-score, +0.20 к rvol, ×1.5 к обороту.
	p.tbl.Global = &CellState{MinScoreSteps: 2, RVOLSteps: 2, TurnSteps: 1}
	// Часовая ось: +0.05 к min-score — должна СЛОЖИТЬСЯ с глобальной (не заменить).
	// Глобальная линия всегда активна; первое специфичное правило (ячейка/ось)
	// аддитивно ужесточает ЕЁ, и дальше иерархия не смотрится.
	p.tbl.Axes["час 10"] = &CellState{MinScoreSteps: 1}

	ctx := EntryCtx{Hour: 10, Regime: "боковик", Turnover: 2000000, Vol: 2.0}
	th := p.Active(ctx)
	wantMin := round2(float64(2)*StepMinScore + float64(1)*StepMinScore)
	wantRVOL := round2(float64(2) * StepRVOL)
	wantTurn := turnMult(1)
	if th.MinScoreAdd != wantMin {
		t.Fatalf("MinScoreAdd=%v, ожидали глобальный 2×%.2f + часовая ось 1×%.2f = %.2f",
			th.MinScoreAdd, StepMinScore, StepMinScore, wantMin)
	}
	if th.RVOLAdd != wantRVOL {
		t.Fatalf("RVOLAdd=%v, ожидали 2×%v=%.2f (глобальный без специфики)", th.RVOLAdd, StepRVOL, wantRVOL)
	}
	if th.TurnMult != wantTurn {
		t.Fatalf("TurnMult=%v, ожидали %.2f", th.TurnMult, wantTurn)
	}
	// Случай B: точная ячейка с запретом — в ДРУГОМ сценарии: запрет ячейки
	// распространяется в Active (и не смешивается с часовой осью — иерархия
	// применяет первое специфичное правило). Проверяем на контексте без оси.
	cell := (&Cell{Hour: 11, Regime: "боковик", Liquidity: "высокая >1M", Vol: "средняя 1-3%"}).String()
	p.tbl.Cells[cell] = &CellState{Forbidden: true}
	ctxB := EntryCtx{Hour: 11, Regime: "боковик", Turnover: 2000000, Vol: 2.0}
	thB := p.Active(ctxB)
	if !thB.Forbidden {
		t.Fatal("Forbidden ячейки должен распространиться на Active")
	}
	if thB.MinScoreAdd != round2(float64(2)*StepMinScore) {
		t.Fatalf("запрещающая ячейка не должна гасить глобальную линию (только +0.10 глобал): got %+v", thB)
	}
	// Ни одна добавка не отрицательна ни на каком контексте решётки.
	for h := 10; h <= 18; h++ {
		for _, reg := range []string{"", "тренд", "боковик", "волатильность"} {
			for _, turn := range []float64{5, 20000, 900000, 9000000} {
				for _, vol := range []float64{0.2, 2.0, 5.0} {
					th := p.Active(EntryCtx{Hour: h, Regime: reg, Turnover: turn, Vol: vol})
					if th.MinScoreAdd < 0 || th.RVOLAdd < 0 || th.TurnMult < 1 {
						t.Fatalf("Active ослабляет: %+v (ctx h=%d %s turn=%.0f vol=%.1f)", th, h, reg, turn, vol)
					}
					// Аддитивность по всем добавкам гейтов — тоже неотрицательные.
					if th.CompositeGateSub < 0 || th.ConflictSub < 0 || th.BreadthAdd < 0 ||
						th.MaxVolSub < 0 || th.PeakSub < 0 || th.KnifeSub < 0 ||
						th.WeakRvolAdd < 0 || th.WeakCompAdd < 0 || th.AIMinCompAdd < 0 ||
						th.AIMinRvolAdd < 0 || th.AIMaxVolSub < 0 || th.StopVetoAdd < 0 {
						t.Fatalf("отрицательная гейт-добавка: %+v", th)
					}
				}
			}
		}
	}
}

// TestAuditTuneOneChangePerObserve — «за раз меняется один параметр» (раздел 2 ТЗ):
// если и ячейка, и часовая ось одновременно «доросли» до ужесточения, один вызов
// Observe применЯЕТ ровно одно изменение (первое по иерархии), остальные ждут.
func TestAuditTuneOneChangePerObserve(t *testing.T) {
	lowEvidence(t, MinCellN)
	p := newTestProvider(t, ModeApply)
	// Бенчмарк 60%: глобально 30 побед из 50.
	p.globalN, p.globalWins = 50, 30
	// Ячейка и часовая ось — обе «готовы» к ужесточению (0 побед → UCB ≪ 0.6),
	// окно наблюдения истекло (LastChange сутки назад > 12ч, SinceChange=10 ≥ 2).
	past := time.Now().Add(-24 * time.Hour).Format(time.RFC3339)
	cell := (&Cell{Hour: 10, Regime: "боковик", Liquidity: "высокая >1M", Vol: "средняя 1-3%"}).String()
	p.tbl.Cells[cell] = &CellState{N: 50, Wins: 0, LastChange: past, LastTighten: past, SinceChange: 10, RecentLosses: []string{"a", "b", "c"}}
	ctx := EntryCtx{Hour: 10, Regime: "боковик", Turnover: 2000000, Vol: 2.0}
	axisSt := &CellState{N: 50, Wins: 0, LastChange: past, LastTighten: past, SinceChange: 10, RecentLosses: []string{"x", "y", "z"}}
	axisSt.Gates = Thresholds{CompositeGateSub: 0}
	p.tbl.Axes["час 10"] = axisSt

	before := p.tbl.Version
	p.Observe(ctx, Outcome{TradeID: "t", PnL: -100, Win: false}, time.Now())

	cellSt := p.tbl.Cells[cell]
	if cellSt.MinScoreSteps != 1 {
		t.Fatalf("ячейка (первая по иерархии) должна получить ранг, got %+v", cellSt)
	}
	if axisSt.MinScoreSteps != 0 {
		t.Fatalf("часовая ось НЕ должна измениться в том же вызове (одно изменение за раз): %+v", axisSt)
	}
	if p.tbl.Version != before+1 {
		t.Fatalf("версия профиля должна вырасти ровно на 1 (одно изменение), got %d→%d", before, p.tbl.Version)
	}
}

// TestAuditTuneLadderSymmetric — подъём и спуск по лестнице симметричны:
// состояние после полного цикла tighten→relax идентично исходному (нет потерь
// от округления накопленных добавок гейтов).
func TestAuditTuneLadderSymmetric(t *testing.T) {
	st := &CellState{}
	// Полная расширенная лестница включена (все ступени) + базовая тройка.
	rungs := AllGateRungs()
	var ladder []string
	for _, r := range rungs {
		ladder = append(ladder, r.Name)
	}
	hop := &LiveProvider{gateLadder: buildGateLadder(ladder)}
	// Поднимаемся до «дна» (максимум лестницы или запрет).
	steps := 0
	for steps < 100 {
		before := *st
		param, _, _, ok := hop.tighten(st)
		if !ok {
			*st = before
			break
		}
		steps++
		_ = param
	}
	if !st.tightened() {
		t.Fatalf("лестница не достигла максимума: %+v", st)
	}
	// Обратный ход.
	desc := 0
	for desc < 100 {
		param, _, _, ok := hop.relax(st)
		if !ok {
			break
		}
		desc++
		_ = param
	}
	if st.MinScoreSteps != 0 || st.RVOLSteps != 0 || st.TurnSteps != 0 || st.ExtraSteps != 0 || st.Forbidden {
		t.Fatalf("после спуска лестница не вернулась к нулю: %+v", st)
	}
	// После спуска Gates всех ступеней — ноль (Loosen симметричен Tighten).
	th := st.Gates
	for _, r := range rungs {
		if r.Active(&th) {
			t.Fatalf("ступень %s активна после полного цикла: %+v", r.Name, th)
		}
	}
}

// refContribution — эталонный вклад корректировок: P/L только тех сделок, что
// профиль пропустил бы (заблокировал), со знаком «−»… на самом деле вклад =
// (P/L пройденных) − (P/L всех). Сделка считается заблокированной ТОЛЬКО
// правилом с добавкой > 0; пустая таблица не блокирует ничего.
func refContribution(all []trades.Trade, bases Bases, tbl *LiveTable) (live, def float64) {
	for _, tr := range all {
		th := activeThresholds(tbl, EntryCtx{
			Hour:     hourOfRFC3339(tr.EntryTime),
			Regime:   tr.Regime,
			Turnover: tr.EntryTurnover,
			Vol:      tr.Vol,
		})
		def += tr.PnL
		blocked := false
		if th.Forbidden {
			blocked = true
		}
		if th.MinScoreAdd > 0 && tr.Score > 0 && bases.MinScore > 0 && tr.Score < bases.MinScore+th.MinScoreAdd {
			blocked = true
		}
		// (только проверяемые поля — зеркало profileAllowsView)
		if !blocked {
			live += tr.PnL
		}
	}
	return live, def
}

// TestAuditTuneEconomicsBlocksOnlyCorrections — пустая таблица = дефолтный профиль
// = нулевой вклад; правило ужесточает только добавкой > 0 (базовые флаги в архивной
// сделке не «блокируются» — иначе в вклад затесался бы эффект смены флагов).
func TestAuditTuneEconomicsBlocksOnlyCorrections(t *testing.T) {
	bases := Bases{MinScore: 0.65, RVOLMin: 0.7, MinTurnover: 20000}
	mkT := func(score, pnl float64) trades.Trade {
		return trades.Trade{EntryTime: "2026-09-10T12:00:00+03:00", Ticker: "TEST", PnL: pnl,
			Score: score, EntryRvol: 1.5, EntryTurnover: 100000, ContextSource: "snapshot"}
	}
	// 6 сделок: три ниже порога (score 0.6) убыточны, три выше (0.9) прибыльны.
	all := []trades.Trade{
		mkT(0.6, -100), mkT(0.6, -100), mkT(0.6, -100), // убыточные, слабые
		mkT(0.9, 200), mkT(0.9, 200), mkT(0.9, 200), // прибыльные, сильные
	}
	// Пустая таблица: вклад 0 — ничего не блокируется.
	if live, def := refContribution(all, bases, &LiveTable{}); live != def {
		t.Fatalf("пустая таблица должна иметь нулевой вклад: live=%v def=%v", live, def)
	}
	// EconomicsOf требует ≥ 2×EconomicsWindow дней — для маленького набора днями
	// не расчесть; проверяем чисто через profileAllowsView — пустая таблица
	// пропускает всё.
	for _, tr := range all {
		if !profileAllowsView(tr, bases, &LiveTable{}) {
			t.Fatalf("пустой профиль не должен блокировать: %+v", tr)
		}
	}
	// Таблица с ужесточением min-score +0.10 (порог 0.75): сделки со score < 0.75
	// блокируются — обе группы: слабые(0.6) блок, сильные(0.9) пропуск.
	tbl := &LiveTable{Axes: map[string]*CellState{
		"час 12": {MinScoreSteps: 2}, // +0.10
	}}
	blocked := 0
	for _, tr := range all {
		if !profileAllowsView(tr, bases, tbl) {
			blocked++
		}
	}
	if blocked != 3 {
		t.Fatalf("ожидали 3 заблокированных (слабые убыточные), got %d", blocked)
	}
	// Вклад корректировок = live−def = только заблокированных нет: −300 (убытки
	// слабых отброшены), то есть live = +600, def = +300, contributing = +300.
	if live, def := refContribution(all, bases, tbl); live-def != 300 {
		t.Fatalf("вклад корректировок должен быть +300 (убыточные слабые блокированы), got live=%v def=%v d=%v", live, def, live-def)
	}
	// Базовый флаг БЕЗ коррекции не блокирует архивную сделку (score 0.6 < 0.65 —
	// но сделка из дефолтного прогона, коррекции нет → пропуск).
	noAdd := &LiveTable{Axes: map[string]*CellState{}}
	if !profileAllowsView(mkT(0.6, -100), bases, noAdd) {
		t.Fatal("базовый флаг без коррекции не должен блокировать в экономике")
	}
}

// TestAuditTuneGateVSEconomicsContract — документирование методологии 4.2:
// Active (движок) учитывает расширенную лестницу гейтов в активных порогах,
// а активнаяИтог (economics) — нет. Это КОНТРАКТ-ТЕСТ текущего поведения:
// при исправлении экономики на учёт гейтов обновить и этот тест.
func TestAuditTuneGateVSEconomicsContract(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	cell := (&Cell{Hour: 13, Regime: "боковик", Liquidity: "высокая >1M", Vol: "средняя 1-3%"}).String()
	// Ячейка несёт расширенную гейт-добавку composite-gate (в реальности ступени
	// гейтов всегда сопровождаются ExtraSteps>0 — лестница; tightened() зависит от
	// ExtraSteps, поэтому ставим 1 ступень).
	p.tbl.Cells[cell] = &CellState{ExtraSteps: 1, Gates: Thresholds{CompositeGateSub: 0.05}}
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 2000000, Vol: 2.0}

	liveTh := p.Active(ctx)
	ecoTh := activeThresholds(p.tbl, ctx)

	if liveTh.CompositeGateSub <= 0 {
		t.Fatalf("движковый Active обязан видеть гейт-добавку ячейки, got %+v", liveTh)
	}
	// Известное ограничение: экономическая активнаяИтог гейт-добавок не видит.
	// Тест фиксирует РАЗОШЕДШИЙСЯ контракт — он должен стать ассертом на равенство
	// (ecoTh == liveTh по всем гейтам), когда экономика начнёт учитывать лестницу.
	if ecoTh.CompositeGateSub != 0 {
		t.Fatalf("сейчас экономика не учитывает гейты: ecoTh=%+v", ecoTh)
	}
	t.Logf("известный рассинхрон: движок видит CompositeGateSub=%.2f, экономика 0.00 — см. AUDIT-LOG фаза 5", liveTh.CompositeGateSub)
}
