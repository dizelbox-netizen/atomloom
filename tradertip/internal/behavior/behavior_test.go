package behavior

// Тесты поведенческого слоя: распознавание характера (моментум/реверс), гейты
// стабильности (нестабильный эффект — правило не живёт), prior'ы (гэп, серия,
// просадка) и roundtrip файла.

import (
	"math"
	"testing"
	"time"
)

// mkBars — синтетические дневные бары из последовательности дневных доходностей.
func mkBars(rets []float64) []Bar {
	t0 := time.Date(2016, 10, 3, 0, 0, 0, 0, time.UTC)
	p := 100.0
	bars := make([]Bar, 0, len(rets)+1)
	bars = append(bars, Bar{Date: t0, Open: p, High: p, Low: p, Close: p, Volume: 1000})
	for i, r := range rets {
		np := p * (1 + r)
		bars = append(bars, Bar{
			Date: t0.AddDate(0, 0, i+1), Open: p, High: math.Max(p, np) * 1.001,
			Low: math.Min(p, np) * 0.99, Close: np, Volume: 1000,
		})
		p = np
	}
	return bars
}

// TestStudyMomentumVsRevert — характер различает продолжающие и разворачивающие серии.
func TestStudyMomentumVsRevert(t *testing.T) {
	// Моментум: после роста — рост (+1%), после падения — падение (−0.5%).
	mret := make([]float64, 300)
	prev := 0.01
	for i := range mret {
		if prev > 0 {
			mret[i] = 0.01
		} else {
			mret[i] = -0.005
		}
		prev = mret[i]
	}
	sb := Study("MOM", mkBars(mret))
	if sb == nil || sb.Character != "моментум" {
		t.Fatalf("моментум-синтетика: характер %q", sb.Character)
	}
	// Реверс: серии разворачиваются (паттерн «2 вверх, 2 вниз» — серии ровно по 2).
	rret := make([]float64, 600)
	for i := range rret {
		if (i/2)%2 == 0 {
			rret[i] = 0.008
		} else {
			rret[i] = -0.008
		}
	}
	sb = Study("REV", mkBars(rret))
	if sb == nil || sb.Character != "реверс" {
		t.Fatalf("реверс-синтетика: характер %q", sb.Character)
	}
}

// TestStudyNoisySeriesNoRules — шумной серии правила не выдаются (гейты).
func TestStudyNoisySeriesNoRules(t *testing.T) {
	nret := make([]float64, 300)
	prev := 0.01
	for i := range nret {
		// чередование с редкими пробоями: продолжение ≈ 50%
		if prev > 0 {
			nret[i] = -0.008
		} else {
			nret[i] = 0.008
		}
		if i%7 == 0 { // шум: две одинаковые подряд каждые 7 дней
			nret[i] = prev
		}
		prev = nret[i]
	}
	sb := Study("NOISE", mkBars(nret))
	if sb == nil {
		t.Fatal("профиль должен быть построен")
	}
	for _, st := range sb.StreakUp {
		if st.K >= 2 && st.Continue >= 0.56 && st.Stable {
			t.Fatalf("у шумной серии не должно быть устойчивого продолжения: %+v", st)
		}
	}
}

// TestPriorStreakVetoShort — устойчивое продолжение серии вверх: вето шорта
// (продавать устойчиво растущую бумагу запрещено) и ужесточение min-score.
func TestPriorStreakVetoShort(t *testing.T) {
	// Блоки: 5 дней роста +1%, 1 день падения −1% → серии вверх длиной 3-5
	// продолжаются в 2/3 случаев, знак эффекта стабилен по третям.
	up := make([]float64, 600)
	for i := range up {
		if i%6 == 5 {
			up[i] = -0.01
		} else {
			up[i] = 0.01
		}
	}
	sb := Study("UP", mkBars(up))
	if sb == nil || sb.Character != "моментум" {
		t.Fatalf("блоки роста должны давать моментум: %+v", sb)
	}
	p := sb.Prior(DayCtx{Streak: 3})
	if !p.VetoShort || p.Why == "" {
		t.Fatalf("ожидалось вето шорта при устойчивой серии вверх: %+v", p)
	}
	if p.MinScoreAdd <= 0 {
		t.Fatalf("ожидалось ужесточение min-score: %+v", p)
	}
	// Зеркало: блоки падения — вето лонга при серии вниз.
	dn := make([]float64, 600)
	for i := range dn {
		if i%6 == 5 {
			dn[i] = 0.01
		} else {
			dn[i] = -0.01
		}
	}
	sb = Study("DN", mkBars(dn))
	if p = sb.Prior(DayCtx{Streak: -3}); !p.VetoLong {
		t.Fatalf("зеркало серии вниз: %+v", p)
	}
}

