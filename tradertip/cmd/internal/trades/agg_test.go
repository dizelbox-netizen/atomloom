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

// TestAllAcrossAccounts — сделки хранятся отдельно для каждого аккаунта
// (data/<аккаунт>/ГГГГ/ММ/ДД.json). Каталог аккаунта читает только свои сделки,
// а корневой Store — все аккаунты (для обучения модели на всей истории);
// model.json и *.tmp в корне по-прежнему игнорируются.
func TestAllAcrossAccounts(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	allS, err := NewStore(root) // корневой: все аккаунты
	if err != nil {
		t.Fatalf("NewStore(root): %v", err)
	}
	// Аккаунт A1 и аккаунт A2 — каждый в своём подкаталоге.
	a1, err := NewStore(filepath.Join(root, "A1"))
	if err != nil {
		t.Fatalf("NewStore(A1): %v", err)
	}
	a2, err := NewStore(filepath.Join(root, "A2"))
	if err != nil {
		t.Fatalf("NewStore(A2): %v", err)
	}
	if err := a1.Add(mkTrade("SBER", 5, 100, true, "2026-09-03T12:00:00+03:00")); err != nil {
		t.Fatalf("a1.Add: %v", err)
	}
	if err := a2.Add(mkTrade("GAZP", -3, -50, false, "2026-09-04T12:00:00+03:00")); err != nil {
		t.Fatalf("a2.Add: %v", err)
	}
	// Посторонний model.json в корне — не должен попасть в сделки.
	if err := os.WriteFile(filepath.Join(root, "model.json"), []byte(`{"n":1}`), 0o644); err != nil {
		t.Fatalf("write model.json: %v", err)
	}

	// Каталог каждого аккаунта — только свои сделки.
	onlyA1, err := a1.All()
	if err != nil || len(onlyA1) != 1 || onlyA1[0].Ticker != "SBER" {
		t.Fatalf("A1 должен содержать только SBER, got %d: %+v (err=%v)", len(onlyA1), onlyA1, err)
	}
	onlyA2, err := a2.All()
	if err != nil || len(onlyA2) != 1 || onlyA2[0].Ticker != "GAZP" {
		t.Fatalf("A2 должен содержать только GAZP, got %d: %+v (err=%v)", len(onlyA2), onlyA2, err)
	}

	// Корень — все аккаунты (A1 + A2), model.json игнорируется.
	all, err := allS.All()
	if err != nil {
		t.Fatalf("root.All: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("root должен вернуть 2 сделки (A1+A2), got %d: %+v", len(all), all)
	}

	// Даты в корне — из всех аккаунтов.
	dates, err := allS.Dates()
	if err != nil {
		t.Fatalf("root.Dates: %v", err)
	}
	if len(dates) != 2 || dates[0] != "2026-09-03" || dates[1] != "2026-09-04" {
		t.Fatalf("root.Dates должен вернуть 03 и 04, got %v", dates)
	}
}

// TestTradeScoreVolRoundTrip — индикаторы входа (Score/Vol/Ind) сохраняются на диск и
// восстанавливаются при чтении сделок (нужны модели для согласованного обучения).
func TestTradeScoreVolRoundTrip(t *testing.T) {
	s := tmpStore(t)
	tr := mkTrade("SBER", 5, 500, true, "2026-09-03T12:00:00+03:00")
	tr.Score = 0.72
	tr.Vol = 1.8
	tr.Regime = "тренд"
	tr.Ind = []float64{0.5, -0.3, 0.1, 0.9, -0.7, 0.2, 0.4, 0.8, -0.5, 0.6, 0.3, -0.2, 0.7, 0.0}
	if err := s.Add(tr); err != nil {
		t.Fatalf("Add: %v", err)
	}
	all, err := s.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("ожидали 1 сделку, got %d", len(all))
	}
	got := all[0]
	if got.Score != 0.72 || got.Vol != 1.8 || got.Regime != "тренд" {
		t.Fatalf("Score/Vol/Regime не сохранились: %+v", got)
	}
	if len(got.Ind) != 14 || got.Ind[3] != 0.9 || got.Ind[4] != -0.7 {
		t.Fatalf("вектор индикаторов Ind не сохранился: %v", got.Ind)
	}
}

func TestGroupReasonNormalizesStopLoss(t *testing.T) {
	// Причины стоп-лосс/тейк хранятся с ценой в скобках и должны сводиться к одной группе.
	a := Trade{ID: "a", Ticker: "SBER", Reason: "стоп-лосс (цена 41.49 ≤ 41.50)", PnL: -10}
	b := Trade{ID: "b", Ticker: "GAZP", Reason: "стоп-лосс (цена 120.30 ≤ 121.00)", PnL: -5}
	c := Trade{ID: "c", Ticker: "NLMK", Reason: "тейк-профит (цена 85.00 ≥ 84.90)", PnL: 12}
	d := Trade{ID: "d", Ticker: "MTLR", Reason: "закрытие шорта по сигналу покупки", PnL: 3}

	groups := GroupTrades([]Trade{a, b, c, d}, "reason")
	got := map[string]int{}
	for _, g := range groups {
		got[g.Key] = g.Count
	}
	if got["стоп-лосс"] != 2 {
		t.Fatalf("стоп-лосс должен группироваться в одну группу, got %v", got)
	}
	if got["тейк-профит"] != 1 {
		t.Fatalf("тейк-профит должен группироваться в одну группу, got %v", got)
	}
	if got["закрытие шорта по сигналу покупки"] != 1 {
		t.Fatalf("причина без скобок должна сохраняться как есть: %v", got)
	}
	// В группах не должно быть сырых причин с ценой.
	for _, g := range groups {
		if len(g.Key) > 0 && g.Key[0] >= '0' && g.Key[0] <= '9' {
			t.Fatalf("неожиданная группа с ценой: %q", g.Key)
		}
	}
}

func TestNormalizeReason(t *testing.T) {
	cases := map[string]string{
		"стоп-лосс (цена 41.49 ≤ 41.50)":   "стоп-лосс",
		"тейк-профит (цена 85.00 ≥ 84.90)": "тейк-профит",
		"сигнал продажи":                   "сигнал продажи",
		"":                                 "",
	}
	for in, want := range cases {
		if got := normalizeReason(in); got != want {
			t.Fatalf("normalizeReason(%q) = %q, ждали %q", in, got, want)
		}
	}
}
