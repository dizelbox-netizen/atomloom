package tune

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var base = time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)

func newTestProvider(t *testing.T, mode string) *LiveProvider {
	t.Helper()
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, mode, false)
	if err != nil {
		t.Fatalf("NewLiveProvider: %v", err)
	}
	t.Cleanup(func() { p.Close() })
	return p
}

// TestWilsonUCB — математика интервала Уилсона на ручных значениях.
// 0/20 → UCB ≈ 0.16 (нулевое винрейт всё же допускает удачу на малой выборке);
// 20/20 → UCB < 1 (не идеал при малой N).

func TestWilsonUCB(t *testing.T) {
	if u := WilsonUCB(0, 20); u < 0.15 || u > 0.17 {
		t.Fatalf("UCB(0/20) = %.3f, ожидали ~0.16", u)
	}
	if u := WilsonUCB(20, 20); u >= 1.0 {
		t.Fatalf("UCB(20/20) = %.3f — должен быть < 1 при малой N", u)
	}
	if u := WilsonUCB(0, 0); u != 0 {
		t.Fatalf("UCB(0/0) = %.3f, ожидали 0", u)
	}
	// Больше сделок → интервал уже.
	if WilsonUCB(10, 100) >= WilsonUCB(1, 10) {
		t.Fatal("UCB должен сужаться с ростом выборки при том же винрейте")
	}
}

// TestBanditTightenLadder — ужесточение по одному рангу: min-score → rvol →
// обороты → запрет; границы не превышаются; окно наблюдения блокирует ускорение.

// lowEvidence — временно снизить мораторий фазы 5 для проверки механики
// лестницы (production-инвариант дефолта 50 фиксирует TestEvidenceMoratorium).
func lowEvidence(t *testing.T, n int) {
	t.Helper()
	old := EvidenceMinTrades
	EvidenceMinTrades = n
	t.Cleanup(func() { EvidenceMinTrades = old })
}

func TestBanditTightenHypothesisDoesNotPublish(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.globalN, p.globalWins = 100, 70
	st := &CellState{N: 100, SinceChange: 100}
	p.tbl.Axes["час 10"] = st
	if !p.maybeAct(st, "час 10", base) {
		t.Fatal("expected one research hypothesis")
	}
	first := readPolicyProposal(t, p)
	var delta PolicyDelta
	if err := json.Unmarshal(first.Payload, &delta); err != nil {
		t.Fatal(err)
	}
	if delta.Before.MinScoreSteps != 0 || delta.After.MinScoreSteps != 1 || st.MinScoreSteps != 0 || p.tbl.Version != 0 {
		t.Fatal("hypothesis lost its single planned step or changed execution")
	}
	if p.maybeAct(st, "час 10", base.Add(time.Hour)) {
		t.Fatal("observation window did not suppress repeated proposal")
	}
	if !p.maybeAct(st, "час 10", base.Add(73*time.Hour)) {
		t.Fatal("next research window not observed")
	}
	next := readPolicyProposal(t, p)
	if err := json.Unmarshal(next.Payload, &delta); err != nil {
		t.Fatal(err)
	}
	if delta.After.MinScoreSteps != 1 || st.MinScoreSteps != 0 {
		t.Fatal("unreleased hypothesis was used as a new trading baseline")
	}
}

// TestBanditBoundsAndForbidden — лестница не выходит за границы; запрет —
// последний ранг; запрещённая ячейка блокирует вход в Active.

func TestBanditPlannerBoundsAndForbidden(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	planned := &CellState{}
	for i := 0; i < 100 && !planned.Forbidden; i++ {
		p.tighten(planned)
	}
	if !planned.Forbidden || math.Abs(float64(planned.MinScoreSteps)*StepMinScore-HardMinScoreAdd) > 1e-12 || math.Abs(float64(planned.RVOLSteps)*StepRVOL-HardRVOLAdd) > 1e-12 || math.Abs(turnMult(planned.TurnSteps)-MaxTurnMult) > 1e-12 {
		t.Fatalf("planner bounds: %+v", planned)
	}
	before := *planned
	if _, _, _, ok := p.tighten(planned); ok || planned.MinScoreSteps != before.MinScoreSteps || planned.RVOLSteps != before.RVOLSteps || planned.TurnSteps != before.TurnSteps {
		t.Fatal("planner passed the last rung")
	}
	if len(p.tbl.Axes) != 0 || p.tbl.Version != 0 {
		t.Fatal("planning published an execution policy")
	}
}

