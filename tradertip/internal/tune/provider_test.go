package tune

import (
	"encoding/json"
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

func TestBanditTightenLadder(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	// Контекст варьируется по ликв/воле/режиму: точная ячейка не набирает N=20
	// (иначе ранг уйдёт ей, а не часовой оси), час 13 — постоянен.
	variedCtx := func(i int) EntryCtx {
		return EntryCtx{Hour: 10, Regime: "боковик", Turnover: float64(20000 + (i%3)*300000), Vol: 0.8 + 0.4*float64(i%2)}
	}
	ctx := EntryCtx{Hour: 10, Regime: "боковик", Turnover: 20000, Vol: 0.8} // для Active()
	// 20 убыточных сделок ячейки; глобально тоже 20 убыточных — UCB ячейки (низкий)
	// должен быть ниже бенчмарка 0%? Бенчмарк 0%: UCB(0,20)>0 → НЕ ниже.
	// Проверяем правило честно: бенчмарок 50% (глобально половина в плюс),
	// ячейка 0% → UCB 0.16 < 0.5 → ужесточение.
	for i := 0; i < 10; i++ {
		p.Observe(EntryCtx{Hour: 15, Regime: "тренд", Turnover: 900000, Vol: 1.0}, Outcome{TradeID: "g", PnL: 100, Win: true}, base)
		p.Observe(EntryCtx{Hour: 15, Regime: "тренд", Turnover: 900000, Vol: 1.0}, Outcome{TradeID: "g", PnL: -50, Win: false}, base)
	}
	p.Observe(ctx, Outcome{TradeID: "b1", PnL: -100, Win: false}, base)
	st := p.tbl.Axes["час 10"]
	if st == nil || st.MinScoreSteps != 0 {
		t.Fatalf("до N=MinCellN ячейка не должна трогаться: %+v", st)
	}
	// Доводим до порога (контекст варьируем — ячейки разрежаются).
	for i := 0; i < 19; i++ {
		p.Observe(variedCtx(i), Outcome{TradeID: "b", PnL: -100, Win: false}, base)
	}
	st = p.tbl.Axes["час 10"]
	if st == nil || st.MinScoreSteps != 1 {
		t.Fatalf("после 20 убыточных ожидали первый ранг min-score на часовой оси, got %+v", st)
	}
	if th := p.Active(ctx); th.MinScoreAdd != StepMinScore {
		t.Fatalf("Active должен вернуть добавку %.2f, got %+v", StepMinScore, th)
	}
	// Окно наблюдения: 10 сделок сразу — второй ранг рано.
	p.Observe(ctx, Outcome{TradeID: "b", PnL: -100, Win: false}, base.Add(time.Hour))
	if st.MinScoreSteps != 1 {
		t.Fatalf("окно наблюдения нарушено: steps=%d", st.MinScoreSteps)
	}
	// Через 72 часа и 5 сделок — следующий ранг: лестница исчерпывает min-score
	// (по одному рангу за окно наблюдения) и лишь потом переходит к rvol.
	for i := 0; i < 5; i++ {
		p.Observe(ctx, Outcome{TradeID: "b", PnL: -100, Win: false}, base.Add(73*time.Hour))
	}
	st = p.tbl.Axes["час 10"]
	if st.MinScoreSteps != 2 {
		t.Fatalf("после окна ожидали второй ранг min-score, got %+v", st)
	}
}

// TestBanditBoundsAndForbidden — лестница не выходит за границы; запрет —
// последний ранг; запрещённая ячейка блокирует вход в Active.

func TestBanditBoundsAndForbidden(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	ctx := EntryCtx{Hour: 13, Regime: "волатильность", Turnover: 25000, Vol: 0.9}
	bench := EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}
	for i := 0; i < 20; i++ {
		p.Observe(bench, Outcome{TradeID: "g", PnL: 100, Win: true}, base)
	}
	// Прогоняем лестницу до дна: каждый цикл — окно наблюдения (73 часа, 5 сделок).
	step := 0
	for {
		for i := 0; i < MinTradesObs; i++ {
			p.Observe(ctx, Outcome{TradeID: "b", PnL: -100, Win: false}, base.Add(time.Duration(step+1)*73*time.Hour))
		}
		step++
		st := p.tbl.Axes["час 13"]
		if st == nil {
			t.Fatal("состояние ячейки не создано")
		}
		if st.Forbidden {
			break
		}
		if step > 20 {
			t.Fatalf("лестница не дошла до запрета за 20 шагов: %+v", st)
		}
	}
	th := p.Active(ctx)
	if !th.Forbidden {
		t.Fatal("запрещённая ячейка должна блокировать вход")
	}
	if th.MinScoreAdd != MaxMinScoreAdd || th.RVOLAdd != MaxRVOLAdd || th.TurnMult != MaxTurnMult {
		t.Fatalf("к моменту запрета все пороги должны быть на максимуме, got %+v", th)
	}
	// Дно лестницы: дальнейшие плохие сделки не ломают границ.
	n := p.tbl.Version
	for i := 0; i < MinTradesObs; i++ {
		p.Observe(ctx, Outcome{TradeID: "b", PnL: -100, Win: false}, base.Add(time.Duration(step+10)*73*time.Hour))
	}
	if p.tbl.Version != n {
		t.Fatal("на дне лестницы изменений быть не должно")
	}
}

// TestBanditTTLRelax — 21 день без нового ужесточения → ослабление на один ранг.

