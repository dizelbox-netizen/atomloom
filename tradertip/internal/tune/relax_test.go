package tune

// Файл relax_test.go — тесты контура ослабления простоя (IdleRelax,
// 24.10.2026): триггер серии простоя, лестница с полами/капами, режим observe
// (только журнал), TTL, анти-качели (откат по убыткам + cooldown), применение
// к Thresholds с клампами.

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var relaxNow = time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

// idle — три дня простоя (0 входов, достаточно пороговых отклонений).
func idleDays(t *testing.T, p *LiveProvider, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		p.ObserveIdle(relaxNow.AddDate(0, 0, i), 0, 300)
	}
}

// TestRelaxIdleTriggersLadder — 3 дня простоя → первый шаг лестницы (minScore
// −0.05); ещё 3 дня → следующий (aiMinComp). Один шаг в сутки.
func TestRelaxIdleTriggersLadder(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	idleDays(t, p, 3)
	if p.tbl.Relax == nil || len(p.tbl.Relax.Steps) != 1 {
		t.Fatalf("после 3 дней простоя ожидается 1 шаг, есть %+v", p.tbl.Relax)
	}
	s := p.tbl.Relax.Steps[0]
	if s.Param != "minScore" || s.Delta != 0.05 {
		t.Fatalf("первый шаг = %s %.2f, ожидали minScore 0.05", s.Param, s.Delta)
	}
	if p.tbl.Relax.IdleDays != 0 {
		t.Fatalf("серия простоя должна обнулиться после шага, есть %d", p.tbl.Relax.IdleDays)
	}
	idleDays(t, p, 3)
	if len(p.tbl.Relax.Steps) != 2 || p.tbl.Relax.Steps[1].Param != "aiMinComp" {
		t.Fatalf("после ещё 3 дней ожидается шаг aiMinComp, есть %+v", p.tbl.Relax.Steps)
	}
}

// TestRelaxObserveModeNoChange — в observe контур только пишет намерение в
// журнал, пороги не меняются.
func TestRelaxObserveModeNoChange(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	idleDays(t, p, 5)
	if p.tbl.Relax == nil || len(p.tbl.Relax.Steps) != 0 {
		t.Fatalf("observe не должен ослаблять, шаги: %+v", p.tbl.Relax)
	}
	if !strings.Contains(p.tbl.Relax.Note, "observe") {
		t.Fatalf("note должен сообщать о намерении, есть %q", p.tbl.Relax.Note)
	}
}

// TestRelaxEmptyMarketResets — мало кандидатов («рынок пуст») серию не растит
// и не засчитывает как простой.
func TestRelaxEmptyMarketResets(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.ObserveIdle(relaxNow.AddDate(0, 0, 1), 0, 300)
	p.ObserveIdle(relaxNow.AddDate(0, 0, 2), 0, 300)
	// День с почти нулевой лентой кандидатов — гейт не виноват.
	p.ObserveIdle(relaxNow.AddDate(0, 0, 3), 0, 3)
	if p.tbl.Relax.IdleDays != 0 {
		t.Fatalf("«рынок пуст» должен сбрасывать серию, есть %d", p.tbl.Relax.IdleDays)
	}
}

// TestRelaxEntriesReset — входы есть: серия простоя обнуляется.
func TestRelaxEntriesReset(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.ObserveIdle(relaxNow.AddDate(0, 0, 1), 0, 300)
	p.ObserveIdle(relaxNow.AddDate(0, 0, 2), 0, 300)
	p.ObserveIdle(relaxNow.AddDate(0, 0, 3), 2, 300)
	if p.tbl.Relax.IdleDays != 0 {
		t.Fatalf("входы есть — серия должна обнулиться, есть %d", p.tbl.Relax.IdleDays)
	}
}

