package proactive

import (
	"math"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/trades"
)

// mkDayBars — минутки одного дня с 10:00 МСК; open каждого бара = close
// предыдущего (чтобы «бары против позиции» определялись честно); high/low
// охватывают open/close (для контрфактики стоп/тейк по Low/High).
func mkDayBars(day string, prices, vols []float64) []aistrat.Bar {
	t0, _ := time.Parse(time.RFC3339, day+"T10:00:00+03:00")
	out := make([]aistrat.Bar, len(prices))
	for i, c := range prices {
		b := aistrat.Bar{Time: t0.Add(time.Duration(i) * time.Minute), Close: c}
		if i > 0 {
			b.Open = prices[i-1]
		} else {
			b.Open = c
		}
		b.High = b.Open
		if c > b.High {
			b.High = c
		}
		b.Low = b.Open
		if c < b.Low {
			b.Low = c
		}
		if i < len(vols) {
			b.Volume = vols[i]
		} else {
			b.Volume = 100
		}
		out[i] = b
	}
	return out
}

// tradeFor — сделка по тикеру в указанный день: вход на первом баре, выход
// в конце ряда цен.
func tradeFor(ticker, day string, prices []float64, exitPrice float64, isShort bool) trades.Trade {
	t0, _ := time.Parse(time.RFC3339, day+"T10:00:00+03:00")
	te := t0.Add(time.Duration(len(prices)) * time.Minute)
	tr := trades.Trade{Ticker: ticker, Qty: 10, EntryPrice: prices[0], ExitPrice: exitPrice,
		EntryTime: t0.Format(time.RFC3339), ExitTime: te.Format(time.RFC3339), IsShort: isShort}
	return tr
}

// buildDays — N дней (с 01.09.2026) с заданным профилем цен по тикеру.
func buildDays(ticker string, n int, profile func(dayIdx int) ([]float64, []float64)) (map[string][]aistrat.Bar, []trades.Trade) {
	bars := map[string][]aistrat.Bar{}
	var ts []trades.Trade
	for d := 0; d < n; d++ {
		day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d).Format("2006-01-02")
		prices, vols := profile(d)
		bars[ticker] = append(bars[ticker], mkDayBars(day, prices, vols)...)
		tr := tradeFor(ticker, day, prices, prices[len(prices)-1], false)
		tr.ExitPrice = prices[len(prices)-1]
		ts = append(ts, tr)
	}
	return bars, ts
}

// TestMineBranchesS4Grind — S4 (сползание при прибыли): 40 дней роста до
// +1.9% за 20 минут, затем плавный сполз −0.1%/мин до конца часа; фактический
// выход — в самом конце (по 97.3). Контрфактика: выход на первом триггере S4
// (~101.3) лучше фактического → правило exit проходит гейт.
func TestMineBranchesS4Grind(t *testing.T) {
	profile := func(d int) ([]float64, []float64) {
		p := make([]float64, 90)
		for i := range p {
			switch {
			case i <= 19:
				p[i] = 100 + 0.1*float64(i)
			default:
				p[i] = 101.9 - 0.06*float64(i-19) // сползание −0.06%/мин до 97.7
			}
		}
		return p, nil
	}
	bars, ts := buildDays("GRIND", 40, profile)
	rep, text := MineBranches(60, ts, bars)
	if rep.Trades != 40 {
		t.Fatalf("ожидались 40 сделок, получено %d (пропущено %d)", rep.Trades, rep.Skipped)
	}
	var rule *BranchRule
	for i := range rep.Rules {
		if rep.Rules[i].State == "S4" {
			rule = &rep.Rules[i]
		}
	}
	if rule == nil {
		t.Fatalf("правило S4 не сформировано: %+v", rep.Rules)
	}
	if rule.Action != "exit" || rule.N < 30 {
		t.Fatalf("S4: действие/объём неверны: %+v", rule)
	}
	if rule.EdgeRub <= branchMinEdgeRub {
		t.Fatalf("S4: ожидался edge > 25 ₽, получено %.1f", rule.EdgeRub)
	}
	if rule.WindowsPassed < 2 || rule.PValue >= 0.05 || rule.CILo <= 0 {
		t.Fatalf("S4: гейт не пройден: окна %d/3, p=%.4f, CI=[%.1f;%.1f]",
			rule.WindowsPassed, rule.PValue, rule.CILo, rule.CIHi)
	}
	if !strings.HasPrefix(rule.Verdict, "ПРОШЕЛ ГЕЙТ") {
		t.Fatalf("S4: вердикт %q", rule.Verdict)
	}
	if !strings.Contains(text, "замеры состояний S1–S6") {
		t.Fatalf("текстовый отчёт неполный")
	}
}

