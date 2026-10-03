package tune

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
)

// sustainProvider — провайдер в apply с достаточным хорошим окном для старта.
func sustainProvider(t *testing.T) *LiveProvider {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	p.SetBases(sweepBases)
	t.Cleanup(p.Close)
	return p
}

// TestDegradationFlipsToObserveAndRollsBack — ПРИЁМКА ЭТАПА 6: подсовывается
// убыточный период → система сама спускается в observe, откатывает последний
// применённый пакет корректировок и пишет алерт в журнал.

func TestDegradationFlipsToObserveAndRollsBack(t *testing.T) {
	p := sustainProvider(t)
	day := base
	rec := func(pnl float64) {
		p.Report(day, pnl, 0)
	}

	// Фаза 1: окупающийся период (20 торговых дней, PF > 1).
	for d := 0; d < 20; d++ {
		rec(150)
		rec(-100)
		day = day.Add(24 * time.Hour)
	}
	if st := p.tbl.Sustain; st == nil || !st.Sustainable || st.Status != ModeApply {
		t.Fatalf("оккупированный период должен держать apply: %+v", p.tbl.Sustain)
	}

	// Применяем пакет корректировок (бандит ужесточает ячейку) — он должен
	// попасть в цепочку версий и быть откачен при деградации. Бенчмарк бандита
	// задаём нормальной группой (половина в плюс).
	for i := 0; i < 20; i++ {
		p.Observe(EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}, Outcome{TradeID: "g", PnL: 100, Win: true}, day)
		p.Observe(EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}, Outcome{TradeID: "g", PnL: -100, Win: false}, day)
	}
	before := p.tbl.Version
	snapN := len(p.tbl.Versions)
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 20000, Vol: 0.8}
	for i := 0; i < 20; i++ {
		p.Observe(ctx, Outcome{TradeID: "b", PnL: -100, Win: false}, day)
	}
	if p.tbl.Version <= before || len(p.tbl.Versions) <= snapN {
		t.Fatal("изменение не зафиксировано в цепочке версий")
	}

	// Фаза 2: искусственная деградация — 20 убыточных торговых дней.
	for d := 0; d < 20; d++ {
		rec(-200)
		day = day.Add(24 * time.Hour)
	}
	st := p.tbl.Sustain
	if st == nil || !st.Degraded {
		t.Fatalf("деградация не обнаружена: %+v", st)
	}
	if st.Status != ModeObserve && st.Status != "rollback" {
		t.Fatalf("после деградации режим должен быть observe/rollback, got %q", st.Status)
	}
	if p.mode != ModeObserve {
		t.Fatalf("режим провайдера должен спуститься в observe, got %q", p.mode)
	}
	// Профиль откачен к состоянию до пакета: ступень ячейки снята.
	if p.tbl.Axes["час 13"] != nil && p.tbl.Axes["час 13"].MinScoreSteps != 0 {
		t.Fatalf("последний пакет должен быть откачен, got %+v", p.tbl.Axes["час 13"])
	}
	// Алерт в журнале.
	p.Close()
	data, _ := os.ReadFile(filepath.Join(p.tblPath, "..", "param_journal.jsonl"))
	if !strings.Contains(string(data), "ДЕГРАДАЦИЯ") {
		t.Fatalf("в журнале нет алерта деградации:\n%s", data)
	}
}

// TestRecoveryAfterCooldown — после деградации и кулдауна восстановление метрик
// на новом окне возвращает apply.

func TestRecoveryAfterCooldown(t *testing.T) {
	p := sustainProvider(t)
	day := base
	// Хороший старт.
	for d := 0; d < 20; d++ {
		p.Report(day, 150, 0)
		p.Report(day, -100, 0)
		day = day.Add(24 * time.Hour)
	}
	// Деградация.
	for d := 0; d < 20; d++ {
		p.Report(day, -200, 0)
		day = day.Add(24 * time.Hour)
	}
	if !p.tbl.Sustain.Degraded {
		t.Fatal("ожидали деградацию")
	}
	// Кулдаун ещё не прошёл — даже хорошие сделки не возвращают apply.
	for d := 0; d < 5; d++ {
		p.Report(day, 200, 0)
		day = day.Add(24 * time.Hour)
	}
	if p.mode == ModeApply {
		t.Fatal("в кулдауне возврата в apply быть не должно")
	}
	// Новое окно после кулдауна: 20 торговых дней в плюс.
	for d := 0; d < 20; d++ {
		p.Report(day, 150, 0)
		p.Report(day, -100, 0)
		day = day.Add(24 * time.Hour)
	}
	if p.mode != ModeApply || p.tbl.Sustain.Degraded {
		t.Fatalf("после восстановления ожидали apply, got mode=%q sustain=%+v", p.mode, p.tbl.Sustain)
	}
}

// TestEconomicsRollback — вклад корректировок < 0 два окна подряд → откат.

