package strategy

import (
	"math"
	"testing"
)

func TestSMA(t *testing.T) {
	prices := []float64{1, 2, 3, 4, 5}
	if got := SMA(prices, 3); got != 4 {
		t.Fatalf("SMA(3) = %v, want 4", got)
	}
	if got := SMA(prices, 5); got != 3 {
		t.Fatalf("SMA(5) = %v, want 3", got)
	}
	if got := SMA(prices, 6); !math.IsNaN(got) {
		t.Fatalf("SMA(6) = %v, want NaN", got)
	}
	if got := SMA(prices, 0); !math.IsNaN(got) {
		t.Fatalf("SMA(0) = %v, want NaN", got)
	}
}

func TestRSI(t *testing.T) {
	// Ряд из одних падений → RSI должен быть близок к 0.
	falling := []float64{10, 9, 8, 7, 6, 5, 4, 3}
	if got := RSI(falling, 4); got >= 5 {
		t.Fatalf("RSI(падения) = %v, хотим ~0", got)
	}
	// Ряд из одних ростов → RSI должен быть 100.
	rising := []float64{1, 2, 3, 4, 5, 6}
	if got := RSI(rising, 4); got != 100 {
		t.Fatalf("RSI(росты) = %v, хотим 100", got)
	}
	if got := RSI(rising, 0); !math.IsNaN(got) {
		t.Fatalf("RSI(0) = %v, хотим NaN", got)
	}
}

func TestCombinedInsufficientData(t *testing.T) {
	c := NewCombined()
	if sig, _ := c.Signal([]float64{1, 2, 3}); sig != Hold {
		t.Fatalf("при малом количестве данных хотим Hold, получили %v", sig)
	}
}

func TestCombinedBuy(t *testing.T) {
	// «Пилообразный» восходящий тренд: цена в среднем растёт (быстрая SMA выше
	// медленной, цена выше быстрой), но с частыми откатами, чтобы RSI был
	// умеренным (<70), а не в зоне перекупленности.
	moves := []float64{1.2, -0.6, 1.0, -0.5, 1.1, -0.7}
	prices := make([]float64, 0, 60)
	p := 100.0
	for i := 0; i < 60; i++ {
		p += moves[i%len(moves)]
		prices = append(prices, p)
	}
	sig, reason := NewCombined().Signal(prices)
	if sig != Buy {
		t.Fatalf("хотим Buy, получили %v (%s)", sig, reason)
	}
}

func TestEMA(t *testing.T) {
	prices := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	ema := EMA(prices, 3)
	// Начальное значение — среднее первых трёх: (1+2+3)/3 = 2.
	if ema[2] != 2 {
		t.Fatalf("EMA[2] = %v, хотим 2", ema[2])
	}
	// Рост цены → последнее EMA больше начального и между ценой и средним.
	if ema[len(ema)-1] <= 2 || ema[len(ema)-1] >= 12 {
		t.Fatalf("последнее EMA вне ожидаемого диапазона: %v", ema[len(ema)-1])
	}
}

func TestMACDLine(t *testing.T) {
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = float64(i) // монотонный рост
	}
	line := MACDLine(prices, 12, 26)
	if len(line) != len(prices) {
		t.Fatalf("длина %d, хотим %d", len(line), len(prices))
	}
	// При ускоряющемся росте быстрая EMA выше медленной → MACD положительный.
	if line[len(line)-1] <= 0 {
		t.Fatalf("MACD на растущем рынке = %v, хотим > 0", line[len(line)-1])
	}
}

func TestBollingerBands(t *testing.T) {
	// Постоянный ряд → стандартное отклонение 0, все полосы равны среднему.
	constant := make([]float64, 30)
	for i := range constant {
		constant[i] = 100
	}
	mid, upper, lower := BollingerBands(constant, 20, 2, 29)
	if mid != 100 || upper != 100 || lower != 100 {
		t.Fatalf("полосы на постоянном ряду = %.2f/%.2f/%.2f, хотим 100/100/100", mid, upper, lower)
	}
	// Широкий разброс → верхняя больше нижней.
	volatile := []float64{1, 100, 2, 98, 3, 97, 4, 96, 5, 95, 6, 94, 7, 93, 8, 92, 9, 91, 10, 90}
	mid, upper, lower = BollingerBands(volatile, 10, 2, 19)
	if !(upper > mid && mid > lower) {
		t.Fatalf("полосы на волатильном ряду должны различаться: %.2f/%.2f/%.2f", lower, mid, upper)
	}
}

// anySignal проверяет, что стратегия хотя бы на одном префиксе ряда вернула want.
// Используется для кроссоверных сигналов (MACD, Bollinger), которые срабатывают
// на конкретном баре и дальше возвращают Hold.
func anySignal(ind Indicator, prices []float64, want Signal) bool {
	for i := range prices {
		if s, _ := ind.Signal(prices[:i+1]); s == want {
			return true
		}
	}
	return false
}

func TestMACDBuyCross(t *testing.T) {
	// Резкое падение, затем столь же резкий рост → линия MACD пересекает сигнальную вверх.
	prices := make([]float64, 0, 70)
	p := 100.0
	for i := 0; i < 40; i++ {
		p -= 2
		prices = append(prices, p)
	}
	for i := 0; i < 30; i++ {
		p += 3
		prices = append(prices, p)
	}
	if !anySignal(NewMACD(), prices, Buy) {
		t.Fatalf("MACD не дал ни одного сигнала Buy на развороте вверх")
	}
}

func TestBollingerBuy(t *testing.T) {
	// Волатильный ряд (цена колеблется внутри широких полос), затем резкий пробой
	// вниз: предыдущий бар выше нижней полосы (90 > 85), текущий ушёл ниже (80 < 82).
	prices := make([]float64, 0, 32)
	for i := 0; i < 30; i++ {
		if i%2 == 0 {
			prices = append(prices, 100)
		} else {
			prices = append(prices, 90)
		}
	}
	prices = append(prices, 80) // пробой ниже нижней полосы
	prices = append(prices, 78)
	if !anySignal(NewBollinger(), prices, Buy) {
		t.Fatalf("Bollinger не дал ни одного сигнала Buy на пробое ниже нижней полосы")
	}
}
