package strategy

import (
	"math"
	"testing"
)

func mkUptrend(n int) []float64 {
	moves := []float64{1.2, -0.6, 1.0, -0.5, 1.1, -0.7}
	p := make([]float64, 0, n)
	x := 100.0
	for i := 0; i < n; i++ {
		x += moves[i%len(moves)]
		p = append(p, x)
	}
	return p
}

func TestCompositeInsufficientData(t *testing.T) {
	c := NewComposite()
	if sig, _ := c.Signal([]float64{1, 2, 3}); sig != Hold {
		t.Fatalf("при малом количестве данных хотим Hold, получили %v", sig)
	}
	if s := c.Score([]float64{1, 2, 3}); s != 0 {
		t.Fatalf("балл при недостатке данных = %v, хотим 0", s)
	}
}

func TestCompositeBulishOnUptrend(t *testing.T) {
	c := NewComposite()
	prices := make([]float64, 0, 80)
	p := 100.0
	for i := 0; i < 80; i++ {
		p += 0.6 // устойчивый рост
		prices = append(prices, p)
	}
	if s := c.Score(prices); s <= 0 {
		t.Fatalf("на растущем рынке хотим положительный балл, получили %v", s)
	}
}

func TestCompositeSignalBuyOnUptrend(t *testing.T) {
	// Восходящий тренд с откатами — композитный балл должен пробить порог покупки.
	moves := []float64{1.2, -0.6, 1.0, -0.5, 1.1, -0.7}
	prices := make([]float64, 0, 80)
	p := 100.0
	for i := 0; i < 80; i++ {
		p += moves[i%len(moves)]
		prices = append(prices, p)
	}
	if sig, _ := NewComposite().Signal(prices); sig != Buy {
		t.Fatalf("на восходящем тренде хотим Buy, получили %v", sig)
	}
}

func TestRecentVol(t *testing.T) {
	if v := RecentVol([]float64{100, 100, 100, 100, 100}); v != 0 {
		t.Fatalf("волатильность константного ряда = %v, хотим 0", v)
	}
	// ряд с шагом 1% должен дать волатильность ~0.01
	p := make([]float64, 0, 20)
	for i := 0; i < 20; i++ {
		p = append(p, 100*math.Pow(1.01, float64(i)))
	}
	if v := RecentVol(p); v < 0.005 || v > 0.02 {
		t.Fatalf("волатильность ряда +1%% = %v, хотим ~0.01", v)
	}
}

func TestScoreVolConfirmsByVolume(t *testing.T) {
	c := NewComposite()
	prices := mkUptrend(80)
	n := len(prices)
	// плоский объём — нейтральное подтверждение
	flat := make([]float64, n)
	for i := range flat {
		flat[i] = 100
	}
	// растущий объём в конце — амплификация
	rising := make([]float64, n)
	for i := range rising {
		rising[i] = 100
	}
	for i := n - 5; i < n; i++ {
		rising[i] = 200
	}
	// падающий объём — ослабление
	falling := make([]float64, n)
	for i := range falling {
		falling[i] = 100
	}
	for i := n - 5; i < n; i++ {
		falling[i] = 30
	}
	sFlat := c.ScoreVol(prices, flat)
	sRise := c.ScoreVol(prices, rising)
	sFall := c.ScoreVol(prices, falling)
	if !(sRise > sFlat && sFlat > sFall) {
		t.Fatalf("ожидали рост объёма усиливает балл: rise=%v flat=%v fall=%v", sRise, sFlat, sFall)
	}
}

func TestCompositeBearishOnDowntrend(t *testing.T) {
	moves := []float64{-1.2, 0.6, -1.0, 0.5, -1.1, 0.7}
	prices := make([]float64, 0, 80)
	p := 100.0
	for i := 0; i < 80; i++ {
		p += moves[i%len(moves)]
		prices = append(prices, p)
	}
	if sig, _ := NewComposite().Signal(prices); sig != Sell {
		t.Fatalf("на нисходящем тренде хотим Sell, получили %v", sig)
	}
}

