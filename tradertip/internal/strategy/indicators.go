// Package strategy реализует технические индикаторы и генерацию торговых сигналов.
package strategy

import "math"

// Signal — рекомендация трейдеру.
type Signal string

const (
	Buy  Signal = "ПОКУПАТЬ"
	Sell Signal = "ПРОДАВАТЬ"
	Hold Signal = "НЕ ТОРГОВАТЬ"
)

// Indicator — интерфейс торговой стратегии по ряду цен закрытия.
// prices — хронологический ряд цен (от старой к новой).
type Indicator interface {
	Signal(prices []float64) (Signal, string)
}

// SMA возвращает простое скользящее среднее за window последних значений.
// Если значений недостаточно — возвращает NaN.
func SMA(prices []float64, window int) float64 {
	if len(prices) < window || window <= 0 {
		return math.NaN()
	}
	start := len(prices) - window
	sum := 0.0
	for _, p := range prices[start:] {
		sum += p
	}
	return sum / float64(window)
}

// RSI возвращает индекс относительной силы (Wilder, период period) по последним изменениям.
// Диапазон 0..100. Если данных недостаточно — NaN.
func RSI(prices []float64, period int) float64 {
	if len(prices) < period+1 || period <= 0 {
		return math.NaN()
	}
	var gainSum, lossSum float64
	for i := len(prices) - period - 1; i < len(prices)-1; i++ {
		delta := prices[i+1] - prices[i]
		if delta > 0 {
			gainSum += delta
		} else {
			lossSum -= delta
		}
	}
	if lossSum == 0 {
		return 100
	}
	rs := gainSum / lossSum
	return 100 - 100/(1+rs)
}

// EMA возвращает ряд экспоненциальных скользящих средних, выровненный с prices.
// Начальное значение (после period первых точек) — простое среднее первых period
// точек, далее обычное экспоненциальное сглаживание. До этого — нули.
func EMA(prices []float64, period int) []float64 {
	out := make([]float64, len(prices))
	if len(prices) < period || period <= 0 {
		return out
	}
	mult := 2.0 / float64(period+1)
	sum := 0.0
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	out[period-1] = sum / float64(period)
	for i := period; i < len(prices); i++ {
		out[i] = (prices[i]-out[i-1])*mult + out[i-1]
	}
	return out
}

// MACDLine возвращает осциллятор MACD — разность быстрой и медленной EMA.
func MACDLine(prices []float64, fast, slow int) []float64 {
	f := EMA(prices, fast)
	s := EMA(prices, slow)
	out := make([]float64, len(prices))
	for i := range prices {
		out[i] = f[i] - s[i]
	}
	return out
}

// BollingerBands возвращает полосы Боллинджера (среднюю и верх/низ) на баре idx.
// period — размер окна скользящего среднего, mult — число стандартных отклонений.
func BollingerBands(prices []float64, period int, mult float64, idx int) (mid, upper, lower float64) {
	if period <= 0 || idx < period-1 || idx >= len(prices) {
		return math.NaN(), math.NaN(), math.NaN()
	}
	window := prices[idx-period+1 : idx+1]
	sum := 0.0
	for _, p := range window {
		sum += p
	}
	mid = sum / float64(period)
	v := 0.0
	for _, p := range window {
		d := p - mid
		v += d * d
	}
	std := math.Sqrt(v / float64(period)) // стандартное отклонение по выборке
	upper = mid + mult*std
	lower = mid - mult*std
	return mid, upper, lower
}
