package tune

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

func TestDegradationHoldsEntriesWithoutRemovingPolicy(t *testing.T) {
	p := sustainProvider(t)
	day := base
	for d := 0; d < 20; d++ {
		reportSustainFixture(p, day, 150, 0)
		reportSustainFixture(p, day, -100, 0)
		day = day.AddDate(0, 0, 1)
	}
	if p.tbl.Sustain == nil || !p.tbl.Sustain.Sustainable {
		t.Fatal("positive control failed")
	}
	p.snapshotLocked("legacy restriction fixture")
	p.tbl.Global = &CellState{MinScoreSteps: 2}
	p.tbl.Version++
	version := p.tbl.Version
	history := len(p.tbl.Versions)
	for d := 0; d < 20; d++ {
		reportSustainFixture(p, day, -200, 0)
		day = day.AddDate(0, 0, 1)
	}
	if p.Mode() != ModeObserve || !p.tbl.Sustain.Degraded || p.EntryBlockReason() == "" {
		t.Fatal("degradation did not hold new entries")
	}
	if p.tbl.Global == nil || p.tbl.Global.MinScoreSteps != 2 || p.tbl.Version != version || len(p.tbl.Versions) != history {
		t.Fatal("degradation removed the existing policy")
	}
	if !p.Active(EntryCtx{}).Forbidden {
		t.Fatal("degraded policy allowed new entries")
	}
}

// Recovery after cooldown is evidence for review, not automatic activation.

