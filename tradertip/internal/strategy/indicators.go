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

// RSI возвращает индекс относительной силы ПРОСТОЙ (не Wilder, период period) по последним
// изменениям: средние приращений за один период, без рекурсивного сглаживания. Диапазон
// 0..100. Если данных недостаточно — NaN. Для ряда со сглаживанием Уайлдера — RSIArr().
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

// ---------------------------------------------------------------------------
// Свечные индикаторы высокого уровня. В основе — full свечи (High/Low/Close/Volume),
// дающие более насыщенную картину бара, чем один ряд цен закрытия. Каждый из них
// возвращает NaN (или нулевой ряд), если данных недостаточно — стратегии проверяют
// достаточность перед использованием.

// TrueRange — истинный диапазон бара idx: максимум из трёх величин —
// текущий High−Low, |High−Close[prev]| и |Low−Close[prev]|.
func TrueRange(c []Candle, idx int) float64 {
	if idx <= 0 || idx >= len(c) {
		return math.NaN()
	}
	prevClose := c[idx-1].Close
	hl := c[idx].High - c[idx].Low
	hc := math.Abs(c[idx].High - prevClose)
	lc := math.Abs(c[idx].Low - prevClose)
	m := hl
	if hc > m {
		m = hc
	}
	if lc > m {
		m = lc
	}
	return m
}

// ATR возвращает средний истинный диапазон (период period) для новых данных:
// ПРОСТАЯ средняя TrueRange за последние period баров (не сглаживание Уайлдера —
// см. замер отклонения TestATRVsWilder, до 100% на реальных данных; формула пакета
// задокументирована здесь, оставлена намеренно — менять только с бэктест-обоснованием).
func ATR(c []Candle, period int) float64 {
	n := len(c)
	if n < period+1 || period <= 0 {
		return math.NaN()
	}
	sum := 0.0
	for i := n - period; i < n; i++ {
		tr := TrueRange(c, i)
		if math.IsNaN(tr) {
			return math.NaN()
		}
		sum += tr
	}
	return sum / float64(period)
}

// RSIArr возвращает РЯД значений RSI для цен (Wilder, период period) —
// [period]-й элемент и далее; до него — NaN. Нужен стратегиям, работающим
// с историей RSI (например, стохастику RSI).
func RSIArr(prices []float64, period int) []float64 {
	out := make([]float64, len(prices))
	for i := range out {
		out[i] = math.NaN()
	}
	if len(prices) < period+1 {
		return out
	}
	// Начальное среднее первых period изменений (Wilder) через EMA-сглаживание.
	gain, loss := 0.0, 0.0
	for i := 0; i < period; i++ {
		d := prices[i+1] - prices[i]
		if d > 0 {
			gain += d
		} else {
			loss -= d
		}
	}
	gain /= float64(period)
	loss /= float64(period)
	out[period] = rsiFrom(gain, loss)
	mult := 1.0 / float64(period)
	// Для бара i следующим «входящим» изменением является Δ_i = prices[i]−prices[i-1]
	// (закрытие самого бара i), а не Δ_{i+1}. Изменение кодировки устраняет lookahead
	// на один бар (раньше out[i] отражал бар i+1) и даёт честное значение последнего
	// бара — теперь нет необходимости дублировать/переносить устаревшее значение.
	for i := period + 1; i < len(prices); i++ {
		d := prices[i] - prices[i-1]
		g := 0.0
		l := 0.0
		if d > 0 {
			g = d
		} else {
			l = -d
		}
		gain = (g-gain)*mult + gain
		loss = (l-loss)*mult + loss
		out[i] = rsiFrom(gain, loss)
	}
	return out
}

func rsiFrom(gain, loss float64) float64 {
	if loss == 0 {
		return 100
	}
	return 100 - 100/(1+gain/loss)
}

// stochFlatRel — относительный допуск, ниже которого окно RSI в StochRSI считается
// «плоским» (вырожденный %K → нейтральные 50). Должен быть много выше шума округления
// RSI (~1e-12) и много ниже любого осмысленного диапазона RSI.
const stochFlatRel = 1e-9

