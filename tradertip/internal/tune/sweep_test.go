package tune

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
)

// sweepDay — сделка в день d, час h, с заданным исходом и снимком.
func sweepDay(d, h int, pnl, score, rvol float64) trades.Trade {
	at := time.Date(2026, 9, d, h, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	return trades.Trade{ID: "t", Ticker: "SBER", PnL: pnl, Score: score, EntryRvol: rvol,
		EntryTurnover: 500000, EntryTime: at.Format(time.RFC3339), ExitTime: at.Add(time.Hour).Format(time.RFC3339)}
}

var sweepBases = Bases{MinScore: 0.5, RVOLMin: 0.9, MinTurnover: 20000}

// TestNightSweepFindsImprovement — координатный спуск находит ужесточение,
// отсекающее убыточную группу слабых по RVOL сделок; walk-forward пройден.

func TestNightSweepFindsImprovement(t *testing.T) {
	var all []trades.Trade
	for d := 1; d <= 10; d++ {
		for i := 0; i < 8; i++ {
			// Яма: RVOL 1.0 проходит базу 0.9, но режется кандидатом rvol+0.2.
			all = append(all, sweepDay(d, 13, -100, 0.95, 1.0))
			// Прибыльные с объёмом — кандидат их сохраняет.
			all = append(all, sweepDay(d, 12, 120, 0.95, 1.4))
		}
	}
	c := NightSweep(all, sweepBases, DefaultSweepGrid, 2)
	if c.RVOLAdd < 0.1 {
		t.Fatalf("спуск должен найти ужесточение rvol, got %+v", c)
	}
	if !c.WFOk {
		t.Fatalf("на однозначно плохой группе кандидат должен пройти WF, got worst=%+.2f", c.WorstFoldDelta)
	}
	if c.Cand.PnL <= c.Base.PnL {
		t.Fatalf("ожидаемый эффект: кандидат лучше базы, got %+.0f vs %+.0f", c.Cand.PnL, c.Base.PnL)
	}
	// Дифф печатается с основанием.
	s := c.String(sweepBases)
	if !strings.Contains(s, "rvol 0.90→") || !strings.Contains(s, "пройден") {
		t.Fatalf("дифф кандидата неполон: %s", s)
	}
}

// TestNightSweepRejectsOverfit — кандидат, выигрывающий только на train
// (яма исчезает в OOS), не проходит walk-forward: худшее OOS-окно < 0.

func TestNightSweepRejectsOverfit(t *testing.T) {
	var all []trades.Trade
	// Train (дни 1-7): RVOL 1.0 (проходит базу 0.9) убыточен → спуск поднимет rvol.
	for d := 1; d <= 7; d++ {
		for i := 0; i < 10; i++ {
			all = append(all, sweepDay(d, 13, -100, 0.95, 1.0))
			all = append(all, sweepDay(d, 12, 120, 0.95, 1.4))
		}
	}
	// OOS (дни 8-10): RVOL 1.0 СТАНОВИТСЯ прибыльным (рынок сместился) —
	// ужесточение rvol+0.2 режет эти прибыли в каждом OOS-окне.
	for d := 8; d <= 10; d++ {
		for i := 0; i < 10; i++ {
			all = append(all, sweepDay(d, 13, 150, 0.95, 1.0))
			all = append(all, sweepDay(d, 12, 120, 0.95, 1.4))
		}
	}
	c := NightSweep(all, sweepBases, DefaultSweepGrid, 2)
	if c.WFOk {
		t.Fatalf("переобученный кандидат не должен проходить WF: worst=%+.2f, folds=%+v", c.WorstFoldDelta, c.Folds)
	}
	if !strings.Contains(c.String(sweepBases), "НЕ ПРОЙДЕН") {
		t.Fatalf("дифф должен помечать непройденный WF: %s", c.String(sweepBases))
	}
}

// TestShadowCanary — канарейка: кандидат с полезным фильтром после 5 торговых
// дней применяется (глобальная линия профиля), с вредным — отклоняется.

func TestShadowCanary(t *testing.T) {
	mk := func(mode string) *LiveProvider {
		dir := t.TempDir()
		p, err := NewLiveProvider(dir, mode, false)
		if err != nil {
			t.Fatal(err)
		}
		p.SetBases(sweepBases)
		t.Cleanup(p.Close)
		return p
	}
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 500000, Vol: 1.0, Score: 0.95, RVOL: 0.8}
	day := base
	// 20 сделок для бенчмарка бандита (чтобы контур 1 не мешал: все в норме).
	for i := 0; i < 20; i++ {
		p := mk(ModeApply)
		p.Observe(EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0, Score: 0.95, RVOL: 1.4},
			Outcome{TradeID: "g", PnL: 100, Win: true}, base)
		_ = p
	}
	_ = day
	p := mk(ModeApply)
	// Кандидат: rvol +0.2 (режет RVOL 0.8).
	cand := &Candidate{RVOLAdd: 0.2, TurnMult: 1, Source: "night-sweep", WFOk: true,
		Base: Metrics{PnL: -1000, PF: 0.5}, Cand: Metrics{PnL: -500, PF: 0.8}}
	if err := p.ProposeCandidate(cand, base); err != nil {
		t.Fatalf("кандидат не предложен: %v", err)
	}
	// 5 торговых дней: в каждый — 1 убыточная сделка с RVOL 0.8 (кандидат её режет)
	// и 1 прибыльная с RVOL 1.4 (проходит).
	for d := 0; d < ShadowDays; d++ {
		day := base.Add(time.Duration(d+1) * 24 * time.Hour)
		p.Observe(ctx, Outcome{TradeID: "bad", PnL: -100, Win: false}, day)
		good := ctx
		good.RVOL = 1.4
		p.Observe(good, Outcome{TradeID: "good", PnL: 150, Win: true}, day.Add(time.Hour))
	}
	sh := p.tbl.Candidate
	if sh == nil || sh.Status != "applied" {
		t.Fatalf("полезный кандидат должен быть применён канарейкой, got %+v", sh)
	}
	g := p.tbl.Global
	if g == nil || g.RVOLSteps != 2 {
		t.Fatalf("глобальная линия не установлена: %+v", g)
	}
	// Активные пороги теперь включают глобальную добавку.
	th := p.Active(ctx)
	if th.RVOLAdd != 0.2 {
		t.Fatalf("Active должен включать RVOLAdd 0.2, got %+v", th)
	}
	if p.tbl.Version == 0 {
		t.Fatal("применение канарейки должно поднимать версию профиля")
	}
	// Журнал: applied-запись с основанием.
	p.Close()
	data, _ := os.ReadFile(filepath.Join(p.tblPath, "..", "param_journal.jsonl"))
	if !strings.Contains(string(data), `"applied"`) || !strings.Contains(string(data), "night-sweep") {
		t.Fatalf("в журнале нет applied-записи канарейки:\n%s", data)
	}
}

