package strategy

import (
	"testing"
)

// mkCandles строит свечи из цен закрытия с широкими High/Low вокруг Close.
func mkCandles(prices []float64) []Candle {
	out := make([]Candle, len(prices))
	for i, p := range prices {
		out[i] = Candle{High: p + 1, Low: p - 1, Close: p, Volume: 100_000}
	}
	return out
}

// uptrend строит устойчиво растущий ряд цен закрытия.
func uptrend(n int) []float64 {
	moves := []float64{1.2, -0.6, 1.0, -0.5, 1.1, -0.7}
	p := make([]float64, 0, n)
	x := 100.0
	for i := 0; i < n; i++ {
		x += moves[i%len(moves)]
		p = append(p, x)
	}
	return p
}

// downtrend строит устойчиво падающий ряд цен закрытия.
func downtrend(n int) []float64 {
	moves := []float64{-1.2, 0.6, -1.0, 0.5, -1.1, 0.7}
	p := make([]float64, 0, n)
	x := 200.0
	for i := 0; i < n; i++ {
		x += moves[i%len(moves)]
		p = append(p, x)
	}
	return p
}

// достаточно свечей? Одноимённые проверки сигнала прежде всего убеждаются в
// наличии данных (иначе Hold из-за «недостаточно данных» маскирует логику).

func TestEvaluateLegacyIndicator(t *testing.T) {
	// Легаси-стратегия (ряд цен) через Evaluate работает по Close и даёт балл по знаку.
	ind := &Combined{Fast: 9, Slow: 21, RSI: 14}
	sig, _, score := Evaluate(ind, mkCandles(uptrend(60)))
	if sig != Buy {
		t.Fatalf("на восходящем тренде Combined хочет Buy, получили %v", sig)
	}
	if score != 1 {
		t.Fatalf("балл чистой сигнальной стратегии на Buy должен быть 1, got %v", score)
	}
}

func TestEvaluateCandleScored(t *testing.T) {
	// Свечная стратегия работает напрямую на свечах.
	ind := NewCCI()
	_, _, score := Evaluate(ind, mkCandles(uptrend(40)))
	if score <= 0 {
		t.Fatalf("CCI на растущем рынке должен быть положительным, got %v", score)
	}
}

func TestStochRSI(t *testing.T) {
	s := NewStochRSI()
	if sig, _ := s.SignalCandles(mkCandles(uptrend(5))); sig != Hold {
		t.Fatalf("мало данных → Hold, got %v", sig)
	}
	// На устойчивом росте стохастик RSI выше нейтрали → положительный балл.
	if sc := s.ScoreCandles(mkCandles(uptrend(40))); sc <= 0 {
		t.Fatalf("на растущем рынке балл StochRSI должен быть > 0, got %v", sc)
	}
	// На устойчивом падении — отрицательный.
	if sc := s.ScoreCandles(mkCandles(downtrend(40))); sc >= 0 {
		t.Fatalf("на падающем рынке балл StochRSI должен быть < 0, got %v", sc)
	}
}

func TestCCI(t *testing.T) {
	s := NewCCI()
	if sig, _ := s.SignalCandles(mkCandles(uptrend(3))); sig != Hold {
		t.Fatalf("мало данных → Hold, got %v", sig)
	}
	if sc := s.ScoreCandles(mkCandles(uptrend(40))); sc <= 0 {
		t.Fatalf("CCI на росте должен быть > 0, got %v", sc)
	}
}

func TestADX(t *testing.T) {
	s := NewADX()
	if sig, _ := s.SignalCandles(mkCandles(uptrend(5))); sig != Hold {
		t.Fatalf("мало данных → Hold, got %v", sig)
	}
	// Устойчивый выраженный рост даёт сильный ADX с +DI над −DI → Buy.
	if sig, _ := s.SignalCandles(mkCandles(uptrend(80))); sig != Buy {
		t.Fatalf("на сильном восходящем тренде хотим Buy, got %v", sig)
	}
}

func TestSupertrend(t *testing.T) {
	s := NewSupertrend()
	if sig, _ := s.SignalCandles(mkCandles(uptrend(5))); sig != Hold {
		t.Fatalf("мало данных → Hold, got %v", sig)
	}
	// Устойчивый рост → восходящий тренд (положительный балл).
	if sc := s.ScoreCandles(mkCandles(uptrend(40))); sc <= 0 {
		t.Fatalf("на растущем рынке балл Supertrend должен быть > 0, got %v", sc)
	}
	// Устойчивое падение → нисходящий тренд (отрицательный балл).
	if sc := s.ScoreCandles(mkCandles(downtrend(40))); sc >= 0 {
		t.Fatalf("на падающем рынке балл Supertrend должен быть < 0, got %v", sc)
	}
}

func TestDonchian(t *testing.T) {
	s := NewDonchian()
	if sig, _ := s.SignalCandles(mkCandles(uptrend(3))); sig != Hold {
		t.Fatalf("мало данных → Hold, got %v", sig)
	}
	// Боковик, затем последний бар резко выше максимума канала → пробой вверх → Buy.
	var prices []float64
	for i := 0; i < 30; i++ {
		prices = append(prices, 100)
	}
	prices = append(prices, 110) // резкий пробой максимума (High максимума = 101)
	if sig, _ := s.SignalCandles(mkCandles(prices)); sig != Buy {
		t.Fatalf("пробой канала вверх → Buy, got %v", sig)
	}
}

func TestSAR(t *testing.T) {
	s := NewSAR()
	if sig, _ := s.SignalCandles(mkCandles(uptrend(2))); sig != Hold {
		t.Fatalf("мало данных → Hold, got %v", sig)
	}
	// Устойчивый рост: цена выше SAR → положительный балл (бычий).
	if sc := s.ScoreCandles(mkCandles(uptrend(60))); sc <= 0 {
		t.Fatalf("при цене над SAR балл должен быть > 0, got %v", sc)
	}
}

func TestIchimoku(t *testing.T) {
	s := NewIchimoku()
	if sig, _ := s.SignalCandles(mkCandles(uptrend(3))); sig != Hold {
		t.Fatalf("мало данных → Hold, got %v", sig)
	}
	// Затяжной устойчивый рост: цена над облаком, тенкан над киджуном → Buy.
	if sig, _ := s.SignalCandles(mkCandles(uptrend(120))); sig != Buy {
		t.Fatalf("на устойчивом росте хотим Buy, got %v", sig)
	}
}

func TestRSI2(t *testing.T) {
	s := NewRSI2()
	if sig, _ := s.SignalCandles(mkCandles(uptrend(3))); sig != Hold {
		t.Fatalf("мало данных → Hold, got %v", sig)
	}
	// На ровном устойчивом росте RSI(2) не должен давать ложного Sell.
	if sig, _ := s.SignalCandles(mkCandles(uptrend(220))); sig == Sell {
		t.Fatalf("на устойчивом росте не должно быть Sell, got %v", sig)
	}
}