func TestEconomicsRollback(t *testing.T) {
	p := sustainProvider(t)
	// Архив: 24 дня, сделка/день. Дни 1-4 (последние, попадут в оба окна):
	// убыточные с score 0.95 — их режет профиль; в остальных днях — прибыльные.
	var all []trades.Trade
	for d := 1; d <= 24; d++ {
		at := base.Add(time.Duration(d) * 24 * time.Hour)
		// Прибыльные сделки со score 0.6: проходят базу 0.5, но режутся
		// активным профилем (0.5+0.25=0.75) — «цена ложных срабатываний».
		all = append(all, trades.Trade{ID: "t", Ticker: "SBER", PnL: 100, Score: 0.6,
			EntryRvol: 1.2, EntryTurnover: 500000, Regime: "боковик",
			EntryTime: at.Format(time.RFC3339), ExitTime: at.Add(time.Hour).Format(time.RFC3339)})
	}
	// Активный профиль режет score < 0.75: применяем глобальную линию +0.25.
	// Корректный путь применения — со снапшотом предыдущего состояния в цепочке
	// версий (иначе откатывать нечего).
	p.snapshotLocked("стартовое состояние без корректировок")
	p.tbl.Global = &CellState{MinScoreSteps: 5}
	p.tbl.Version++
	p.dirty = true

	rep := p.CheckEconomics(all, base)
	if len(rep.Windows) != 2 {
		t.Fatalf("ожидали два окна экономики, got %d", len(rep.Windows))
	}
	// Оба окна: блокированы прибыльные/убыточные сделки с score 0.95 < 1.0.
	if rep.Windows[0].BlockedN == 0 || rep.Windows[1].BlockedN == 0 {
		t.Fatalf("профиль должен блокировать сделки в обоих окнах: %+v", rep.Windows)
	}
	if rep.Windows[0].Contribution >= 0 || rep.Windows[1].Contribution >= 0 {
		t.Fatalf("в обоих окнах вклад должен быть отрицательным: %+v", rep.Windows)
	}
	if rep.Action != "rolled-back" {
		t.Fatalf("два отрицательных окна должны откатывать пакет, got %q", rep.Action)
	}
	if p.tbl.Global != nil {
		t.Fatal("после отката глобальная линия должна быть снята")
	}
}

// TestDecayKillSwitch — живой PF < 0.5 × ожидаемого в двух еженедельных сверках
// подряд → kill-switch: сброс обученных порогов к флагам, режим observe.

func TestDecayKillSwitch(t *testing.T) {
	p := sustainProvider(t)
	day := base
	// Роллинг-окно с PF 0.8 (живой PF слабый).
	for d := 0; d < 20; d++ {
		p.Report(day, 80, 0)
		p.Report(day, -100, 0)
		day = day.Add(24 * time.Hour)
	}
	p.SetExpectation(2.0) // офлайн-ожидание PF 2.0 → порог 1.0
	// Первая сверка: расхождение зафиксировано, kill-switch ещё не сработал.
	if msg := p.CheckDecay(day); msg != "" {
		t.Fatalf("первая сверка не должна давать kill-switch, got %q", msg)
	}
	// Вторая сверка (через неделю): два подряд → kill-switch.
	day2 := day.Add(8 * 24 * time.Hour)
	p.tbl.Global = &CellState{MinScoreSteps: 2} // обученное ужесточение для сброса
	if msg := p.CheckDecay(day2); msg != "kill-switch" {
		t.Fatalf("ожидали kill-switch, got %q", msg)
	}
	if p.mode != ModeObserve {
		t.Fatalf("после kill-switch режим должен быть observe, got %q", p.mode)
	}
	if p.tbl.Global != nil || len(p.tbl.Cells) != 0 {
		t.Fatal("kill-switch должен откатить пороги к флаговым дефолтам")
	}
	if th := p.Active(EntryCtx{Hour: 13, Regime: "боковик", Turnover: 500000, Vol: 1.0}); th.MinScoreAdd != 0 {
		t.Fatalf("после kill-switch пороги должны быть флаговыми, got %+v", th)
	}
}

// TestDailyReportContent — отчёт 4.5 содержит статус, метрики и состояние.

func TestDailyReportContent(t *testing.T) {
	p := sustainProvider(t)
	day := base
	for d := 0; d < 20; d++ {
		p.Report(day, 150, 1.5)
		p.Report(day, -100, -1.0)
		day = day.Add(24 * time.Hour)
	}
	rep := p.DailyReport(day)
	for _, want := range []string{"self-sustain", "окупается", "режим apply", "PF", "Rср"} {
		if !strings.Contains(rep, want) {
			t.Fatalf("в отчёте нет %q:\n%s", want, rep)
		}
	}
}

// TestLedgerPersistsAcrossRestarts — роллинг-кривая самоокупаемости сохраняется
// в data/tune/trade_ledger.json и восстанавливается при следующем запуске:
// окно 20 торговых дней не должно обнуляться рестартом движка.
func TestLedgerPersistsAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	day := base

	p1, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	for d := 0; d < 5; d++ { // 5 торговых дней по 2 сделки
		p1.Report(day, 100, 0.5)
		p1.Report(day, -40, -0.2)
		day = day.Add(24 * time.Hour)
	}
	p1.Close()

	// Файл появился и содержит 10 записей.
	b, err := os.ReadFile(filepath.Join(dir, "tune", "trade_ledger.json"))
	if err != nil || !strings.Contains(string(b), "days") {
		t.Fatalf("файл кривой не записан: %v", err)
	}

	// «Рестарт»: новый провайдер над тем же каталогом видит окно целиком.
	p2, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if got := len(p2.ledger); got != 10 {
		t.Fatalf("после рестарта в леджере %d записей, ждём 10", got)
	}
	m, _ := p2.Rolling()
	if m.N != 10 {
		t.Fatalf("метрики после рестарта: N=%d, ждём 10", m.N)
	}
	uniq := map[string]bool{}
	for _, r := range p2.ledger {
		uniq[r.day] = true
	}
	if len(uniq) != 5 {
		t.Fatalf("дней в восстановленном леджере %d, ждём 5", len(uniq))
	}

	// Новые сделки дописываются и снова сохраняются.
	p2.Report(day, 70, 0.3)
	if got := len(p2.ledger); got != 11 {
		t.Fatalf("после Report в леджере %d записей, ждём 11", got)
	}
	if f := loadLedger(filepath.Join(dir, "tune", "trade_ledger.json")); len(f) != 11 {
		t.Fatalf("файл не дописан: %d записей", len(f))
	}
}
