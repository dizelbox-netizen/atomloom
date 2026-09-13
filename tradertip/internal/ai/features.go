package ai

import (
	"math"
	"sync"
	"time"
)

// Candle — минимальная свеча для ИИ-модуля. В main она конвертируется из moex.Candle,
// поэтому пакет не зависит от источника данных (MOEX/Т-Инвестиции/тестовый фид).
type Candle struct {
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
	Begin  time.Time
}

// SnapshotFromCandles строит снимок последней свечи из хронологического ряда.
// Все признаки считаются только по данным ≤ t, без заглядывания в будущее.
func SnapshotFromCandles(ticker string, candles []Candle, intervalMinutes int, halfSpreadPct float64) Snapshot {
	n := len(candles)
	if n == 0 {
		return Snapshot{Ticker: ticker}
	}
	last := candles[n-1]
	// Некоторые источники/агрегаторы могут отдать нулевые High/Low. В этом случае
	// используем Open/Close, чтобы признаки и разметка не превращались в NaN/мусор.
	if last.High <= 0 {
		last.High = math.Max(last.Open, last.Close)
	}
	if last.Low <= 0 {
		last.Low = math.Min(last.Open, last.Close)
	}
	if last.High < last.Low {
		last.High, last.Low = last.Low, last.High
	}
	ts := last.Begin
	if ts.IsZero() {
		ts = time.Now()
	}
	if intervalMinutes > 0 {
		ts = ts.Add(time.Duration(intervalMinutes) * time.Minute)
	}
	price := last.Close
	if price <= 0 {
		price = last.Open
	}
	f := make([]float64, NumFeatures())
	// Первый признак — нормализованное отклонение от VWAP/SMA20, а не абсолютная цена:
	// так сеть не запоминает ценовые уровни и переносится между бумагами.
	prices := make([]float64, n)
	for i := range candles {
		prices[i] = candles[i].Close
	}
	sma20 := movingAverage(prices, 20)
	f[0] = safeDiv(price-sma20, sma20)
	f[1] = math.Log1p(math.Max(0, last.Volume))
	f[2] = safeDiv(last.Close-last.Open, last.Open)
	f[3] = safeDiv(last.High-math.Max(last.Open, last.Close), price)
	f[4] = safeDiv(math.Min(last.Open, last.Close)-last.Low, price)

	f[5] = pctReturn(prices, 1)
	f[6] = pctReturn(prices, 5)
	f[7] = pctReturn(prices, 20)
	f[8] = (RSI(prices, 14) - 50) / 50
	macd := MACD(prices, 12, 26)
	atr := ATR(candles, 14)
	f[9] = safeDiv(macd, maxNonZero(atr, price))
	f[10] = safeDiv(price-EMAValue(prices, 12), price)
	f[11] = safeDiv(price-EMAValue(prices, 26), price)
	mid, upper, _ := Bollinger(prices, 20, 2)
	f[12] = safeDiv(price-mid, maxNonZero(upper-mid, 1))
	f[13] = safeDiv(atr, price)

	// VWAP по последним 60 барам (или сколько есть).
	vwap := VWAP(candles, 60)
	f[14] = safeDiv(price-vwap, vwap)
	// Относительный объём: последние 5 баров к предыдущим 5.
	f[15] = volumeRatio(candles, 5)
	f[16] = safeDiv(last.High-last.Low, price)
	rng := last.High - last.Low
	if rng != 0 {
		f[17] = (price - last.Low) / rng
	} else {
		f[17] = 0.5
	}
	// SMA20 slope — динамика тренда, а не дубликат положения цены относительно SMA20.
	sma20Prev := 0.0
	if len(prices) >= 25 {
		sma20Prev = movingAverage(prices[:len(prices)-5], 20)
	}
	f[18] = safeDiv(sma20-sma20Prev, sma20Prev)
	f[19] = safeDiv(price-movingAverage(prices, 50), movingAverage(prices, 50))
	f[20] = stdev(prices, 20) / price
	hi, lo := highLow(prices, 20)
	f[21] = safeDiv(price-hi, price)
	f[22] = safeDiv(price-lo, price)
	half := halfSpreadPct
	if half < 0 {
		half = 0
	}
	f[23] = half * 2

	// Цикл внутри торговых суток (МСК): sin/cos помогают сети различить открытие,
	// обеденное затишье и аукцион закрытия без one-hot по минутам.
	if ms, ok := loadLocation(); ok {
		local := ts.In(ms)
		minOfDay := float64(local.Hour()*60 + local.Minute())
		phase := 2 * math.Pi * minOfDay / (24 * 60)
		f[24] = math.Sin(phase)
		f[25] = math.Cos(phase)
	}

	// Финальная санитизация: источник/агрегатор может отдать экстремальный выброс.
	// Держим признаки конечными и в устойчивом диапазоне, чтобы SGD не «взрывался».
	for i := range f {
		if f[i] != f[i] { // NaN
			f[i] = 0
			continue
		}
		if i == 1 {
			f[i] = clamp(f[i], 0, 24) // log1p объёма
		} else {
			f[i] = clamp(f[i], -5, 5)
		}
	}

	spread := price * half * 2
	snap := Snapshot{
		Ticker:    ticker,
		Timestamp: ts.UTC(),
		Price:     price,
		Open:      last.Open,
		High:      last.High,
		Low:       last.Low,
		Close:     last.Close,
		Volume:    last.Volume,
		Bid:       price * (1 - half),
		Ask:       price * (1 + half),
		Spread:    spread,
		Features:  f,
		Derived:   []float64{f[5], f[6], f[7], f[15], f[20]},
	}
	// Индикаторы для UI/отладки в понятном порядке: RSI, MACD, EMA12/26, BB, ATR, VWAP.
	snap.Indicators = []float64{f[8], f[9], f[10], f[11], f[12], f[13], f[14]}
	return snap
}