// TestPriorGapFade — систематический сбив гэпов вверх даёт ужесточение и вето.
func TestPriorGapFade(t *testing.T) {
	// 300 дней: каждый второй день — гэп +0.8% с закрытием −0.8% от открытия
	// (сбив); прочие — плоские. Серии нейтральны.
	var bars []Bar
	t0 := time.Date(2016, 10, 3, 0, 0, 0, 0, time.UTC)
	p := 100.0
	for i := 0; i < 300; i++ {
		var o, c float64
		if i%2 == 1 {
			o = p * 1.008
			c = o * 0.992
		} else {
			o = p
			c = p * 1.001
		}
		bars = append(bars, Bar{Date: t0.AddDate(0, 0, i), Open: o, High: math.Max(o, c) * 1.001, Low: math.Min(o, c) * 0.999, Close: c, Volume: 1000})
		p = c
	}
	sb := Study("GAP", bars)
	gap := sb.Prior(DayCtx{GapPct: 0.8}) // корзина 0.3..1 — гэп +0.8%
	if gap.MinScoreAdd <= 0 || gap.Why == "" {
		t.Fatalf("ожидалось ужесточение по сбиву гэпа: %+v", gap)
	}
	// Незначительный гэп в «спокойной» корзине — prior нейтрален (нет данных/эффекта).
	if quiet := sb.Prior(DayCtx{GapPct: -0.15}); quiet.MinScoreAdd != 0 || quiet.VetoLong || quiet.VetoShort {
		t.Fatalf("центральная корзина не должна давать prior: %+v", quiet)
	}
}

// TestPriorDrawdownVeto — бумага в глубокой просадке без отскока: вето лонга.
func TestPriorDrawdownVetoLong(t *testing.T) {
	// 30 дней падения −1.2% (просадка >20%), затем ещё 300 дней медленного
	// сползания на уровне просадки (все 5-д форварды отрицательные).
	rets := make([]float64, 400)
	for i := range rets {
		rets[i] = -0.012
	}
	sb := Study("DD", mkBars(rets))
	p := sb.Prior(DayCtx{DDPct: 30})
	if !p.VetoLong || p.Why == "" {
		t.Fatalf("глубокая просадка с продолжением падения: ожидалось вето лонга, %+v", p)
	}
	if p.VetoShort {
		t.Fatalf("шорт в продолжающемся падении не должен запрещаться: %+v", p)
	}
}

// TestSaveLoad — roundtrip файла правил.
func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	sb := Study("MOM", mkBars(func() []float64 {
		r := make([]float64, 300)
		for i := range r {
			if i%3 == 2 {
				r[i] = -0.01
			} else {
				r[i] = 0.01
			}
		}
		return r
	}()))
	if sb == nil {
		t.Fatal("nil профиль")
	}
	if err := Save(dir, &File{Schema: Schema, Built: time.Now(), Tickers: map[string]*StockBehavior{"MOM": sb}}); err != nil {
		t.Fatal(err)
	}
	f := Load(dir)
	if f == nil || f.Tickers["MOM"] == nil || f.Tickers["MOM"].Character != sb.Character {
		t.Fatalf("roundtrip не удался: %+v", f)
	}
	if Load(t.TempDir()) != nil {
		t.Fatal("пустой каталог — nil")
	}
}