// TestCompositeCandleAll14 — свечной путь (основной в программе): Composite умеет
// считать по свечам, выдаёт ровно 14 компонентов и среднее по ним; на восходящем
// ряде балл положительный.
func TestCompositeCandleAll14(t *testing.T) {
	c := NewComposite()
	cs := mkCandles(uptrend(120))
	sc := c.ScoreCandles(cs)
	if sc <= 0 {
		t.Fatalf("на растущем рынке композитный балл должен быть > 0, got %v", sc)
	}
	comps := c.ComponentsCandles(cs)
	if len(comps) != 14 {
		t.Fatalf("ожидали 14 компонентов, got %d", len(comps))
	}
	// среднее компонентов совпадает с баллом
	var sum float64
	for _, v := range comps {
		sum += v
	}
	if mean := sum / float64(len(comps)); math.Abs(mean-sc) > 1e-6 {
		t.Fatalf("ScoreCandles должно равняться среднему компонентов: %v vs %v", sc, mean)
	}
}

// TestCompositeNoNaN — балл и вектор компонентов всегда конечны при любой длине
// ряда (иначе JSON веб-интерфейса ломается на NaN, и фронт не получает ответ).
func TestCompositeNoNaN(t *testing.T) {
	c := NewComposite()
	for _, n := range []int{1, 2, 3, 5, 10, 37, 80, 220} {
		cs := mkCandles(uptrend(n))
		if sc := c.ScoreCandles(cs); math.IsNaN(sc) || math.IsInf(sc, 0) {
			t.Fatalf("ScoreCandles неконечное значение для n=%d: %v", n, sc)
		}
		for _, v := range c.ComponentsCandles(cs) {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("компонент неконечное значение для n=%d: %v", n, v)
			}
		}
	}
}

// Кворум (StockHero): сигнал требует согласия минимум MinAgree сильных компонентов;
// иначе даже устойчивый восходящий тренд не даёт Buy при высоком пороге согласия.
func TestQuorumRequiresAgreement(t *testing.T) {
	moves := []float64{1.2, -0.6, 1.0, -0.5, 1.1, -0.7}
	prices := make([]float64, 0, 80)
	p := 100.0
	for i := 0; i < 80; i++ {
		p += moves[i%len(moves)]
		prices = append(prices, p)
	}
	cs := candlesOf(prices)

	// По умолчанию (кворум выключен) — устойчивый Buy.
	c := NewComposite()
	if sig, _ := c.SignalCandles(cs); sig != Buy {
		t.Fatalf("ожидали Buy при выключенном кворуме, получили %v", sig)
	}
	// С жёстким кворумом (должны согласиться ВСЕ компоненты) — сигнал гасится: не все
	// 14 индикаторов дают сильный сигнал в одну сторону.
	strict := NewComposite()
	strict.MinAgree = 14
	if sig, _ := strict.SignalCandles(cs); sig != Hold {
		t.Fatalf("при строгом кворуме ожидали Hold, получили %v", sig)
	}
}

// Вето (StockHero): обязательный компонент должен согласоваться с направлением.
func TestVetoAgreesOnSameTrend(t *testing.T) {
	prices := make([]float64, 0, 80)
	p := 100.0
	for i := 0; i < 80; i++ {
		p += 0.6
		prices = append(prices, p)
	}
	cs := candlesOf(prices)
	c := NewComposite()
	c.Veto = "тренд"
	// На восходящем тренде компонент «тренд» согласен — Buy сохраняется.
	if sig, _ := c.SignalCandles(cs); sig != Buy {
		t.Fatalf("с согласным вето «тренд» ожидали Buy, получили %v", sig)
	}
}

// Неизвестное имя вето игнорируется — поведение как по умолчанию (без паники).
func TestVetoUnknownIgnored(t *testing.T) {
	prices := make([]float64, 0, 80)
	p := 100.0
	for i := 0; i < 80; i++ {
		p += 0.6
		prices = append(prices, p)
	}
	cs := candlesOf(prices)
	c := NewComposite()
	c.Veto = "нет-такого-компонента"
	if sig, _ := c.SignalCandles(cs); sig != Buy {
		t.Fatalf("неизвестное вето не должно менять сигнал, получили %v", sig)
	}
	if len(c.vetoIndices()) != 0 {
		t.Fatalf("vetoIndices неизвестного компонента должен быть пустым")
	}
}