// TestBanditTTLRelax — 21 день без нового ужесточения → ослабление на один ранг.

func TestBanditTTLRetainsLegacyRank(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.globalN, p.globalWins = 100, 30
	st := &CellState{MinScoreSteps: 1, N: 100, Wins: 80, SinceChange: 10, LastTighten: base.Format(time.RFC3339)}
	p.tbl.Axes["час 21"] = st
	p.maybeAct(st, "час 21", base.Add(22*24*time.Hour))
	if st.MinScoreSteps != 1 || p.tbl.Version != 0 {
		t.Fatal("TTL changed a legacy policy")
	}
	proposal := readPolicyProposal(t, p)
	if proposal.Source != "bandit-ttl" {
		t.Fatal("TTL proposal missing")
	}
}

// TestObserveModeProposesOnly — в observe изменения только ПРЕДЛАГАЮТСЯ:
// ступени не меняются, Active возвращает нули, в журнале status "proposed".

func TestObserveModeProposesOnly(t *testing.T) {
	lowEvidence(t, MinCellN)
	p := newTestProvider(t, ModeObserve)
	ctx := EntryCtx{Hour: 10, Regime: "боковик", Turnover: 20000, Vol: 0.8}
	bench := EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}
	for i := 0; i < 20; i++ {
		observeSourceFixture(t, p, bench, 100, base)
	}
	for i := 0; i < MinCellN; i++ {
		observeSourceFixture(t, p, ctx, -100, base)
	}
	st := p.tbl.Axes["час 10"]
	if st.MinScoreSteps != 0 {
		t.Fatalf("observe не должен менять ступени, got %+v", st)
	}
	if th := p.Active(ctx); th.MinScoreAdd != 0 || th.Forbidden {
		t.Fatalf("observe не должен менять активные пороги, got %+v", th)
	}
	if v := p.Version(); v != "t0" {
		t.Fatalf("observe должен сохранять идентичность профиля t0, got %q", v)
	}
	// В журнале есть предложение.
	p.Close()
	data, err := os.ReadFile(filepath.Join(p.tblPath, "..", "param_journal.jsonl"))
	if err != nil {
		t.Fatalf("журнал не найден: %v", err)
	}
	// One observation may propose only one context: the full cell is first.
	// Insufficient-evidence messages must not delay it after reaching MinCellN.
	key := ctxKeys(ctx)[0]
	found := false
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var entry JournalEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		if entry.Cell == key && entry.Status == "proposed" && entry.Param == "min-score-add" {
			found = true
		}
		if entry.Cell == "час 10" && entry.Param == "min-score-add" {
			t.Fatal("one outcome produced a second tightening hypothesis")
		}
	}
	if !found {
		t.Fatalf("в журнале нет предложения для %s:\n%s", key, data)
	}
}

// TestOffModeIgnoresPersistedTightening — «off» выключает и ЖИВЫЕ пороги, а не
// только новые изменения (maybeAct): сохранённые запреты/ужесточения из прошлого
// apply-прогона не должны резать входы после переключения в off. Регрессия
// свинг-профиля 29.10.2026: --auto-tune=off задан, но «ячейка контекста
// запрещена самонастройкой» всё равно блокировала все входы.
func TestOffModeIgnoresPersistedTightening(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.mu.Lock()
	p.tbl.Global = &CellState{Forbidden: true, MinScoreSteps: 2, RVOLSteps: 1}
	p.mu.Unlock()
	ctx := EntryCtx{Hour: 10, Regime: "тренд", Turnover: 500000, Vol: 1.0}
	if th := p.Active(ctx); !th.Forbidden || th.MinScoreAdd == 0 {
		t.Fatalf("в apply сохранённый запрет/ужесточение должны действовать, got %+v", th)
	}
	if err := p.SetMode(ModeOff); err != nil {
		t.Fatal(err)
	}
	if th := p.Active(ctx); th.Forbidden || th.MinScoreAdd != 0 || th.RVOLAdd != 0 || th.TurnMult != 0 {
		t.Fatalf("в off запрет/пороги не должны действовать, got %+v", th)
	}
}