// TestMineBranchesS2Spike — S2 требует ОБЪЁМ против позиции: 40 дней «пик и
// раздача» — рост до +2%, спад с объёмными барами (500 против базовых 100).
func TestMineBranchesS2Spike(t *testing.T) {
	profile := func(d int) ([]float64, []float64) {
		p := make([]float64, 60)
		v := make([]float64, 60)
		for i := range p {
			switch {
			case i <= 19:
				p[i] = 100 + 0.1*float64(i)
				v[i] = 100
			default:
				p[i] = 102 - 0.12*float64(i-19)
				v[i] = 2000 // раздача
			}
		}
		return p, v
	}
	bars, ts := buildDays("SPIKE", 40, profile)
	rep, _ := MineBranches(60, ts, bars)
	var rule *BranchRule
	for i := range rep.Rules {
		if rep.Rules[i].State == "S2" {
			rule = &rep.Rules[i]
		}
	}
	if rule == nil || rule.Action != "exit_partial" || rule.N < 30 || rule.EdgeRub <= 0 {
		t.Fatalf("S2: правило не подтверждено: %+v", rule)
	}
	// S3 (тот же откат без объёма) на этих данных не должен подтверждаться как
	// «держать»: фактический выход ниже точек отката → edge положительный,
	// гипотеза держания ломается.
	for i := range rep.Rules {
		if rep.Rules[i].State == "S3" && strings.HasPrefix(rep.Rules[i].Verdict, "ПРОШЕЛ") {
			t.Fatalf("S3 не должен был пройти гейт на данных с раздачей: %+v", rep.Rules[i])
		}
	}
}

// TestMineBranchesS5TimeStop — S5 (>3 часов, net < 0): выход лучше фактического.
func TestMineBranchesS5TimeStop(t *testing.T) {
	profile := func(d int) ([]float64, []float64) {
		p := make([]float64, 220)
		for i := range p {
			switch {
			case i <= 180:
				p[i] = 100 - 0.002*float64(i) // медленное сползание в минус
			default:
				p[i] = 99.64 - 0.08*float64(i-180) // после 3 часов ход обваливается
			}
		}
		return p, nil
	}
	bars, ts := buildDays("SBERP", 40, profile)
	rep, _ := MineBranches(60, ts, bars)
	var rule *BranchRule
	for i := range rep.Rules {
		if rep.Rules[i].State == "S5" {
			rule = &rep.Rules[i]
		}
	}
	if rule == nil || rule.N < 30 || rule.EdgeRub <= branchMinEdgeRub {
		t.Fatalf("S5: правило не подтверждено: %+v", rule)
	}
}

// TestMineBranchesShort — шорт-зеркало S4: рост цены при прибыльном шорте
// (сползание против позиции) → выход лучше.
func TestMineBranchesShort(t *testing.T) {
	bars := map[string][]aistrat.Bar{}
	var ts []trades.Trade
	for d := 0; d < 40; d++ {
		day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d).Format("2006-01-02")
		p := make([]float64, 90)
		for i := range p { // цена РАСТЁТ: шорт от 100 в плюсе только в начале
			switch {
			case i <= 19:
				p[i] = 100 - 0.1*float64(i) // шорт в плюсе, пик 98.0
			default:
				p[i] = 98.1 + 0.03*float64(i-19)
			}
		}
		bars["SHORT"] = append(bars["SHORT"], mkDayBars(day, p, nil)...)
		tr := tradeFor("SHORT", day, p, p[len(p)-1], true)
		tr.ExitPrice = p[len(p)-1]
		ts = append(ts, tr)
	}
	rep, _ := MineBranches(60, ts, bars)
	var rule *BranchRule
	for i := range rep.Rules {
		if rep.Rules[i].State == "S4" {
			rule = &rep.Rules[i]
		}
	}
	if rule == nil || rule.EdgeRub <= 0 {
		t.Fatalf("S4 шорт: правило не подтвердилось: %+v", rule)
	}
}

// TestMineBranchesSkipsNoBars — сделки без минуток считаются пропущенными.
func TestMineBranchesSkipsNoBars(t *testing.T) {
	day := "2026-10-13"
	tr := trades.Trade{Ticker: "NOPE", Qty: 1, EntryPrice: 10, ExitPrice: 10.1,
		EntryTime: day + "T10:00:00+03:00", ExitTime: day + "T10:10:00+03:00"}
	rep, _ := MineBranches(5, []trades.Trade{tr}, nil)
	if rep.Trades != 0 || rep.Skipped != 1 {
		t.Fatalf("ожидались 0 сделок и 1 пропуск, получено %d/%d", rep.Trades, rep.Skipped)
	}
}

// TestBranchStats — t-тест и bootstrap: уверенный плюс значим, шум — нет.
func TestBranchStats(t *testing.T) {
	plus := make([]float64, 50)
	for i := range plus {
		plus[i] = 100 // детерминированный плюс
	}
	if pv := tTestTwoSided(plus); pv >= 0.05 {
		t.Fatalf("константный плюс: p=%.4f, ожидалось < 0.05", pv)
	}
	lo, hi := bootstrapCI(plus)
	if lo <= 0 || hi <= 0 {
		t.Fatalf("bootstrap для константного плюса: [%.2f;%.2f]", lo, hi)
	}
	noise := make([]float64, 60)
	for i := range noise {
		noise[i] = float64(i%2)*2 - 1 // ±1, среднее 0
	}
	if pv := tTestTwoSided(noise); pv < 0.05 {
		t.Fatalf("нулевой шум: p=%.4f, ожидалось ≥ 0.05", pv)
	}
	if pv := tTestTwoSided([]float64{1}); math.IsNaN(pv) || pv > 1 {
		t.Fatalf("мало данных: p=%.4f", pv)
	}
}
