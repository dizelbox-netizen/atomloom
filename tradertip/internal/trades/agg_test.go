package trades

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mkTrade(ticker string, pnlPct, pnl float64, win bool, exit string) Trade {
	return Trade{
		ID: ticker + "-" + exit, Ticker: ticker, Qty: 10,
		EntryPrice: 100, ExitPrice: 100 * (1 + pnlPct/100),
		EntryTime: "2026-09-01T10:00:00+03:00", ExitTime: exit,
		PnL: pnl, PnLPct: pnlPct, Reason: "сигнал", Regime: "тренд", Win: win,
	}
}

func tmpStore(t *testing.T) *Store {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	s, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return s
}

func TestAddAndAll(t *testing.T) {
	s := tmpStore(t)
	t1 := mkTrade("SBER", 5, 500, true, "2026-09-03T12:00:00+03:00")
	t2 := mkTrade("GAZP", -3, -300, false, "2026-09-03T15:00:00+03:00")
	t3 := mkTrade("LKOH", 2, 200, true, "2026-09-04T11:00:00+03:00")
	for _, tr := range []Trade{t1, t2, t3} {
		if err := s.Add(tr); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}
	all, err := s.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("ожидали 3 сделки, got %d", len(all))
	}
	// новые первыми
	if all[0].ID != t3.ID || all[2].ID != t1.ID {
		t.Fatalf("сделки должны быть новыми первыми: %+v", all)
	}
	// файлы разбиты по дням
	if _, err := os.Stat(filepath.Join(s.dir, "2026", "09", "03.json")); err != nil {
		t.Fatalf("файл за 03 число не создан: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "2026", "09", "04.json")); err != nil {
		t.Fatalf("файл за 04 число не создан: %v", err)
	}
}

func TestRange(t *testing.T) {
	s := tmpStore(t)
	s.Add(mkTrade("A", 1, 100, true, "2026-09-01T12:00:00+03:00"))
	s.Add(mkTrade("B", 1, 100, true, "2026-09-03T12:00:00+03:00"))
	s.Add(mkTrade("C", 1, 100, true, "2026-09-05T12:00:00+03:00"))
	from := time.Date(2026, 9, 2, 0, 0, 0, 0, riskMSK())
	to := time.Date(2026, 9, 6, 0, 0, 0, 0, riskMSK())
	r, err := s.Range(from, to)
	if err != nil {
		t.Fatalf("Range: %v", err)
	}
	if len(r) != 2 {
		t.Fatalf("ожидали 2 сделки в [02..06), got %d", len(r))
	}
}

func TestSummaryAndGroup(t *testing.T) {
	tr := []Trade{
		mkTrade("SBER", 10, 1000, true, "2026-09-03T12:00:00+03:00"),
		mkTrade("SBER", -5, -500, false, "2026-09-03T15:00:00+03:00"),
		mkTrade("GAZP", 8, 800, true, "2026-09-04T11:00:00+03:00"),
	}
	sum := SummaryTrades(tr)
	if sum.Count != 3 || sum.Wins != 2 || sum.Losses != 1 {
		t.Fatalf("сводка неверна: %+v", sum)
	}
	if sum.Total != 1300 {
		t.Fatalf("Total = %.2f, ожидали 1300", sum.Total)
	}
	if sum.WinRate != 2.0/3.0 {
		t.Fatalf("WinRate = %.2f, ожидали 2/3", sum.WinRate)
	}
	if sum.BestTicker != "SBER" || sum.WorstTicker != "SBER" {
		t.Fatalf("best/worst должны быть SBER: %+v", sum)
	}
	// profit factor = (1000+800)/500 = 3.6
	if pf := ProfitFactor(tr); pf != 3.6 {
		t.Fatalf("ProfitFactor = %.2f, ожидали 3.6", pf)
	}

	byTicker := GroupTrades(tr, "ticker")
	if len(byTicker) != 2 {
		t.Fatalf("ожидали 2 тикера, got %d", len(byTicker))
	}
	// SBER (500) выше GAZP (800)? Sort по убыванию P/L → GAZP(800) первым.
	if byTicker[0].Key != "GAZP" || byTicker[0].Pnl != 800 {
		t.Fatalf("первым должен быть GAZP с 800: %+v", byTicker)
	}
	if byTicker[1].Key != "SBER" || byTicker[1].Count != 2 || byTicker[1].Wins != 1 || byTicker[1].Pnl != 500 {
		t.Fatalf("SBER группировка неверна: %+v", byTicker[1])
	}
}

