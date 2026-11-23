package tune

// Файл relax_test.go — тесты контура ослабления простоя (IdleRelax,
// 24.10.2026): триггер серии простоя, лестница с полами/капами, режим observe
// (только журнал), TTL, анти-качели (откат по убыткам + cooldown), применение
// к Thresholds с клампами.

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

var relaxNow = time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

// idle — три дня простоя (0 входов, достаточно пороговых отклонений).
func idleDays(t *testing.T, p *LiveProvider, n int) {
	t.Helper()
	start := relaxNow
	if p.tbl.Relax != nil && p.tbl.Relax.LastDay != "" {
		if d, err := time.ParseInLocation("2006-01-02", p.tbl.Relax.LastDay, moscow); err == nil && d.After(start) {
			start = d
		}
	}
	for i := 1; i <= n; i++ {
		p.ObserveIdle(start.AddDate(0, 0, i), 0, 300)
	}
}

// TestRelaxIdleTriggersLadder — 3 дня простоя → первый шаг лестницы (minScore
// −0.05); ещё 3 дня → следующий (aiMinComp). Один шаг в сутки.
func TestRelaxIdleTriggersLadder(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	idleDays(t, p, 3)
	if p.tbl.Relax == nil || len(p.tbl.Relax.ProposedSteps) != 1 {
		t.Fatalf("после 3 дней простоя ожидается 1 шаг, есть %+v", p.tbl.Relax)
	}
	s := p.tbl.Relax.ProposedSteps[0]
	if s.Param != "minScore" || s.Delta != 0.05 {
		t.Fatalf("первый шаг = %s %.2f, ожидали minScore 0.05", s.Param, s.Delta)
	}
	if p.tbl.Relax.IdleDays != 0 {
		t.Fatalf("серия простоя должна обнулиться после шага, есть %d", p.tbl.Relax.IdleDays)
	}
	idleDays(t, p, 3)
	if len(p.tbl.Relax.ProposedSteps) != 2 || p.tbl.Relax.ProposedSteps[1].Param != "aiMinComp" {
		t.Fatalf("после ещё 3 дней ожидается шаг aiMinComp, есть %+v", p.tbl.Relax.ProposedSteps)
	}
}