func TestBanditTTLRelax(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	bench := EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}
	for i := 0; i < 20; i++ {
		p.Observe(bench, Outcome{TradeID: "g", PnL: 100, Win: true}, base)
	}
	// Один ранг ужесточения (контекст варьируем — ранг уходит часовой оси).
	variedCtx := func(i int) EntryCtx {
		return EntryCtx{Hour: 21, Regime: "боковик", Turnover: float64(20000 + (i%3)*300000), Vol: 0.8 + 0.4*float64(i%2)}
	}
	for i := 0; i < MinCellN; i++ {
		p.Observe(variedCtx(i), Outcome{TradeID: "b", PnL: -100, Win: false}, base)
	}
	st := p.tbl.Axes["час 21"]
	if st.MinScoreSteps != 1 {
		t.Fatalf("ожидали 1 ранг, got %+v", st)
	}
	// Ячейка выздоравливает: час спустя — серия прибыльных сделок, WR 60%,
	// UCB не хуже бенчмарка → новых ужесточений нет (но окно наблюдения ещё
	// не прошло — ослабления тоже нет).
	for i := 0; i < 30; i++ {
		p.Observe(variedCtx(100+i), Outcome{TradeID: "b", PnL: 100, Win: true}, base.Add(time.Hour))
	}
	if st.MinScoreSteps != 1 {
		t.Fatalf("в окне наблюдения ранги не меняются, got %+v", st)
	}
	// 22 дня спустя (TTL 21 день без нового ужесточения истёк) — система
	// ОСЛАБЛЯЕТ ранг обратно: рынок сместился, порог больше не подтверждён.
	day22 := base.Add(22 * 24 * time.Hour)
	for i := 0; i < MinTradesObs; i++ {
		p.Observe(variedCtx(200+i), Outcome{TradeID: "b", PnL: 100, Win: true}, day22)
	}
	if st.MinScoreSteps != 0 {
		t.Fatalf("после TTL-ослабления ожидали 0 рангов, got %+v", st)
	}
}

// TestObserveModeProposesOnly — в observe изменения только ПРЕДЛАГАЮТСЯ:
// ступени не меняются, Active возвращает нули, в журнале status "proposed".

func TestObserveModeProposesOnly(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	ctx := EntryCtx{Hour: 10, Regime: "боковик", Turnover: 20000, Vol: 0.8}
	bench := EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}
	for i := 0; i < 20; i++ {
		p.Observe(bench, Outcome{TradeID: "g", PnL: 100, Win: true}, base)
	}
	for i := 0; i < MinCellN; i++ {
		p.Observe(ctx, Outcome{TradeID: "b", PnL: -100, Win: false}, base)
	}
	st := p.tbl.Axes["час 10"]
	if st.MinScoreSteps != 0 {
		t.Fatalf("observe не должен менять ступени, got %+v", st)
	}
	if th := p.Active(ctx); th.MinScoreAdd != 0 || th.Forbidden {
		t.Fatalf("observe не должен менять активные пороги, got %+v", th)
	}
	if v := p.Version(); v != "observe" {
		t.Fatalf("версия в observe должна быть \"observe\", got %q", v)
	}
	// В журнале есть предложение.
	p.Close()
	data, err := os.ReadFile(filepath.Join(p.tblPath, "..", "param_journal.jsonl"))
	if err != nil {
		t.Fatalf("журнал не найден: %v", err)
	}
	if !strings.Contains(string(data), `"proposed"`) || !strings.Contains(string(data), `"час 10"`) {
		t.Fatalf("в журнале нет предложения для час 10:\n%s", data)
	}
}

// TestJournalAndPersistence — apply пишет applied-записи и таблица
// восстанавливается после перезапуска (ступени сохраняются).

func TestJournalAndPersistence(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 20000, Vol: 0.8}
	bench := EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}
	for i := 0; i < 20; i++ {
		p.Observe(bench, Outcome{TradeID: "g", PnL: 100, Win: true}, base)
		p.Observe(ctx, Outcome{TradeID: "b", PnL: -100, Win: false}, base)
	}
	if p.tbl.Version == 0 {
		t.Fatal("версия профиля должна расти с каждым применённым изменением")
	}
	steps := p.tbl.Axes["час 13"].MinScoreSteps
	p.Close()

	// Перезапуск: состояние восстановлено.
	p2, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if got := p2.tbl.Axes["час 13"].MinScoreSteps; got != steps {
		t.Fatalf("после перезапуска ступени потеряны: %d != %d", got, steps)
	}
	data, err := os.ReadFile(filepath.Join(dir, "tune", "param_journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"applied"`) {
		t.Fatalf("в журнале нет applied-записей:\n%s", data)
	}
	var entry JournalEntry
	line := strings.Split(strings.TrimSpace(string(data)), "\n")[0]
	if json.Unmarshal([]byte(line), &entry) != nil || entry.Param == "" || entry.Cell == "" {
		t.Fatalf("запись журнала не разбирается: %q", line)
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
	st := p.tbl.Axes["час 10"]
	if st == nil || !st.Forbidden {
		t.Fatalf("правило bootstrap не засеяно: %+v", st)
	}
	ctx := EntryCtx{Hour: 10, Regime: "боковик", Turnover: 500000, Vol: 1.0}
	if !p.Active(ctx).Forbidden {
		t.Fatal("засеянный запрет должен блокировать вход")
	}
}