// Много-вето (список через запятую): парсинг и согласие КАЖДОГО обязательного компонента.
func TestVetoList(t *testing.T) {
	// Парсинг списка: "тренд,RSI2" → индексы {0, 13}; одиночное имя → {0}; пусто/неизв. → пусто.
	if idx := NewComposite().vetoIndices(); len(idx) != 0 {
		t.Fatalf("пустое вето должно давать пустой срез, получили %v", idx)
	}
	c := NewComposite()
	c.Veto = "тренд, RSI2" // с пробелами после запятой
	idx := c.vetoIndices()
	if len(idx) != 2 || (idx[0] != 0 && idx[1] != 0) || (idx[0] != 13 && idx[1] != 13) {
		t.Fatalf("vetoIndices \"тренд,RSI2\" ожидали {0,13}, получили %v", idx)
	}
	c2 := NewComposite()
	c2.Veto = "тренд"
	if idx := c2.vetoIndices(); len(idx) != 1 || idx[0] != 0 {
		t.Fatalf("vetoIndices \"тренд\" ожидали {0}, получили %v", idx)
	}

	rising := func() []Candle {
		prices := make([]float64, 0, 80)
		p := 100.0
		for i := 0; i < 80; i++ {
			p += 0.6
			prices = append(prices, p)
		}
		return candlesOf(prices)
	}
	falling := func() []Candle {
		prices := make([]float64, 0, 80)
		p := 100.0
		for i := 0; i < 80; i++ {
			p -= 0.6
			prices = append(prices, p)
		}
		return candlesOf(prices)
	}
	// Оба компонента списка согласны на своих рядах (тренд и RSI совпадают): восходящий
	// → Buy, нисходящий → Sell. RSI2 не подходит для согласия — он =0 на чистых трендах
	// (это осциллятор, для него отдельное защитное вето OscVeto).
	cb := NewComposite()
	cb.Veto = "тренд,RSI"
	if sig, _ := cb.SignalCandles(rising()); sig != Buy {
		t.Fatalf("на восходящем ряду с вето «тренд,RSI» ожидали Buy, получили %v", sig)
	}
	cf := NewComposite()
	cf.Veto = "тренд,RSI"
	if sig, _ := cf.SignalCandles(falling()); sig != Sell {
		t.Fatalf("на нисходящем ряду с вето «тренд,RSI» ожидали Sell, получили %v", sig)
	}
}

// Защитное вето осциллятора (OscVeto): не требует согласия с направлением, а БЛОКИРУЕТ
// вход, когда осциллятор сильно против. На чистом восходящем ряду RSI2=0.0 — нейтрален:
// не должен препятствовать покупке. На дне падения (перепроданность) покупку-отскок от
// короткого RSI лучше оставить — проверяем, что нейтральный/согласный осциллятор не мешает.
func TestOscVetoNeutralDoesNotBlock(t *testing.T) {
	prices := make([]float64, 0, 80)
	p := 100.0
	for i := 0; i < 80; i++ {
		p += 0.6
		prices = append(prices, p)
	}
	cs := candlesOf(prices)
	c := NewComposite()
	c.OscVeto = "RSI2"
	c.OscVetoThr = 0.6
	if sig, _ := c.SignalCandles(cs); sig != Buy {
		t.Fatalf("нейтральный RSI2=0 на восходящем тренде не должен блокировать Buy, получили %v", sig)
	}
}

// Описывает реальный сбой SBER: общий бычий тренд даёт Buy, но осциллятор перекупленности
// (здесь Bol = возврат к среднему) глубоко против направления (сильно ниже порога).
// Защитное вето osc-veto должно погасить покупку → Hold. На чистом восходящем ряду Bol
// действительно −0.82 (цена далеко над верхней полосой — перекупленность), тренд +1.0.
func TestOscVetoBlocksOverheat(t *testing.T) {
	prices := make([]float64, 0, 80)
	p := 100.0
	for i := 0; i < 80; i++ {
		p += 0.6
		prices = append(prices, p)
	}
	cs := candlesOf(prices)
	plain := NewComposite()
	psig, preason := plain.SignalCandles(cs)
	if psig != Buy {
		t.Fatalf("ожидали, что без вето ряд даёт Buy (сценарий перекупленности), получили %v (%s)", psig, preason)
	}
	c := NewComposite()
	c.OscVeto = "бол"
	c.OscVetoThr = 0.5
	sig, reason := c.SignalCandles(cs)
	if sig != Hold {
		t.Fatalf("при перекупленности Bol защитное вето должно блокировать Buy, получили %v (%s)", sig, reason)
	}
}

// candlesOf строит свечные ряды из цен закрытия.
func candlesOf(prices []float64) []Candle {
	cs := make([]Candle, len(prices))
	for i, pr := range prices {
		cs[i] = Candle{High: pr, Low: pr, Close: pr, Volume: 100}
	}
	return cs
}