func TestShadowCanaryRejects(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetBases(sweepBases)
	// Кандидат, который режет ПРИБЫЛЬНЫЕ сделки (RVOL 0.8 в плюс).
	cand := &Candidate{RVOLAdd: 0.2, TurnMult: 1, Source: "night-sweep", WFOk: true}
	if err := p.ProposeCandidate(cand, base); err != nil {
		t.Fatal(err)
	}
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 500000, Vol: 1.0, Score: 0.95, RVOL: 0.8}
	for d := 0; d < ShadowDays; d++ {
		day := base.Add(time.Duration(d+1) * 24 * time.Hour)
		p.Observe(ctx, Outcome{TradeID: "win", PnL: 150, Win: true}, day)
	}
	if p.tbl.Candidate == nil || p.tbl.Candidate.Status != "rejected" {
		t.Fatalf("вредный кандидат должен быть отклонён, got %+v", p.tbl.Candidate)
	}
	if p.tbl.Global != nil {
		t.Fatal("отклонённый кандидат не должен менять профиль")
	}
}

// TestShadowRestartRestartsWindow — после рестарта канарейка начинается заново
// (дни обнуляются), чтобы недосмотренное окно не искажало вердикт.

func TestShadowRestartRestartsWindow(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	p.SetBases(sweepBases)
	if err := p.ProposeCandidate(&Candidate{RVOLAdd: 0.1, TurnMult: 1, WFOk: true}, base); err != nil {
		t.Fatal(err)
	}
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 500000, Vol: 1.0, Score: 0.95, RVOL: 1.4}
	for d := 0; d < ShadowDays; d++ {
		p.Observe(ctx, Outcome{TradeID: "t", PnL: 100, Win: true}, base.Add(time.Duration(d+1)*24*time.Hour))
	}
	if p.tbl.Candidate.Status != "applied" {
		t.Fatalf("ожидали applied до рестарта, got %q", p.tbl.Candidate.Status)
	}
	p.Close()

	// Новый кандидат на канарейке, рестарт до конца окна.
	p2, _ := NewLiveProvider(dir, ModeApply, false)
	defer p2.Close()
	p2.SetBases(sweepBases)
	if err := p2.ProposeCandidate(&Candidate{RVOLAdd: 0.3, TurnMult: 1, WFOk: true}, base); err != nil {
		t.Fatal(err)
	}
	day := base.Add(24 * time.Hour)
	p2.tbl.Candidate.Days = []string{day.Format("2006-01-02"), day.Add(24 * time.Hour).Format("2006-01-02")}
	p2.dirty = true
	p2.Close()

	p3, _ := NewLiveProvider(dir, ModeApply, false)
	defer p3.Close()
	if p3.tbl.Candidate == nil || p3.tbl.Candidate.Status != "shadow" {
		t.Fatalf("кандидат должен остаться на канарейке после рестарта, got %+v", p3.tbl.Candidate)
	}
	if len(p3.tbl.Candidate.Days) != 0 {
		t.Fatalf("окно канарейки после рестарта должно начинаться заново, дней: %d", len(p3.tbl.Candidate.Days))
	}
}
