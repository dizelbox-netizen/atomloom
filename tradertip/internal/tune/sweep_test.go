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
	c := NightSweep(completeSyntheticHistory(all), sweepBases, DefaultSweepGrid, 2)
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
	c := NightSweep(completeSyntheticHistory(all), sweepBases, DefaultSweepGrid, 2)
	if c.WFOk {
		t.Fatalf("переобученный кандидат не должен проходить WF: worst=%+.2f, folds=%+v", c.WorstFoldDelta, c.Folds)
	}
	if !strings.Contains(c.String(sweepBases), "НЕ ПРОЙДЕН") {
		t.Fatalf("дифф должен помечать непройденный WF: %s", c.String(sweepBases))
	}
}

// A closed-trade subset remains diagnostic even when it improves recorded P/L.
func TestShadowCanaryRequiresIndependentRelease(t *testing.T) {
	p, err := NewLiveProvider(t.TempDir(), ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetBases(sweepBases)
	if err := p.ProposeCandidate(diagnosticFixtureCandidate(t, .2), base); err != nil {
		t.Fatal(err)
	}
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 500000, Vol: 1, Score: .95, RVOL: .8}
	for d := 0; d < ShadowDays; d++ {
		day := base.Add(time.Duration(d+1) * 24 * time.Hour)
		observeSourceFixture(t, p, ctx, -100, day)
		good := ctx
		good.RVOL = 1.4
		observeSourceFixture(t, p, good, 150, day.Add(time.Hour))
	}
	if p.tbl.Candidate.Status != "shadow" {
		t.Fatal("first session is still in progress")
	}
	observeSourceFixture(t, p, ctx, -100, base.Add(time.Duration(ShadowDays+1)*24*time.Hour))
	if p.tbl.Candidate.Status != "review_required" || p.tbl.Global != nil || p.tbl.Version != 0 {
		t.Fatalf("diagnostic cannot release or version a trading profile: %+v", p.tbl)
	}
	p.Close()
	data, err := os.ReadFile(filepath.Join(filepath.Dir(p.tblPath), "param_journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "review_required") || !strings.Contains(string(data), "independent portfolio") {
		t.Fatalf("review decision missing: %s", data)
	}
}

func TestShadowCanaryRejects(t *testing.T) {
	p, err := NewLiveProvider(t.TempDir(), ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetBases(sweepBases)
	if err := p.ProposeCandidate(diagnosticFixtureCandidate(t, .2), base); err != nil {
		t.Fatal(err)
	}
	ctx := EntryCtx{Hour: 13, Regime: "боковик", Turnover: 500000, Score: .95, RVOL: .8}
	for d := 0; d <= ShadowDays; d++ {
		observeSourceFixture(t, p, ctx, 150, base.Add(time.Duration(d+1)*24*time.Hour))
	}
	if p.tbl.Candidate.Status != "rejected" || p.tbl.Global != nil {
		t.Fatalf("harmful diagnostic candidate: %+v", p.tbl)
	}
}

func TestShadowRestartRestartsWindow(t *testing.T) {
	dir := t.TempDir()
	p, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	p.SetBases(sweepBases)
	if err := p.ProposeCandidate(diagnosticFixtureCandidate(t, .1), base); err != nil {
		t.Fatal(err)
	}
	observeSourceFixture(t, p, EntryCtx{Score: .95, RVOL: 1.4, Turnover: 500000}, 100, base)
	p.Close()
	p2, err := NewLiveProvider(dir, ModeApply, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if p2.tbl.Candidate == nil || p2.tbl.Candidate.Status != "shadow" || len(p2.tbl.Candidate.Days) != 0 || p2.tbl.Candidate.LiveN != 0 || p2.tbl.Global != nil {
		t.Fatalf("restart must not complete a partially observed window: %+v", p2.tbl)
	}
}