// TestJournalAndPersistence — apply пишет applied-записи и таблица
// восстанавливается после перезапуска (ступени сохраняются).

func TestJournalAndPersistence(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	p.tbl.Axes["час 13"] = &CellState{MinScoreSteps: 1, N: 100}
	p.globalN, p.globalWins = 100, 70
	p.maybeAct(p.tbl.Axes["час 13"], "час 13", base)
	proposal := readPolicyProposal(t, p)
	p.Close()
	r, err := NewLiveProvider(dir, ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.tbl.Axes["час 13"].MinScoreSteps != 1 || r.tbl.PolicyReview == nil || r.tbl.PolicyReview.ID != proposal.ID {
		t.Fatal("restart lost fixed restriction or proposal identity")
	}
	data, err := os.ReadFile(filepath.Join(dir, "tune", "param_journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "proposed") {
		t.Fatal("proposal decision missing from journal")
	}
}

// TestSeedFromBootstrap — правила артефакта этапа 3 засеваются как начальные
// ступени (идемпотентно, вверх).

func TestSeedFromBootstrap(t *testing.T) {
	dir := t.TempDir()
	// Артефакт bootstrap с одним правилом оси.
	bt := &Table{
		Cells: map[string]CellPolicy{},
		Axes: map[string]CellPolicy{
			"час 10": {Forbidden: true, N: 200, Wins: 40},
		},
	}
	if err := bt.SaveJSON(filepath.Join(dir, "tune", "tune-config.json")); err != nil {
		t.Fatal(err)
	}
	p, err := NewLiveProvider(dir, ModeObserve, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if len(p.tbl.Axes) != 0 || p.Active(EntryCtx{Hour: 10}).Forbidden {
		t.Fatal("bootstrap cannot silently seed active trading rules")
	}
	p.Close()
	data, err := os.ReadFile(filepath.Join(dir, "tune", "param_journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "review_required") {
		t.Fatalf("bootstrap review must be journaled at startup: %s", data)
	}

}

// TestGateLadderTightenRelax — расширенная лестница гейтов: базовая тройка идёт
// первой, затем ступени гейтов (--tune-gates), запрет ячейки — последним;
// ослабление — в обратном порядке, добавки копятся в Thresholds ячейки.
func TestGateLadderTightenRelax(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetGateLadder([]string{"composite-gate", "conflict", "entries-day"})
	st := &CellState{}
	// Базовая тройка: 6 (min-score) + 5 (rvol) + 4 (обороты: 1.5→2.25→3.375→4.0) = 15.
	for i := 0; i < 15; i++ {
		if _, _, _, ok := p.tighten(st); !ok {
			t.Fatalf("базовая лестница кончилась раньше на шаге %d", i)
		}
	}
	if st.MinScoreSteps != 6 || st.RVOLSteps != 5 || st.TurnSteps != 4 {
		t.Fatalf("базовая тройка не исчерпана: %+v", st)
	}
	// Три ступени гейтов: composite-gate +0.05, conflict +0.05 (порог вниз), entries-day −5.
	for i := 0; i < 3; i++ {
		if _, _, _, ok := p.tighten(st); !ok {
			t.Fatalf("гейт-ступень %d не применилась", i)
		}
	}
	if st.ExtraSteps != 3 || st.Gates.CompositeGateSub != 0.05 || st.Gates.ConflictSub != 0.05 || st.Gates.EntriesDaySub != 5 {
		t.Fatalf("добавки гейтов неверны: %+v", st.Gates)
	}
	// Дальше — «жёсткие» ступени порогов (T285, 27.10.2026): +2 min-score и
	// +1 rvol сверх мягкого капа, и только потом запрет ячейки (дно лестницы).
	if param, _, _, ok := p.tighten(st); !ok || param != "min-score-add (жёсткая)" {
		t.Fatalf("после гейтов должна идти жёсткая ступень min-score, got %q ok=%v", param, ok)
	}
	if param, _, _, ok := p.tighten(st); !ok || param != "min-score-add (жёсткая)" {
		t.Fatalf("вторая жёсткая ступень min-score не применилась, got %q ok=%v", param, ok)
	}
	if st.MinScoreSteps != 8 {
		t.Fatalf("жёсткий мин-скор должен быть 8 ступеней (0.40), got %d", st.MinScoreSteps)
	}
	if param, _, _, ok := p.tighten(st); !ok || param != "rvol-add (жёсткая)" {
		t.Fatalf("после жёсткого min-score должна идти жёсткая ступень rvol, got %q ok=%v", param, ok)
	}
	if st.RVOLSteps != 6 {
		t.Fatalf("жёсткий rvol должен быть 6 ступеней (0.60), got %d", st.RVOLSteps)
	}
	if param, _, _, ok := p.tighten(st); !ok || param != "запрет входа" {
		t.Fatalf("после жёстких ступеней должен идти запрет ячейки, got %q ok=%v", param, ok)
	}
	// Ослабление в обратном порядке: запрет → жёсткий rvol → жёсткий min-score
	// (×2) → entries-day → conflict → composite-gate.
	if _, _, _, ok := p.relax(st); !ok {
		t.Fatal("снятие запрета не сработало")
	}
	if st.Forbidden {
		t.Fatal("запрет должен сняться первым")
	}
	for i := 0; i < 3; i++ {
		if _, _, _, ok := p.relax(st); !ok {
			t.Fatalf("ослабление жёсткой ступени %d не сработало", i)
		}
	}
	if st.MinScoreSteps != 6 || st.RVOLSteps != 5 {
		t.Fatalf("жёсткие ступени не разматываются: %+v", st)
	}
	for i := 0; i < 3; i++ {
		if _, _, _, ok := p.relax(st); !ok {
			t.Fatalf("ослабление гейта %d не сработало", i)
		}
	}
	if st.ExtraSteps != 0 || st.Gates.CompositeGateSub != 0 || st.Gates.ConflictSub != 0 || st.Gates.EntriesDaySub != 0 {
		t.Fatalf("ослабление не вернуло нули: %+v", st.Gates)
	}
}

// TestGateLadderActiveThresholds — активные пороги ячейки несут накопленные
// добавки гейтов (Active суммирует глобальную линию и первую ячейку иерархии).
func TestGateLadderActiveThresholds(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetGateLadder([]string{"composite-gate", "breadth"})
	st := &CellState{ExtraSteps: 2}
	st.Gates.CompositeGateSub = 0.05
	st.Gates.BreadthAdd = 0.05
	cell := Cell{Hour: 10, Regime: "боковик", Liquidity: LiquidityCluster(100000), Vol: VolCluster(1)}
	key := cell.String()
	p.tbl.Cells[key] = st
	th := p.Active(EntryCtx{Hour: 10, Regime: "боковик", Turnover: 100000, Vol: 1})
	if th.CompositeGateSub != 0.05 || th.BreadthAdd != 0.05 {
		t.Fatalf("Active не отдал добавки гейтов: %+v", th)
	}
	if describeGates(&th) == "" {
		t.Fatal("describeGates должен описывать активные добавки")
	}
}

// TestProviderApplyGridCells — применение правил грида: оси «тикер X» и «NNч режим»
// получают ступени min-score только как ужесточение; повторное применение идемпотентно.
func TestProviderApplyGridCells(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	base := Bases{MinScore: 0.65}
	rules := []GridCellRule{
		{Key: "SBER 12ч боковик", Ticker: "SBER", Hour: 12, Regime: "боковик", BestTh: 0.95, KeptN: 4},
		{Key: "ALRS 12ч тренд", Ticker: "ALRS", Hour: 12, Regime: "тренд", BestTh: 0.9, KeptN: 3},
		{Key: "GAZP 15ч тренд", Ticker: "GAZP", Hour: 15, Regime: "тренд", BestTh: 0.6, KeptN: 5}, // слабее базы — не применяется
	}
	n := planGridCells(p.tbl, rules, base)
	if n == 0 {
		t.Fatal("правила должны примениться")
	}
	tbl := p.SnapshotTable()
	if st := tbl.Axes["тикер SBER"]; st == nil || st.MinScoreSteps == 0 {
		t.Fatalf("ось тикера не записана: %+v", tbl.Axes)
	}
	// ALRS 0.9 при базе 0.65 → ceil((0.9-0.65)/0.05)=5 ступеней... среднее тикера:
	// по одному правилу на тикер → SBER ceil((0.95-0.65)/0.05)=6 (кап 6).
	if st := tbl.Axes["тикер SBER"]; st.MinScoreSteps != 6 {
		t.Fatalf("SBER: ступени %d, ожидалось 6", st.MinScoreSteps)
	}
	// Повтор — без изменений.
	if n2 := planGridCells(p.tbl, rules, base); n2 != 0 {
		t.Fatalf("повторное применение должно быть идемпотентным, изменилось %d", n2)
	}
	// Активные пороги тикера SBER несут добавку +0.30.
	th := p.Active(EntryCtx{Hour: 12, Regime: "боковик", Ticker: "SBER", Turnover: 1e6, Vol: 1})
	if th.MinScoreAdd < 0.29 {
		t.Fatalf("Active должен нести добавку тикера, получили %+.2f", th.MinScoreAdd)
	}
}

// TestEvidenceMoratorium — production-инвариант фазы 5: правило НЕ принимается
// на выборке меньше 50 сделок (дефолт), в журнале — «недостаточно данных».
func TestEvidenceMoratorium(t *testing.T) {
	if EvidenceMinTrades != 50 {
		t.Fatalf("дефолт моратория должен быть 50, got %d", EvidenceMinTrades)
	}
	p := newTestProvider(t, ModeApply)
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 20000, Vol: 0.8}
	// Бенчмарк-группа (половина в плюс), чтобы UCB убыточной ячейки был ниже.
	for i := 0; i < 30; i++ {
		observeSourceFixture(t, p, EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}, 100, base)
	}
	// 30 убыточных сделок — раньше порога сработало бы ужесточение, теперь нет.
	for i := 0; i < 30; i++ {
		observeSourceFixture(t, p, ctx, -100, base)
	}
	if st := p.tbl.Cells["час 13|боковик|ликв 2|вол 2"]; st != nil && st.MinScoreSteps != 0 {
		t.Fatalf("мораторий нарушен: правило принято на %d сделках: %+v", st.N, st)
	}
	for _, k := range []string{"час 13"} {
		if st := p.tbl.Axes[k]; st != nil && st.MinScoreSteps != 0 {
			t.Fatalf("мораторий нарушен (ось %s): правило принято на <50 сделках: %+v", k, st)
		}
	}
	// На ≥50 сделках с устойчиво плохим исходом правило принимается.
	for i := 0; i < 25; i++ {
		observeSourceFixture(t, p, ctx, -100, base)
	}
	before := p.tbl.Version
	observeSourceFixture(t, p, ctx, -100, base.Add(13*time.Hour))
	if p.tbl.Version != before {
		t.Fatal("evidence threshold cannot publish execution policy")
	}
	if p.tbl.PolicyReview == nil || p.tbl.PolicyReview.Source != "bandit-tighten" {
		t.Fatal("evidence threshold did not produce a research candidate")
	}
}