// StochRSIValue возвращает значения стохастика RSI (%K и его EMA %D) для последнего
// бара. StochRSI = (RSI - min(RSI, период k)) / (max - min) за окно k, где RSI —
// обычный 14-периодный RSI. Возвращает %K и %D (сигнальную линию), либо NaN при
// недостаточности данных.
func StochRSIValue(c []Candle, k int) (kVal, dVal float64) {
	prices := Closes(c)
	period := 14
	rsiSeries := RSIArr(prices, period)
	n := len(rsiSeries)
	if n < period+k+1 {
		return math.NaN(), math.NaN()
	}
	window := rsiSeries[n-k : n]
	lo, hi := window[0], window[0]
	for _, v := range window {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	cur := rsiSeries[n-1]
	// (Почти) плоский RSI — вырожденный %K: по конвенции нейтральные 50. Плоскость
	// определяется ПО ОТНОСИТЕЛЬНОМУ допуску, а не точным hi == lo: рядом с плоским
	// окном порядок арифметики RSI на пару ulp меняет исход точного сравнения, и %K
	// непредсказуемо прыгает в экстремум 0/100 вместо нейтрального 50.
	if hi-lo <= stochFlatRel*math.Max(1, math.Abs(hi)) {
		kVal = 50
	} else {
		kVal = (cur - lo) / (hi - lo) * 100.0
	}
	// %D — простое среднее %K за последние 3 бара (классика). Плоское окно
	// (whi == wlo) участвует как нейтральные 50 — консистентно с %K. Раньше такие
	// бары ПРОПУСКАЛИСЬ, и %D портился в трендах, где RSI «прижимается» к краю.
	dSum := 0.0
	cnt := 0
	for i := n - 3; i < n; i++ {
		if math.IsNaN(rsiSeries[i]) {
			continue
		}
		// пересчитываем %K для бара i грубо: используем окно, заканчивающееся на i
		wStart := i - k + 1
		if wStart < 0 {
			continue
		}
		wi := rsiSeries[wStart : i+1]
		wlo, whi := wi[0], wi[0]
		for _, v := range wi {
			if v < wlo {
				wlo = v
			}
			if v > whi {
				whi = v
			}
		}
		if whi-wlo > stochFlatRel*math.Max(1, math.Abs(whi)) {
			dSum += (rsiSeries[i] - wlo) / (whi - wlo) * 100.0
		} else {
			dSum += 50
		}
		cnt++
	}
	if cnt == 0 {
		return kVal, math.NaN()
	}
	return kVal, dSum / float64(cnt)
}

// CCIValue возвращает индекс товарного канала (Commodity Channel Index) для последнего
// бара: (TypicalPrice − SMA(TypicalPrice, period)) / (0.015 · среднее отклонение).
// TypicalPrice = (H+L+C)/3. |CCI|>100 — выход за обычный диапазон (импульс).
func CCIValue(c []Candle, period int) float64 {
	n := len(c)
	if n < period || period <= 0 {
		return math.NaN()
	}
	start := n - period
	var tpSum float64
	var tps []float64
	for i := start; i < n; i++ {
		tp := (c[i].High + c[i].Low + c[i].Close) / 3.0
		tps = append(tps, tp)
		tpSum += tp
	}
	mean := tpSum / float64(period)
	var dev float64
	for _, tp := range tps {
		dev += math.Abs(tp - mean)
	}
	dev /= float64(period)
	if dev == 0 {
		return 0
	}
	return (tps[len(tps)-1] - mean) / (0.015 * dev)
}

// DonchianHigh возвращает максимум High за последние period баров (без текущего
// бара — классика пробоя канала). NaN при недостатке данных.
func DonchianHigh(c []Candle, period int) float64 {
	n := len(c)
	if n < period+1 || period <= 0 {
		return math.NaN()
	}
	hi := c[n-period-1].High
	for i := n - period - 1; i < n-1; i++ {
		if c[i].High > hi {
			hi = c[i].High
		}
	}
	return hi
}

// DonchianLow возвращает минимум Low за последние period баров (без текущего бара).
func DonchianLow(c []Candle, period int) float64 {
	n := len(c)
	if n < period+1 || period <= 0 {
		return math.NaN()
	}
	lo := c[n-period-1].Low
	for i := n - period - 1; i < n-1; i++ {
		if c[i].Low < lo {
			lo = c[i].Low
		}
	}
	return lo
}

// PSAR возвращает значения Parabolic SAR для последнего бара: точку разворота
// стопа и направление тенденции (true — бычья/восходящая). Ускорение (af)
// нарастает при движении в сторону тенденции до предела afMax. NaN, если
// данных недостаточно.
func PSAR(c []Candle, af, afMax float64) (sar float64, bullish bool) {
	if len(c) < 3 {
		return math.NaN(), false
	}
	// Начальная позиция SAR — за первые два бара.
	if c[1].Close >= c[0].Close {
		bullish = true
		sar = c[0].Low
	} else {
		bullish = false
		sar = c[0].High
	}
	ep := 0.0 // экстремальная точка
	if bullish {
		ep = c[1].High
	} else {
		ep = c[1].Low
	}
	curAF := af
	prevClose := c[1].Close
	for i := 2; i < len(c); i++ {
		// SAR нельзя заходить внутрь бара до переворота: ограничиваем High/Low.
		if bullish {
			if c[i].Low < sar {
				// разворот в медвежий
				bullish = false
				sar = ep
				ep = c[i].Low
				curAF = af
				prevClose = c[i].Close
				continue
			}
			if c[i].High > ep {
				ep = c[i].High
				if curAF < afMax {
					curAF += af
				}
			}
			sar = sar + curAF*(ep-sar)
			if sar > c[i].Low {
				sar = c[i].Low
			}
			if sar > prevClose {
				sar = prevClose
			}
		} else {
			if c[i].High > sar {
				bullish = true
				sar = ep
				ep = c[i].High
				curAF = af
				prevClose = c[i].Close
				continue
			}
			if c[i].Low < ep {
				ep = c[i].Low
				if curAF < afMax {
					curAF += af
				}
			}
			sar = sar + curAF*(ep-sar)
			if sar < c[i].High {
				sar = c[i].High
			}
			if sar < prevClose {
				sar = prevClose
			}
		}
		prevClose = c[i].Close
	}
	return sar, bullish
}

// IchimokuValues возвращает компоненты облака Ишимоку для последнего бара:
// tenkan (конверсионная), kijun (базовая), senkouA (опережающая A) и
// senkouB (опережающая B). NaN при недостатке данных (нужно больше бара для
// senkouB периода).
func IchimokuValues(c []Candle, tenkan, kijun, senkou int) (tenkanV, kijunV, senkouA, senkouB float64) {
	n := len(c)
	if n < senkou+2 {
		return math.NaN(), math.NaN(), math.NaN(), math.NaN()
	}
	tenkanV = midPoint(c, tenkan, n-1)
	kijunV = midPoint(c, kijun, n-1)
	// Опережающее облако строится на senkou баров вперёд: верхняя граница —
	// среднее текущих tenkan/kijun, нижняя — midPoint за senkou, спроецированный
	// на senkou баров назад от текущего бара (стандартное отображение облака,
	// сдвинутого в прошлое).
	senkouA = (tenkanV + kijunV) / 2.0
	if n-1-senkou >= 0 {
		senkouB = midPoint(c, senkou, n-1-senkou)
	}
	return tenkanV, kijunV, senkouA, senkouB
}

// midPoint возвращает (High+Low)/2 за период period, заканчивающийся на баре idx.
func midPoint(c []Candle, period, idx int) float64 {
	if idx < period-1 || period <= 0 {
		return math.NaN()
	}
	sHi, sLo := 0.0, 0.0
	for i := idx - period + 1; i <= idx; i++ {
		sHi += c[i].High
		sLo += c[i].Low
	}
	return (sHi/float64(period) + sLo/float64(period)) / 2.0
}