// TestRelaxApplyThresholds — ослабление вычитается из Thresholds; пол min-score
// не пробивается (база 0.65 − кап 0.30 = 0.35 → клампится к полу 0.40).
func TestRelaxApplyThresholds(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.SetBases(Bases{MinScore: 0.65, RVOLMin: 0.7})
	// Ручные шаги: 6 × minScore по 0.05 — кап 0.30 и пол 0.40 (0.65−0.25).
	steps := make([]RelaxStep, 6)
	for i := range steps {
		steps[i] = RelaxStep{Param: "minScore", Delta: 0.05, ExpiresDay: "2099-01-01"}
	}
	p.tbl.Relax = &RelaxState{Steps: steps}
	th := p.activeLocked(EntryCtx{})
	if th.MinScoreAdd != -0.25 {
		t.Fatalf("MinScoreAdd = %.2f, ожидали −0.25 (пол 0.40 от базы 0.65)", th.MinScoreAdd)
	}
	// Без базы (bases.MinScore=0) действует кап 0.30.
	p.bases = Bases{}
	th = p.activeLocked(EntryCtx{})
	if th.MinScoreAdd != -0.30 {
		t.Fatalf("MinScoreAdd без базы = %.2f, ожидали −0.30 (кап)", th.MinScoreAdd)
	}
	// Шаги других параметров вычитаются и клампятся капами.
	p.tbl.Relax = &RelaxState{Steps: []RelaxStep{
		{Param: "rvol", Delta: 0.30, ExpiresDay: "2099-01-01"},
		{Param: "aiMinRvol", Delta: 0.30, ExpiresDay: "2099-01-01"},
		{Param: "aiMinComp", Delta: 0.10, ExpiresDay: "2099-01-01"},
		{Param: "compositeGate", Delta: 0.10, ExpiresDay: "2099-01-01"},
		{Param: "rvol", Delta: 0.10, ExpiresDay: "2099-01-01"}, // сверх капа
	}}
	th = p.activeLocked(EntryCtx{})
	if th.RVOLAdd != -0.30 || th.AIMinRvolAdd != -0.30 || th.AIMinCompAdd != -0.10 || th.CompositeGateSub != -0.10 {
		t.Fatalf("капы ослабления нарушены: rvol %.2f aiMinRvol %.2f aiMinComp %.2f compGate %.2f",
			th.RVOLAdd, th.AIMinRvolAdd, th.AIMinCompAdd, th.CompositeGateSub)
	}
}

// TestRelaxTTL — шаги старше TTL снимаются.
func TestRelaxTTL(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Relax = &RelaxState{Steps: []RelaxStep{
		{Param: "minScore", Delta: 0.05, ExpiresDay: "2026-10-22"}, // истёк к 25.10
		{Param: "rvol", Delta: 0.10, ExpiresDay: "2099-01-01"},
	}}
	p.ObserveIdle(relaxNow.AddDate(0, 0, 5), 3, 300) // 25.10, входы есть
	if len(p.tbl.Relax.Steps) != 1 || p.tbl.Relax.Steps[0].Param != "rvol" {
		t.Fatalf("протухший шаг должен сняться, есть %+v", p.tbl.Relax.Steps)
	}
}

// TestRelaxAntiOscillation — 3 убытка подряд при активном ослаблении снимают
// все шаги и ставят cooldown; ObserveIdle в cooldown шагов не делает.
func TestRelaxAntiOscillation(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	idleDays(t, p, 3)
	if len(p.tbl.Relax.Steps) != 1 {
		t.Fatalf("ожидается 1 шаг, есть %d", len(p.tbl.Relax.Steps))
	}
	// Серия убытков на ослабленных порогах.
	for i := 0; i < 3; i++ {
		p.relaxFeedbackLocked(false, relaxNow.AddDate(0, 0, 4))
	}
	if len(p.tbl.Relax.Steps) != 0 || p.tbl.Relax.Cooldown == "" {
		t.Fatalf("анти-качели должны снять шаги и поставить cooldown: %+v", p.tbl.Relax)
	}
	// Cooldown: серия простоя растёт, но шагов нет.
	idleDays(t, p, 3)
	if len(p.tbl.Relax.Steps) != 0 {
		t.Fatalf("в cooldown шагов быть не должно, есть %d", len(p.tbl.Relax.Steps))
	}
	// Победа сбрасывает серию убытков до отката.
	p.tbl.Relax.Cooldown = ""
	p.tbl.Relax.IdleDays = 0
	p.ObserveIdle(relaxNow.AddDate(0, 0, 10), 0, 300)
	p.ObserveIdle(relaxNow.AddDate(0, 0, 11), 0, 300)
	p.ObserveIdle(relaxNow.AddDate(0, 0, 12), 0, 300)
	if len(p.tbl.Relax.Steps) != 1 {
		t.Fatalf("после cooldown шаг снова делается, есть %d", len(p.tbl.Relax.Steps))
	}
	p.relaxFeedbackLocked(false, relaxNow.AddDate(0, 0, 13))
	p.relaxFeedbackLocked(true, relaxNow.AddDate(0, 0, 13)) // победа — серия сброшена
	p.relaxFeedbackLocked(false, relaxNow.AddDate(0, 0, 13))
	p.relaxFeedbackLocked(false, relaxNow.AddDate(0, 0, 13))
	if len(p.tbl.Relax.Steps) != 1 {
		t.Fatalf("победа в середине серии должна предотвращать откат, шаги: %d", len(p.tbl.Relax.Steps))
	}
}