func TestEquity(t *testing.T) {
	tr := []Trade{
		mkTrade("A", 1, 100, true, "2026-09-03T12:00:00+03:00"),
		mkTrade("B", 1, -50, false, "2026-09-03T16:00:00+03:00"),
		mkTrade("C", 1, 200, true, "2026-09-05T11:00:00+03:00"),
	}
	eq := Equity(tr, 100_000)
	if len(eq) != 2 {
		t.Fatalf("ожидали 2 точки (03 и 05), got %d: %+v", len(eq), eq)
	}
	// 03: 100-50=50; dep = 100050
	if eq[0].Date != "2026-09-03" || eq[0].Pnl != 50 || eq[0].Deposit != 100050 {
		t.Fatalf("точка 03 неверна: %+v", eq[0])
	}
	// 05: +200 → 250
	if eq[1].Date != "2026-09-05" || eq[1].Pnl != 250 || eq[1].Deposit != 100250 {
		t.Fatalf("точка 05 неверна: %+v", eq[1])
	}
}

// TestAllSkipsNonDayFiles — посторонние .json-файлы в каталоге сделок
// (например data/model.json — объект с весами нейросети) не должны ломать
// чтение сделок: All/Range/Dates игнорируют всё, что не файл data/ГГГГ/ММ/ДД.json.
func TestAllSkipsNonDayFiles(t *testing.T) {
	s := tmpStore(t)
	if err := s.Add(mkTrade("SBER", 5, 1000, true, "2026-09-03T12:00:00+03:00")); err != nil {
		t.Fatalf("Add: %v", err)
	}
	// Кладём рядом «посторонний» JSON-объект (как model.json) — раньше он ломал All.
	modelPath := filepath.Join(s.dir, "model.json")
	if err := os.WriteFile(modelPath, []byte(`{"stats":{},"net":[],"nTr":0}`), 0o644); err != nil {
		t.Fatalf("write model.json: %v", err)
	}
	// И временный хвост от атомарной записи — тоже должен игнорироваться.
	if err := os.WriteFile(filepath.Join(s.dir, "2026.json.tmp"), []byte(`[{}]`), 0o644); err != nil {
		t.Fatalf("write tmp: %v", err)
	}

	all, err := s.All()
	if err != nil {
		t.Fatalf("All: %v (постороний model.json не должен ломать чтение)", err)
	}
	if len(all) != 1 || all[0].Ticker != "SBER" {
		t.Fatalf("All должно вернуть только сделку, got %d сделок", len(all))
	}

	from, _ := time.Parse(time.RFC3339, "2026-09-01T00:00:00+03:00")
	to, _ := time.Parse(time.RFC3339, "2026-09-04T00:00:00+03:00")
	rng, err := s.Range(from, to)
	if err != nil {
		t.Fatalf("Range: %v", err)
	}
	if len(rng) != 1 {
		t.Fatalf("Range должен вернуть 1 сделку, got %d", len(rng))
	}

	dates, err := s.Dates()
	if err != nil {
		t.Fatalf("Dates: %v", err)
	}
	if len(dates) != 1 || dates[0] != "2026-09-03" {
		t.Fatalf("Dates должна вернуть только 2026-09-03, got %v", dates)
	}
}
