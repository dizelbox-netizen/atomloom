package strategy

// Файл breakout_test.go — тесты трёхшагового мультитаймфреймового «пробоя-ретеста»
// (EvaluateMTF): дневной диапазон (вчерашние High/Low) → закрытие 15-м за границей →
// ретест 5-м с разворотной свечой. Данные — детерминированные синтетические.
//
// Тесты не ходят в сеть и не зависят от времени суток.

import "testing"

// flat5 возвращает m5 из constant-баров (малый постоянный ATR) + заключительную свечу.
// Необходимо >=15 баров, чтобы ATR(14) не был NaN.
func flat5(last Candle) []Candle {
	m5 := make([]Candle, 0, 16)
	for i := 0; i < 15; i++ {
		m5 = append(m5, Candle{High: 110, Low: 109, Close: 109.5, Volume: 100})
	}
	return append(m5, last)
}

// Молот на ретесте дневного пробоя вверх → Buy.
func TestBreakoutMTFHammerBuy(t *testing.T) {
	mtf := MTFCandles{
		Daily: []Candle{{High: 110, Low: 100, Close: 105}},
		M15:   []Candle{{High: 109, Low: 101, Close: 108}, {High: 113, Low: 109, Close: 111}}, // 111 > 110
		M5:    flat5(Candle{High: 112, Low: 109, Close: 111.5}),                               // молот: низкая тень, закрытие у верха
	}
	r := (breakout{}).EvaluateMTF(mtf)
	if r.Signal != Buy || !r.Fired {
		t.Fatalf("ожидали Buy (молот на ретесте), got %v fired=%v detail=%q", r.Signal, r.Fired, r.Detail)
	}
	if r.Score <= 0 {
		t.Fatalf("балл должен быть положительным, got %v", r.Score)
	}
}

// Падающая звезда на ретесте дневного пробоя вниз → Sell.
func TestBreakoutMTFShootingStarSell(t *testing.T) {
	mtf := MTFCandles{
		Daily: []Candle{{High: 110, Low: 100, Close: 105}},
		M15:   []Candle{{High: 102, Low: 100, Close: 101}, {High: 101, Low: 98, Close: 99}}, // 99 < 100
		M5:    flat5(Candle{High: 101, Low: 98, Close: 98.5}),                               // падающая звезда: высокая тень, закрытие у низа
	}
	r := (breakout{}).EvaluateMTF(mtf)
	if r.Signal != Sell || !r.Fired {
		t.Fatalf("ожидали Sell (падающая звезда на ретесте), got %v fired=%v detail=%q", r.Signal, r.Fired, r.Detail)
	}
	if r.Score >= 0 {
		t.Fatalf("балл должен быть отрицательным, got %v", r.Score)
	}
}

// Бычье поглощение (аппроксимация: бар поглощает предыдущий и закрывается выше) → Buy.
func TestBreakoutMTFBullishEngulfBuy(t *testing.T) {
	mtf := MTFCandles{
		Daily: []Candle{{High: 110, Low: 100, Close: 105}},
		M15:   []Candle{{High: 109, Low: 101, Close: 108}, {High: 113, Low: 109, Close: 111}},
		// последний бар поглощает предыдущий {High:109,Low:107,Close:108} и закрывается выше.
		M5: append(flat5(Candle{High: 108, Low: 106, Close: 107}), Candle{High: 110, Low: 106, Close: 109.9, Volume: 100}),
	}
	r := (breakout{}).EvaluateMTF(mtf)
	if r.Signal != Buy || !r.Fired {
		t.Fatalf("ожидали Buy (бычье поглощение), got %v fired=%v detail=%q", r.Signal, r.Fired, r.Detail)
	}
}

// Шаг 2 не выполнен: 15-м НЕ закрылся за границей дневного диапазона → Hold.
func TestBreakoutMTFNoCloseBeyondHold(t *testing.T) {
	mtf := MTFCandles{
		Daily: []Candle{{High: 110, Low: 100, Close: 105}},
		M15:   []Candle{{High: 109, Low: 101, Close: 108}, {High: 109, Low: 103, Close: 105}}, // внутри диапазона
		M5:    flat5(Candle{High: 112, Low: 109, Close: 111.5}),
	}
	r := (breakout{}).EvaluateMTF(mtf)
	if r.Signal != Hold {
		t.Fatalf("без закрытия 15-м за границей сигнала быть не должно, got %v", r.Signal)
	}
}

// Шаг 3 не выполнен: 15-м закрылся за границей, но на 5-м нет разворотной свечи → Hold.
func TestBreakoutMTFNoReversalHold(t *testing.T) {
	mtf := MTFCandles{
		Daily: []Candle{{High: 110, Low: 100, Close: 105}},
		M15:   []Candle{{High: 109, Low: 101, Close: 108}, {High: 113, Low: 109, Close: 111}},
		// ретест уровня есть (Low 109.5 <= 110.25), но свеча «доджи» — не молот и не поглощение.
		M5: flat5(Candle{High: 110, Low: 109.5, Close: 109.8}),
	}
	r := (breakout{}).EvaluateMTF(mtf)
	if r.Signal != Hold {
		t.Fatalf("без разворотной свечи сигнала быть не должно, got %v", r.Signal)
	}
}

// Выключенная стратегия (Disabled=true — вне 30-минутного окна сессии) всегда Hold,
// даже при полноценном трёхшаговом сетапе.
func TestBreakoutMTFDisabledHold(t *testing.T) {
	mtf := MTFCandles{
		Daily: []Candle{{High: 110, Low: 100, Close: 105}},
		M15:   []Candle{{High: 109, Low: 101, Close: 108}, {High: 113, Low: 109, Close: 111}},
		M5:    flat5(Candle{High: 112, Low: 109, Close: 111.5}),
	}
	if r := (breakout{Disabled: true}).EvaluateMTF(mtf); r.Signal != Hold {
		t.Fatalf("выключенный пробой должен давать Hold, got %v", r.Signal)
	}
	if r := (breakout{Disabled: true}).Evaluate(mtf.M5); r.Signal != Hold {
		t.Fatalf("выключенный однотаймфреймовый пробой должен давать Hold, got %v", r.Signal)
	}
}

// Медивежье поглощение на ретесте пробоя вниз → Sell.
func TestBreakoutMTFBearishEngulfSell(t *testing.T) {
	mtf := MTFCandles{
		Daily: []Candle{{High: 110, Low: 100, Close: 105}},
		M15:   []Candle{{High: 102, Low: 100, Close: 101}, {High: 101, Low: 98, Close: 99}},
		// последний бар поглощает предыдущий {High:102,Low:100,Close:101} и закрывается ниже.
		M5: append(flat5(Candle{High: 101, Low: 100, Close: 100.5}), Candle{High: 102, Low: 99, Close: 99.5, Volume: 100}),
	}
	r := (breakout{}).EvaluateMTF(mtf)
	if r.Signal != Sell || !r.Fired {
		t.Fatalf("ожидали Sell (медвежье поглощение), got %v fired=%v detail=%q", r.Signal, r.Fired, r.Detail)
	}
}