// TestRelaxPersistRoundtrip — состояние контура переживает сохранение/загрузку.
func TestRelaxPersistRoundtrip(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	idleDays(t, p, 3)
	if len(p.tbl.Relax.Steps) != 1 {
		t.Fatalf("ожидается шаг, есть %d", len(p.tbl.Relax.Steps))
	}
	p.saveLocked()
	p2, err := NewLiveProvider(filepath.Dir(filepath.Dir(p.tblPath)), ModeApply, false)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	defer p2.Close()
	if p2.tbl.Relax == nil || len(p2.tbl.Relax.Steps) != 1 || p2.tbl.Relax.Steps[0].Param != "minScore" {
		t.Fatalf("состояние контура не пережило рестарт: %+v", p2.tbl.Relax)
	}
}

// TestRelaxBanLiftLastResort — пороги у полов + день ПОЛНОСТЬЮ забанен
// запретами ячеек/осей (T285, 27.10.2026: «ликв ×4» + «режим боковик»
// покрывали 100% кандидатов) → последняя ступень лестницы снимает ОДИН
// запрет за шаг: сначала группу с достаточной выборкой и лучшим WR,
// оси «тикер X» не трогаются.
func TestRelaxBanLiftLastResort(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	// Бан рынка: ось режима с нормальной статистикой (снимется первой),
	// ось ликва с худшим WR (снимется второй), бумажный запрет (не трогаем).
	p.tbl.Axes["режим боковик"] = &CellState{Forbidden: true, N: 32, Wins: 17, PnL: -4754}
	p.tbl.Axes["ликв мёртвая <30k"] = &CellState{Forbidden: true, N: 7, Wins: 2, PnL: -5499}
	p.tbl.Axes["тикер PHOR"] = &CellState{Forbidden: true, N: 5, Wins: 0, PnL: -700}
	// Заполняем лестницу порогов до дна (все капы исчерпаны) — напрямую,
	// чтобы не задеть ступень снятия банов.
	p.tbl.Relax = &RelaxState{}
	for _, l := range relaxLadder() {
		for i := 0; i < int(math.Round(l.cap/l.step)); i++ {
			p.tbl.Relax.Steps = append(p.tbl.Relax.Steps, RelaxStep{Param: l.param, Delta: l.step})
		}
	}
	if nSteps := len(p.tbl.Relax.Steps); nSteps == 0 {
		t.Fatal("лестница порогов не наполнилась — сценарий теста сломан")
	}
	// Ещё серия простоя: порогов больше нет → должен сняться запрет «режим боковик»
	// (лучший WR при достаточной выборке).
	if made, desc := p.relaxStepLocked("2026-10-21", relaxNow.AddDate(0, 0, 1)); !made {
		t.Fatalf("последняя ступень должна снять запрет: %s", desc)
	}
	if p.tbl.Axes["режим боковик"].Forbidden {
		t.Fatal("ось с лучшим WR должна быть разбанена первой")
	}
	if p.tbl.Axes["тикер PHOR"].Forbidden != true || p.tbl.Axes["ликв мёртвая <30k"].Forbidden != true {
		t.Fatal("бумажный запрет и ось с худшим WR должны остаться")
	}
	// Следующий шаг — следующая ось по WR («ликв мёртвая»), тикер PHOR — никогда.
	if made, _ := p.relaxStepLocked("2026-10-22", relaxNow.AddDate(0, 0, 2)); !made {
		t.Fatal("второй шаг простоя должен снять следующий запрет")
	}
	if p.tbl.Axes["ликв мёртвая <30k"].Forbidden {
		t.Fatal("вторая по WR ось должна быть разбанена")
	}
	if !p.tbl.Axes["тикер PHOR"].Forbidden {
		t.Fatal("оси «тикер X» контур простоя не трогает")
	}
	if !strings.Contains(p.tbl.Relax.Note, "снят полный запрет") {
		t.Fatalf("note должен сообщать о снятии запрета, есть %q", p.tbl.Relax.Note)
	}
}
