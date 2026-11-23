package tune

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func msk(t time.Time) time.Time { return t.In(time.FixedZone("MSK", 3*3600)) }

func snapTrade(pnl float64, at time.Time, mutate func(*trades.Trade)) trades.Trade {
	tr := trades.Trade{
		ID: "t", Ticker: "SBER", EntryPrice: 100, ExitPrice: 100,
		EntryTime: at.Format(time.RFC3339), ExitTime: at.Add(time.Hour).Format(time.RFC3339),
		PnL: pnl, ContextSource: "snapshot",
		Regime: "боковик", EntryTurnover: 500000, Vol: 1.5,
	}
	if mutate != nil {
		mutate(&tr)
	}
	if tr.ContextSource == "snapshot" {
		tr = syntheticTuneDecision(tr)
	}
	return tr
}

// TestCellOf — ячейка контекста разбирается из снимка; сделки без контекста не
// попадают в атрибуцию (ContextSource "").

func TestCellOf(t *testing.T) {
	at := msk(time.Date(2026, 10, 2, 14, 30, 0, 0, time.UTC))
	tr := snapTrade(100, at, nil)
	c, ok := CellOf(tr)
	if !ok || c.Hour != 17 || c.Regime != "боковик" || c.Liquidity != "средняя 100k-1M" || c.Vol != "средняя 1-3%" {
		t.Fatalf("ячейка неверна: %+v ok=%v", c, ok)
	}
	if got := c.String(); got != "17ч|боковик|средняя 100k-1M|средняя 1-3%" {
		t.Fatalf("String(): %q", got)
	}
	// Сделка без снимка — в атрибуцию не идёт.
	tr2 := tr
	tr2.ContextSource = ""
	if _, ok := CellOf(tr2); ok {
		t.Fatal("сделка без ContextSource не должна разбираться в ячейку")
	}
}

// TestDiagnose — приоритет категорий: тикер → режим → рано → поздно → ячейка.

func TestDiagnose(t *testing.T) {
	at := msk(time.Date(2026, 10, 2, 14, 0, 0, 0, time.UTC))
	base := func() trades.Trade { return snapTrade(-500, at, nil) }

	// Прибыльная сделка — диагноза нет.
	if d := Diagnose(snapTrade(100, at, nil), true, Group{N: 50}, Group{N: 50}); d != DiagNone {
		t.Fatalf("прибыльной сделке диагноз не ставится, got %q", d)
	}

	// 4. Тикер-специфика: тикер со стабильным минусом.
	tickBad := Group{N: 20, Wins: 6, Losses: 14, PnL: -3000, WinSum: 400, LossSum: 3400}
	if d := Diagnose(base(), true, Group{N: 50}, tickBad); d != DiagTicker {
		t.Fatalf("ожидали %q, got %q", DiagTicker, d)
	}

	// 5. Смена режима: risk-off широта.
	tr := base()
	tr.EntryBreadth = 0.30
	if d := Diagnose(tr, true, Group{N: 50}, Group{N: 50}); d != DiagRegime {
		t.Fatalf("ожидали %q, got %q", DiagRegime, d)
	}
	// Волатильный режим тоже «смена режима».
	tr = base()
	tr.Regime = "волатильность"
	if d := Diagnose(tr, true, Group{N: 50}, Group{N: 50}); d != DiagRegime {
		t.Fatalf("ожидали %q, got %q", DiagRegime, d)
	}

	// 1. Вход слишком рано: горячий, но недожавший контекст гейтов (1-2 < 3).
	tr = base()
	tr.EntryGatePeak = 2
	if d := Diagnose(tr, true, Group{N: 50}, Group{N: 50}); d != DiagEarly {
		t.Fatalf("ожидали %q, got %q", DiagEarly, d)
	}
	// Контекст ≥ порога вето — вето ОТРАБОТАЛО бы; это уже не «рано».
	tr = base()
	tr.EntryGatePeak = 3
	if d := Diagnose(tr, true, Group{N: 50}, Group{N: 50}); d == DiagEarly {
		t.Fatal("контекст = порогу вето не должен диагностироваться как «рано»")
	}

	// 2. Вход слишком поздно: сильный композит при неподтверждённом объёме.
	tr = base()
	tr.Score = 0.8
	tr.EntryRvol = 0.7
	if d := Diagnose(tr, true, Group{N: 50}, Group{N: 50}); d != DiagLate {
		t.Fatalf("ожидали %q, got %q", DiagLate, d)
	}

	// 3. Вход не нужен был вообще: убыточная ячейка с выборкой.
	cellBad := Group{N: 12, Wins: 4, Losses: 8, PnL: -1500, WinSum: 300, LossSum: 1800}
	if d := Diagnose(base(), true, cellBad, Group{N: 50}); d != DiagCell {
		t.Fatalf("ожидали %q, got %q", DiagCell, d)
	}
}

// TestReportContainsKnownSections — отчёт печатает все разрезы и чек-лист эффектов.

func TestReportContainsKnownSections(t *testing.T) {
	at := msk(time.Date(2026, 10, 2, 18, 30, 0, 0, time.UTC)) // вечер
	var all []trades.Trade
	for i := 0; i < 12; i++ { // убыточная вечерняя серия
		tr := snapTrade(-300, at.Add(time.Duration(i)*time.Minute), nil)
		tr.ID = string(rune('a' + i))
		tr.Ticker = "BAD"
		all = append(all, syntheticTuneDecision(tr))
	}
	good := snapTrade(200, msk(time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)), nil)
	good.Ticker = "GOOD"
	all = append(all, syntheticTuneDecision(good))

	var buf bytes.Buffer
	Report(all, &buf)
	s := buf.String()
	for _, want := range []string{
		"АТРИБУЦИЯ СДЕЛОК", "По часу входа", "По режиму рынка", "По ликвидности",
		"По волатильности", "По широте рынка", "По цене бумаги", "Тикеры",
		"Диагнозы", "вечерние входы", "копеечные бумаги", "утренние входы",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("в отчёте нет секции %q:\n%s", want, s)
		}
	}
	if !strings.Contains(s, DiagTicker) {
		t.Fatalf("диагноз тикера не показан:\n%s", s)
	}
}

// TestLoadEnriched — загрузчик архива склеивает дни и объясняет пустой архив.

func TestLoadEnriched(t *testing.T) {
	root := t.TempDir()
	dayDir := root + "/tune/enriched/acc/2026/10/02.json"
	tr := snapTrade(100, msk(time.Date(2026, 10, 2, 11, 0, 0, 0, time.UTC)), nil)
	if err := writeJSON(dayDir, []trades.Trade{tr}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadEnriched(root)
	if err != nil || len(got) != 1 || got[0].ID != tr.ID {
		t.Fatalf("LoadEnriched: %v, got %d сделок", err, len(got))
	}
	if _, err := LoadEnriched(t.TempDir()); err == nil {
		t.Fatal("пустой архив должен давать ошибку с подсказкой запустить --tune-enrich")
	}
}

// writeJSON — вспомогательная запись обогащённого дня.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