// TestRelaxObserveModeNoChange — в observe контур только пишет намерение в
// журнал, пороги не меняются.
func TestRelaxObserveModeNoChange(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	idleDays(t, p, 5)
	if p.tbl.Relax == nil || len(p.tbl.Relax.ProposedSteps) != 1 || p.RelaxCount() != 0 || p.tbl.Version != 0 {
		t.Fatalf("observe must research without changing execution: %+v", p.tbl.Relax)
	}
	if p.tbl.PolicyReview == nil || p.tbl.PolicyReview.Source != "idle-relax" {
		t.Fatal("observe proposal not durably retained")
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
	p.tbl.Relax = &RelaxState{ProposedSteps: steps}
	th := p.activeLocked(EntryCtx{})
	if th.MinScoreAdd != 0 {
		t.Fatalf("MinScoreAdd = %.2f, ожидали −0.25 (пол 0.40 от базы 0.65)", th.MinScoreAdd)
	}
	// Без базы (bases.MinScore=0) действует кап 0.30.
	p.bases = Bases{}
	th = p.activeLocked(EntryCtx{})
	if th.MinScoreAdd != 0 {
		t.Fatalf("MinScoreAdd без базы = %.2f, ожидали −0.30 (кап)", th.MinScoreAdd)
	}
	// Шаги других параметров вычитаются и клампятся капами.
	p.tbl.Relax = &RelaxState{ProposedSteps: []RelaxStep{
		{Param: "rvol", Delta: 0.30, ExpiresDay: "2099-01-01"},
		{Param: "aiMinRvol", Delta: 0.30, ExpiresDay: "2099-01-01"},
		{Param: "aiMinComp", Delta: 0.10, ExpiresDay: "2099-01-01"},
		{Param: "compositeGate", Delta: 0.10, ExpiresDay: "2099-01-01"},
		{Param: "rvol", Delta: 0.10, ExpiresDay: "2099-01-01"}, // сверх капа
	}}
	th = p.activeLocked(EntryCtx{})
	if th.RVOLAdd != 0 || th.AIMinRvolAdd != 0 || th.AIMinCompAdd != 0 || th.CompositeGateSub != 0 {
		t.Fatalf("капы ослабления нарушены: rvol %.2f aiMinRvol %.2f aiMinComp %.2f compGate %.2f",
			th.RVOLAdd, th.AIMinRvolAdd, th.AIMinCompAdd, th.CompositeGateSub)
	}
}

// TestRelaxTTL — шаги старше TTL снимаются.
func TestRelaxTTL(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Relax = &RelaxState{ProposedSteps: []RelaxStep{
		{Param: "minScore", Delta: 0.05, ExpiresDay: "2026-10-22"}, // истёк к 25.10
		{Param: "rvol", Delta: 0.10, ExpiresDay: "2099-01-01"},
	}}
	p.ObserveIdle(relaxNow.AddDate(0, 0, 5), 3, 300) // 25.10, входы есть
	if len(p.tbl.Relax.ProposedSteps) != 1 || p.tbl.Relax.ProposedSteps[0].Param != "rvol" {
		t.Fatalf("протухший шаг должен сняться, есть %+v", p.tbl.Relax.ProposedSteps)
	}
}

// TestRelaxAntiOscillation — 3 убытка подряд при активном ослаблении снимают
// все шаги и ставят cooldown; ObserveIdle в cooldown шагов не делает.
func TestRelaxUntradedProposalsDoNotLearnCurrentPolicyOutcomes(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	idleDays(t, p, 3)
	if len(p.tbl.Relax.ProposedSteps) != 1 {
		t.Fatal("missing proposal")
	}
	for i := 0; i < 3; i++ {
		observeSourceFixture(t, p, EntryCtx{Hour: 12, RVOL: 1.2}, -100, relaxNow.AddDate(0, 0, 4))
	}
	if len(p.tbl.Relax.ProposedSteps) != 1 || p.tbl.Relax.LossStreak != 0 || p.tbl.Version != 0 || p.RelaxCount() != 0 {
		t.Fatal("untraded proposal was treated as traded policy")
	}
}

// TestRelaxPersistRoundtrip — состояние контура переживает сохранение/загрузку.
func TestRelaxPersistRoundtrip(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	idleDays(t, p, 3)
	if len(p.tbl.Relax.ProposedSteps) != 1 {
		t.Fatalf("ожидается шаг, есть %d", len(p.tbl.Relax.ProposedSteps))
	}
	p.saveLocked()
	p2, err := NewLiveProvider(filepath.Dir(filepath.Dir(p.tblPath)), ModeApply, false)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	defer p2.Close()
	if p2.tbl.Relax == nil || len(p2.tbl.Relax.ProposedSteps) != 1 || p2.tbl.Relax.ProposedSteps[0].Param != "minScore" {
		t.Fatalf("состояние контура не пережило рестарт: %+v", p2.tbl.Relax)
	}
}

// TestRelaxBanLiftLastResort — пороги у полов + день ПОЛНОСТЬЮ забанен
// запретами ячеек/осей (T285, 27.10.2026: «ликв ×4» + «режим боковик»
// покрывали 100% кандидатов) → последняя ступень лестницы снимает ОДИН
// запрет за шаг: сначала группу с достаточной выборкой и лучшим WR,
// оси «тикер X» не трогаются.
func TestRelaxBanReviewLastResortPreservesBans(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Axes["режим боковик"] = &CellState{Forbidden: true, N: 32, Wins: 17, PnL: -4754}
	p.tbl.Axes["тикер PHOR"] = &CellState{Forbidden: true, N: 5, Wins: 0, PnL: -700}
	p.tbl.Relax = &RelaxState{}
	for _, l := range relaxLadder() {
		for i := 0; i < int(math.Round(l.cap/l.step)); i++ {
			p.tbl.Relax.ProposedSteps = append(p.tbl.Relax.ProposedSteps, RelaxStep{Param: l.param, Delta: l.step})
		}
	}
	if made, desc := p.relaxStepLocked("2026-10-21", relaxNow.AddDate(0, 0, 1)); !made {
		t.Fatalf("research ban review missing: %s", desc)
	}
	if !p.tbl.Axes["режим боковик"].Forbidden || !p.tbl.Axes["тикер PHOR"].Forbidden || p.tbl.Version != 0 {
		t.Fatal("proposal removed execution bans")
	}
}
