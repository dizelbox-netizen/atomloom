package edge

// Тесты диагностики эджа (фаза 1): статистика, вердикты по порогам,
// сбор точек на синтетических свечах, разбивки, рендер отчёта.

import (
	"math"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func TestStatOfBasic(t *testing.T) {
	st := statOf([]float64{1, -1, 2, -2, 3})
	if st.N != 5 || st.Wins != 3 {
		t.Fatalf("статистика неверна: %+v", st)
	}
	if st.Mean < 0.59 || st.Mean > 0.61 {
		t.Fatalf("среднее %.3f != 0.6", st.Mean)
	}
	if st.Pct < 59 || st.Pct > 61 {
		t.Fatalf("доля+ %.1f != 60", st.Pct)
	}
	// Пустая выборка — нули без паники.
	if zero := statOf(nil); zero.N != 0 || zero.T != 0 {
		t.Fatalf("пустая выборка: %+v", zero)
	}
}

func TestVerdictThresholds(t *testing.T) {
	c := Costs{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005}
	mk := func(mean float64, n int) []Point {
		var pts []Point
		for i := 0; i < n; i++ {
			// Горизонты 1ч/6ч = NaN (нет баров) — строка одна, по EOD.
			pts = append(pts, Point{Ticker: "SBER", Day: "2026-10-01", Strat: "тест", Dir: 1,
				Fwd1h: math.NaN(), Fwd6h: math.NaN(), FwdEOD: mean})
		}
		return pts
	}
	// Мёртв: эдж 0.05%.
	rep := BuildFromSignals(mk(0.05, 100), c)
	if len(rep.Rows) != 1 || rep.Rows[0].Verdict != "мёртв" {
		t.Fatalf("эдж 0.05%% должен быть «мёртв»: %+v", rep.Rows)
	}
	// На грани: 0.2%.
	rep = BuildFromSignals(mk(0.2, 100), c)
	if rep.Rows[0].Verdict != "на грани (только пассивный вход)" {
		t.Fatalf("эдж 0.2%% должен быть «на грани»: %s", rep.Rows[0].Verdict)
	}
	// Живой: 0.5%.
	rep = BuildFromSignals(mk(0.5, 100), c)
	if rep.Rows[0].Verdict != "живой" {
		t.Fatalf("эдж 0.5%% должен быть «живой»: %s", rep.Rows[0].Verdict)
	}
	// Нетто = брутто − издержки; проверяем арифметику нетто-вердикта.
	want := 0.5 - rep.CostAggr
	if math.Abs(rep.Rows[0].NetAggr-want) > 1e-9 {
		t.Fatalf("нетто агрессивного %+.3f != брутто 0.5 − издержки %.2f = %+.3f", rep.Rows[0].NetAggr, rep.CostAggr, want)
	}
	// Общий вердикт «все мёртвы».
	rep = BuildFromSignals(mk(0.05, 100), c)
	if !strings.Contains(rep.Verdict, "ВСЕ стратегии мёртвы") {
		t.Fatalf("общий вердикт неверен: %s", rep.Verdict)
	}
}

func TestSELLInversionAndHorizons(t *testing.T) {
	// Линейный рост цены: BUY должен давать положительные форварды,
	// SELL — те же по модулю с обратным знаком.
	var cs []moex.Candle
	base := time.Date(2026, 10, 1, 10, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	for i := 0; i < 200; i++ {
		cs = append(cs, moex.Candle{Begin: base.Add(time.Duration(i*5) * time.Minute),
			Open: 100, High: 100, Low: 100, Close: 100 + float64(i)*0.1, Volume: 1000})
	}
	pts := CollectStock(StockInput{Ticker: "SBER", Candles: cs}, 5, 0)
	if len(pts) == 0 {
		t.Fatal("точек нет")
	}
	buyOK := false
	// CollectStock использует реальный набор стратегий: проверяем инверсию —
	// все BUY имеют Fwd>0, все SELL Fwd<0.
	for _, p := range pts {
		if math.IsNaN(p.FwdEOD) {
			continue
		}
		if p.Dir > 0 && p.FwdEOD <= 0 {
			t.Fatalf("BUY на растущем ряде с отрицательным EOD-форвардом: %+v", p)
		}
		if p.Dir < 0 && p.FwdEOD >= 0 {
			t.Fatalf("SELL на растущем ряде с положительным EOD-форвардом: %+v", p)
		}
		if p.Dir > 0 {
			buyOK = true
		}
	}
	if !buyOK {
		t.Fatal("нет точек BUY на растущем ряде — набор не оценивается")
	}
	// Час входа заполнен по МСК.
	if pts[0].Min == 0 && pts[0].Day == "" {
		t.Fatal("контекст точки не заполнен")
	}
}

func TestResampleMinutes(t *testing.T) {
	base := time.Date(2026, 10, 1, 10, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	var ms []moex.Candle
	for i := 0; i < 10; i++ {
		ms = append(ms, moex.Candle{Begin: base.Add(time.Duration(i) * time.Minute),
			Open: 1, High: 2, Low: 0.5, Close: float64(i), Volume: 1})
	}
	out := ResampleMinutes(ms, 5)
	if len(out) != 2 {
		t.Fatalf("резэмплинг 10 минут в 5-м должен дать 2 свечи, получено %d", len(out))
	}
	if out[0].Close != 4 || out[1].Close != 9 {
		t.Fatalf("закрытия бакетов неверны: %v, %v", out[0].Close, out[1].Close)
	}
	if out[0].Volume != 5 {
		t.Fatalf("объём бакета %d != 5", out[0].Volume)
	}
}

func TestRenderMarkdownContainsTable(t *testing.T) {
	c := Costs{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005}
	var pts []Point
	for i := 0; i < 50; i++ {
		pts = append(pts, Point{Ticker: "GAZP", Day: "2026-10-01", Min: 600 + i%300, Strat: "канал", Dir: 1, Fwd1h: 0.1, Fwd6h: 0.2, FwdEOD: 0.05, RVOL: 1.2})
	}
	rep := BuildFromSignals(pts, c)
	md := RenderMarkdown(rep)
	for _, need := range []string{"# EDGE.md", "| Стратегия | Горизонт |", "канал", "мёртв", "Общий вердикт"} {
		if !strings.Contains(md, need) {
			t.Fatalf("в EDGE.md нет «%s»", need)
		}
	}
}

func TestTradePointsOfGrossNet(t *testing.T) {
	tp, _ := TradePointsOf(nil)
	if len(tp) != 0 {
		t.Fatal("из пустого списка сделок точки быть не должны")
	}
}

func TestExecAnalysis(t *testing.T) {
	c := Costs{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005}
	// BUY с нулевым форвардом: пассивный вход дешевле на полспреда — если
	// лимитка исполняется, пассивный вход выгоднее ровно на разницу издержек.
	mk := func(fill bool) Point {
		p := Point{Ticker: "SBER", Day: "2026-10-01", Strat: "тест", Dir: 1,
			Price: 100, Fwd1h: math.NaN(), Fwd6h: math.NaN(), FwdEOD: 0.0,
			NextLow: 101, NextHigh: 101}
		if fill {
			p.NextLow = 99.7 // касание лимита 100×(1−0.0005)=99.95
		}
		return p
	}
	var pts []Point
	for i := 0; i < 50; i++ {
		pts = append(pts, mk(true), mk(false))
	}
	rep := AnalyzeExec(pts, c)
	if rep.Total.FillRate != 50 {
		t.Fatalf("филл-рейт %.0f != 50%%", rep.Total.FillRate)
	}
	if rep.Total.NetPass <= rep.Total.NetAggr {
		t.Fatalf("при нулевом форварде пассивный вход должен быть выгоднее: pass %+.3f vs aggr %+.3f", rep.Total.NetPass, rep.Total.NetAggr)
	}
	// Неисполненные с большим положительным форвардом — упущенная выгода
	// дороже экономии: агрессивный вход выгоднее.
	var pts2 []Point
	for i := 0; i < 50; i++ {
		p := mk(false)
		p.FwdEOD = 1.0 // упущен 1%
		pts2 = append(pts2, p)
	}
	rep2 := AnalyzeExec(pts2, c)
	if rep2.Total.NetAggr <= rep2.Total.NetPass {
		t.Fatalf("упущенные сделки дороже экономии: aggr %+.3f vs pass %+.3f", rep2.Total.NetAggr, rep2.Total.NetPass)
	}
	// Инверсия для SELL: лимитка выше цены, исполнение по NextHigh.
	ps := Point{Ticker: "SBER", Day: "2026-10-01", Strat: "тест", Dir: -1,
		Price: 100, FwdEOD: 0, NextLow: 100.1, NextHigh: 100.1}
	if !limitFilled(ps, c.SpreadPct) {
		t.Fatal("SELL-лимитка 100.05 при NextHigh 100.1 должна исполниться")
	}
}