var (
	mskOnce    sync.Once
	mskLoc     *time.Location
	mskLoadErr error
)

func loadLocation() (*time.Location, bool) {
	mskOnce.Do(func() {
		mskLoc, mskLoadErr = time.LoadLocation("Europe/Moscow")
		if mskLoadErr != nil {
			mskLoc = time.FixedZone("MSK", 3*60*60)
		}
	})
	return mskLoc, true
}

func maxNonZero(a, b float64) float64 {
	if a > 0 {
		return a
	}
	return b
}

func movingAverage(xs []float64, n int) float64 {
	if n <= 0 || len(xs) < n {
		return 0
	}
	s := 0.0
	for _, v := range xs[len(xs)-n:] {
		s += v
	}
	return s / float64(n)
}

func pctReturn(xs []float64, n int) float64 {
	if len(xs) <= n || n <= 0 {
		return 0
	}
	old := xs[len(xs)-1-n]
	if old == 0 {
		return 0
	}
	return xs[len(xs)-1]/old - 1
}

func stdev(xs []float64, n int) float64 {
	if n <= 1 || len(xs) < n {
		return 0
	}
	avg := movingAverage(xs, n)
	if avg == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range xs[len(xs)-n:] {
		d := v - avg
		sum += d * d
	}
	return math.Sqrt(sum / float64(n))
}

func highLow(xs []float64, n int) (hi, lo float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	start := 0
	if len(xs) > n {
		start = len(xs) - n
	}
	hi, lo = xs[start], xs[start]
	for _, v := range xs[start+1:] {
		if v > hi {
			hi = v
		}
		if v < lo {
			lo = v
		}
	}
	return
}

func volumeRatio(cs []Candle, k int) float64 {
	if len(cs) < 2*k || k <= 0 {
		return 1
	}
	recent, old := 0.0, 0.0
	for _, c := range cs[len(cs)-k:] {
		recent += c.Volume
	}
	for _, c := range cs[len(cs)-2*k : len(cs)-k] {
		old += c.Volume
	}
	if old == 0 {
		return 1
	}
	return recent / old
}

// RSI — стандартный индекс относительной силы.
func RSI(prices []float64, period int) float64 {
	if len(prices) < period+1 || period <= 0 {
		return 50
	}
	gain, loss := 0.0, 0.0
	for i := len(prices) - period; i < len(prices); i++ {
		d := prices[i] - prices[i-1]
		if d > 0 {
			gain += d
		} else {
			loss -= d
		}
	}
	avgGain, avgLoss := gain/float64(period), loss/float64(period)
	if avgLoss == 0 {
		return 100
	}
	rs := avgGain / avgLoss
	return 100 - 100/(1+rs)
}

// EMAValue — последнее значение экспоненциальной средней.
func EMAValue(prices []float64, period int) float64 {
	if period <= 0 || len(prices) < period {
		return movingAverage(prices, len(prices))
	}
	ema := movingAverage(prices[:period], period)
	mult := 2 / float64(period+1)
	for _, v := range prices[period:] {
		ema = (v-ema)*mult + ema
	}
	return ema
}

// MACD возвращает линию MACD в ценах.
func MACD(prices []float64, fast, slow int) float64 {
	return EMAValue(prices, fast) - EMAValue(prices, slow)
}

// Bollinger возвращает среднюю и верх/низ полосы.
func Bollinger(prices []float64, period int, mult float64) (mid, upper, lower float64) {
	mid = movingAverage(prices, period)
	sd := stdev(prices, period)
	upper, lower = mid+mult*sd, mid-mult*sd
	return
}

// ATR — средний истинный диапазон по свечам.
func ATR(cs []Candle, period int) float64 {
	if len(cs) < period+1 || period <= 0 {
		return 0
	}
	sum := 0.0
	for i := len(cs) - period; i < len(cs); i++ {
		prev := cs[i-1].Close
		tr := cs[i].High - cs[i].Low
		if d := math.Abs(cs[i].High - prev); d > tr {
			tr = d
		}
		if d := math.Abs(cs[i].Low - prev); d > tr {
			tr = d
		}
		sum += tr
	}
	return sum / float64(period)
}

// VWAP — средневзвешенная по объёму цена за последние n баров.
func VWAP(cs []Candle, n int) float64 {
	if len(cs) == 0 {
		return 0
	}
	start := 0
	if n > 0 && len(cs) > n {
		start = len(cs) - n
	}
	var pv, vol float64
	for _, c := range cs[start:] {
		tp := (c.High + c.Low + c.Close) / 3
		pv += tp * c.Volume
		vol += c.Volume
	}
	if vol == 0 {
		return cs[len(cs)-1].Close
	}
	return pv / vol
}