func TestRecoveryAfterCooldownRequiresValidation(t *testing.T) {
	p := sustainProvider(t)
	day := base
	// Хороший старт.
	for d := 0; d < 20; d++ {
		reportSustainFixture(p, day, 150, 0)
		reportSustainFixture(p, day, -100, 0)
		day = day.Add(24 * time.Hour)
	}
	// Деградация.
	for d := 0; d < 20; d++ {
		reportSustainFixture(p, day, -200, 0)
		day = day.Add(24 * time.Hour)
	}
	if !p.tbl.Sustain.Degraded {
		t.Fatal("ожидали деградацию")
	}
	// Кулдаун ещё не прошёл — даже хорошие сделки не возвращают apply.
	for d := 0; d < 5; d++ {
		reportSustainFixture(p, day, 200, 0)
		day = day.Add(24 * time.Hour)
	}
	if p.mode == ModeApply {
		t.Fatal("в кулдауне возврата в apply быть не должно")
	}
	// Новое окно после кулдауна: 20 торговых дней в плюс.
	for d := 0; d < 20; d++ {
		reportSustainFixture(p, day, 150, 0)
		reportSustainFixture(p, day, -100, 0)
		day = day.Add(24 * time.Hour)
	}
	if p.mode != ModeObserve || !p.tbl.Sustain.Degraded || !p.tbl.Sustain.Sustainable {
		t.Fatalf("recovered metrics must retain the review hold: mode=%q sustain=%+v", p.mode, p.tbl.Sustain)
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

	rep := p.CheckEconomics(completeSyntheticHistory(all), base.Add(30*24*time.Hour))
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
	if rep.Action != "review_required" {
		t.Fatalf("negative subset diagnostics require review, got %q (%s)", rep.Action, rep.Reason)
	}
	if p.tbl.Global == nil || p.tbl.Global.MinScoreSteps != 5 || p.tbl.Version != 1 || len(p.tbl.Versions) != 1 {
		t.Fatal("diagnostics must preserve trading restrictions and version history")
	}
}

// TestDecayKillSwitch — живой PF < 0.5 × ожидаемого в двух еженедельных сверках
// подряд → kill-switch: сброс обученных порогов к флагам, режим observe.

func TestDecayKillSwitch(t *testing.T) {
	p := sustainProvider(t)
	day := base
	// Роллинг-окно с PF 0.8 (живой PF слабый).
	for d := 0; d < 20; d++ {
		reportSustainFixture(p, day, 80, 0)
		reportSustainFixture(p, day, -100, 0)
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
	if p.tbl.Global == nil || p.tbl.Global.MinScoreSteps != 2 {
		t.Fatal("kill-switch removed existing restrictions")
	}
	if !p.Active(EntryCtx{}).Forbidden || p.EntryBlockReason() == "" {
		t.Fatal("kill-switch did not hold entries")
	}
}

// TestDailyReportContent — отчёт 4.5 содержит статус, метрики и состояние.

func TestDailyReportContent(t *testing.T) {
	p := sustainProvider(t)
	day := base
	for d := 0; d < 20; d++ {
		reportSustainFixture(p, day, 150, 1.5)
		reportSustainFixture(p, day, -100, -1.0)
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
		reportSustainFixture(p1, day, 100, 0.5)
		reportSustainFixture(p1, day, -40, -0.2)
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
	reportSustainFixture(p2, day, 70, 0.3)
	if got := len(p2.ledger); got != 11 {
		t.Fatalf("после Report в леджере %d записей, ждём 11", got)
	}
	if f := loadLedger(filepath.Join(dir, "tune", "trade_ledger.json")); len(f) != 11 {
		t.Fatalf("файл не дописан: %d записей", len(f))
	}
}

// TestSustainableNoLossWindow — окно БЕЗ убыточных сделок (PF формально 0,
// делить не на что) — окупается, а не «деградация» (05.10.2026: окно из одних
// побед P/L +852₽ опускало систему в observe и откатывало пакет).
func TestSustainableNoLossWindow(t *testing.T) {
	m := metricsFromPnL([]float64{100, 200, 552})
	if !sustainableNow(m) {
		t.Fatalf("окно без убыточных сделок должно считаться окупающимся: %+v", m)
	}
	// Обычное прибыльное окно с убытками — окупается (PF > 1).
	if m := metricsFromPnL([]float64{300, -100, 300, -100, 300}); !sustainableNow(m) {
		t.Fatalf("PF > 1 должен быть устойчивым: %+v", m)
	}
	// Убыточное окно — не окупается.
	if sustainableNow(metricsFromPnL([]float64{100, -150, -60})) {
		t.Fatal("P/L < 0 — не окупается")
	}
}

// A mode switch is not evidence that the rejected policy has been fixed.
func TestSetModeApplyCannotClearDegradation(t *testing.T) {
	p := sustainProvider(t)
	p.tbl.Sustain = &SustainState{Degraded: true, Status: ModeObserve,
		CooldownUntil: time.Now().AddDate(0, 0, 5).Format(time.RFC3339), Reason: "failed evaluation"}
	p.mode = ModeObserve
	if err := p.SetMode(ModeApply); err == nil {
		t.Fatal("mode switch cleared failed evaluation")
	}
	if !p.tbl.Sustain.Degraded || p.tbl.Sustain.CooldownUntil == "" || p.mode != ModeObserve {
		t.Fatal("failed switch mutated policy hold")
	}
	if err := p.SetMode(ModeOff); err != nil {
		t.Fatal(err)
	}
}

// Restarts must preserve the failed evaluation even with positive recent PnL.
func TestStartupPreservesDegradation(t *testing.T) {
	dir := t.TempDir()
	// Готовим таблицу с деградацией и зелёной кривой сделок на диске.
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	p.tbl.Sustain = &SustainState{Degraded: true, Status: ModeObserve,
		CooldownUntil: time.Now().AddDate(0, 0, 5).Format(time.RFC3339)}
	reportSustainFixture(p, base, 852, 0)
	p.saveLocked()
	p.saveLedgerLocked()
	p.Close()

	p2, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if p2.tbl.Sustain == nil || !p2.tbl.Sustain.Degraded {
		t.Fatalf("restart lost the degraded policy hold: %+v", p2.tbl.Sustain)
	}
	if p2.mode != ModeObserve {
		t.Fatalf("restart must stay in observe, got %q", p2.mode)
	}
}

func TestRecoveredMetricsCannotOverrideOffMode(t *testing.T) {
	p := sustainProvider(t)
	p.tbl.Sustain = &SustainState{Degraded: true, Status: ModeObserve,
		CooldownUntil: base.AddDate(0, 0, -10).Format(time.RFC3339)}
	if err := p.SetMode(ModeOff); err != nil {
		t.Fatal(err)
	}
	for d := 0; d < 40; d++ {
		reportSustainFixture(p, base.AddDate(0, 0, d), 100, 0)
	}
	if p.Mode() != ModeOff || !p.tbl.Sustain.Degraded {
		t.Fatal("rolling recovery enabled a disabled policy")
	}
}

var sustainFixtureID atomic.Int64

func sustainTradeFixture(day time.Time, pnl, r float64) trades.Trade {
	return syntheticOutcomeCash(trades.Trade{ID: fmt.Sprintf("sustain-fixture-%d", sustainFixtureID.Add(1)), Ticker: "A", Qty: 1000, EntryPrice: 100, ExitPrice: 100 + pnl/1000, EntryTime: day.Add(-time.Hour).Format(time.RFC3339Nano), ExitTime: day.Format(time.RFC3339Nano), PnL: pnl, PnLPct: pnl / 1000, CommissionSource: "broker", Win: pnl > 0, RMultiple: r})
}
func reportSustainFixture(p *LiveProvider, day time.Time, pnl, r float64) {
	if err := p.ReportTrade(sustainTradeFixture(day, pnl, r), day); err != nil {
		panic(err)
	}
}
