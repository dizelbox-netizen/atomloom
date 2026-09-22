package aistrat

import (
	"tradertip/internal/strategy"
)

// indicatorNames — имена 14 индикаторов в фиксированном порядке (стабильный вектор).
var indicatorNames = []string{
	"SMA20", "EMA9", "RSI14", "MACD-hist", "Boll-%B", "Stoch14", "ATR14",
	"ADX14", "OBV", "VWAP-dist", "MFI14", "CCI20", "W%R14",
	"Ichimoku-sspread",
}

// indicatorOrder — порядок значений индикаторов в BarRecord.Ind (тот же, что признак).
func indicatorOrder() []string { return indicatorNames }

// indicatorCount — число индикаторов (14).
func indicatorCount() int { return len(indicatorNames) }

func closes(cs []strategy.Candle) []float64 {
	out := make([]float64, len(cs))
	for i, c := range cs {
		out[i] = c.Close
	}
	return out
}

func volumes(cs []strategy.Candle) []float64 {
	out := make([]float64, len(cs))
	for i, c := range cs {
		out[i] = c.Volume
	}
	return out
}

// ComputeIndicators считает 14 индикаторов для набора свечей (вектор последнего бара).
// Там, где в системе уже есть те же реализации под теми же/близкими сигнатурами
// (SMA, EMA, RSI, MACD, Bollinger, ATR, CCI, Ichimoku в internal/strategy), вызываем их
// напрямую — вычисления не дублируются. Отсутствующие в пакете strategy (Stoch, ADX,
// OBV, VWAP, MFI, Williams %R) реализуем локально в этом файле.
//
// Возвращает nil, если данных недостаточно (модель/разметка такого бара пропустят).
func ComputeIndicators(cs []strategy.Candle) []float64 {
	p := closes(cs)
	if len(p) < 60 { // нужно достаточно баров для долгих окон (SMA52/ichimoku, ADX)
		return nil
	}
	last := p[len(p)-1]
	v := make([]float64, indicatorCount())

	// 1. SMA(20) — существующая функция strategy.SMA.
	v[0] = strategy.SMA(p, 20)
	// 2. EMA(9).
	if e := strategy.EMA(p, 9); len(e) > 0 {
		v[1] = e[len(e)-1]
	}
	// 3. RSI(14).
	v[2] = strategy.RSI(p, 14)
	// 4. MACD(12,26,9): гистограмма = линия MACD − сигнальная (EMA9 от MACD).
	if m := strategy.MACDLine(p, 12, 26); len(m) > 0 {
		macd := m[len(m)-1]
		sig := macd
		if e := emaOf(m, 9); len(e) > 0 {
			sig = e[len(e)-1]
		}
		v[3] = macd - sig
	}
	// 5. Bollinger(20,2): %B — положение цены между границами (0..1, >1 — над верхней).
	if _, up, lo := strategy.BollingerBands(p, 20, 2, 0); up > lo {
		v[4] = (last - lo) / (up - lo)
	}
	// 6. Stochastic(14,3,3) — локальная реализация.
	if k, d := stochastic(cs, 14, 3); len(k) > 0 {
		v[5] = k[len(k)-1]
		_ = d
	}
	// 7. ATR(14) — существующая функция strategy.ATR. Нормализуем к цене (доля).
	if a := strategy.ATR(cs, 14); last > 0 {
		v[6] = a / last
	}
	// 8. ADX(14) — локальная реализация (Уайлдер).
	v[7] = adx(cs, 14)
	// 9. OBV — кумулятивный балансовый объём (последнее значение).
	v[8] = obv(cs)
	// 10. VWAP — расстояние цены от средневзвешенного объёмом за окно (доля).
	if vwap := vwap(cs); last > 0 {
		v[9] = (last - vwap) / last
	}
	// 11. MFI(14) — денежный поток (локальная реализация).
	v[10] = mfi(cs, 14)
	// 12. CCI(20) — существующая функция strategy.CCIValue.
	v[11] = strategy.CCIValue(cs, 20)
	// 13. Williams %R(14) — локальная реализация (зеркало stochastic).
	if wr := williamsR(cs, 14); len(wr) > 0 {
		v[12] = wr[len(wr)-1]
	}
	// 14. Ichimoku(9,26,52): спред senkou A − senkou B (решение по облаку) — функция
	// strategy.IchimokuValues возвращает tenkan/kijun/senkouA/senkouB.
	if t, kk, sa, sb := strategy.IchimokuValues(cs, 9, 26, 52); last > 0 {
		// Скть: запас на случай нулевой/минусовой базы — нормируем одной ценой.
		_ = t
		_ = kk
		v[13] = (sa - sb) / last
	}
	// Защита от NaN (неполные окна на ранних барах дня).
	for i := range v {
		if isNaN(v[i]) {
			v[i] = 0
		}
	}
	return v
}

func isNaN(x float64) bool { return x != x }

func emaOf(x []float64, n int) []float64 {
	return strategy.EMA(x, n)
}

// ---- Локальные реализации индикаторов, отсутствующих в strategy ----

// stochastic по Уайлдеру с сглаживанием SMA(k,d). Возвращает массивы K и D.
func stochastic(cs []strategy.Candle, n, d int) (k, dLin []float64) {
	p := closes(cs)
	if len(p) < n {
		return nil, nil
	}
	raw := make([]float64, len(p))
	for i := n - 1; i < len(p); i++ {
		hh, ll := p[i], p[i]
		for j := i - n + 1; j <= i; j++ {
			if cs[j].High > hh {
				hh = cs[j].High
			}
			if cs[j].Low < ll {
				ll = cs[j].Low
			}
		}
		if hh-ll == 0 {
			raw[i] = 50
		} else {
			raw[i] = 100 * (p[i] - ll) / (hh - ll)
		}
	}
	k = make([]float64, len(p))
	dLin = make([]float64, len(p))
	for i := range p {
		if i < n-1+d-1 {
			continue
		}
		var sk, sd float64
		cnt := 0
		for j := i - d + 1; j <= i; j++ {
			if j >= n-1 {
				sk += raw[j]
				cnt++
			}
		}
		if cnt > 0 {
			k[i] = sk / float64(cnt)
		}
		for j := i - d + 1; j <= i; j++ {
			if j >= n-1 && k[j] > 0 {
				sd += k[j]
			}
		}
		// D — SMA(K, d); упрощённо по уже сглаженному K.
		dd := 0
		for j := i - d + 1; j <= i; j++ {
			if j >= n-1 && k[j] > 0 {
				dd++
			}
		}
		if dd > 0 {
			dLin[i] = sd / float64(dd)
		}
	}
	return k, dLin
}

// adx — Индекс направленного движения (Wilder, период n).
func adx(cs []strategy.Candle, n int) float64 {
	if len(cs) < n+2 {
		return 0
	}
	const nPeriods = 14 // период ADX внутри
	// Используем переданный период как период ADX (обычно 14).
	period := n
	if period <= 0 {
		period = nPeriods
	}
	var atr, pdm, mdm float64
	dxs := make([]float64, 0, len(cs))
	for i := 1; i < len(cs); i++ {
		up := cs[i].High - cs[i-1].High
		down := cs[i-1].Low - cs[i].Low
		trNow := cs[i].High - cs[i].Low
		abs1 := abs(cs[i].High - cs[i-1].Close)
		abs2 := abs(cs[i].Low - cs[i-1].Close)
		if abs1 > trNow {
			trNow = abs1
		}
		if abs2 > trNow {
			trNow = abs2
		}
		pdmNow, mdmNow := 0.0, 0.0
		if up > down && up > 0 {
			pdmNow = up
		}
		if down > up && down > 0 {
			mdmNow = down
		}
		if i == 1 {
			atr, pdm, mdm = trNow, pdmNow, mdmNow
		} else {
			atr = (atr*(float64(period)-1) + trNow) / float64(period)
			pdm = (pdm*(float64(period)-1) + pdmNow) / float64(period)
			mdm = (mdm*(float64(period)-1) + mdmNow) / float64(period)
		}
		if atr > 0 {
			pdi := 100 * pdm / atr
			mdi := 100 * mdm / atr
			if pdi+mdi > 0 {
				dxs = append(dxs, 100*abs(pdi-mdi)/(pdi+mdi))
			}
		}
	}
	// ADX = среднее DX за последніе n баров.
	if len(dxs) == 0 {
		return 0
	}
	last := dxs
	if len(dxs) > period {
		last = dxs[len(dxs)-period:]
	}
	var s float64
	for _, x := range last {
		s += x
	}
	return s / float64(len(last))
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// obv — On-Balance Volume: кумулятивная сумма объёмов со знаком направления.
func obv(cs []strategy.Candle) float64 {
	var out float64
	for i := 1; i < len(cs); i++ {
		switch {
		case cs[i].Close > cs[i-1].Close:
			out += cs[i].Volume
		case cs[i].Close < cs[i-1].Close:
			out -= cs[i].Volume
		}
	}
	return out
}

// vwap — средневзвешенное по объёму за всё окно (типичная цена × объём / объём).
func vwap(cs []strategy.Candle) float64 {
	var pv, v float64
	for _, c := range cs {
		tp := (c.High + c.Low + c.Close) / 3
		pv += tp * c.Volume
		v += c.Volume
	}
	if v == 0 {
		return 0
	}
	return pv / v
}

// mfi — Money Flow Index (период n).
func mfi(cs []strategy.Candle, n int) float64 {
	if len(cs) <= n {
		return 50
	}
	var pos, neg float64
	for i := len(cs) - n; i < len(cs); i++ {
		tp := (cs[i].High + cs[i].Low + cs[i].Close) / 3
		flow := tp * cs[i].Volume
		if i > 0 {
			prev := (cs[i-1].High + cs[i-1].Low + cs[i-1].Close) / 3
			if tp > prev {
				pos += flow
			} else if tp < prev {
				neg += flow
			}
		}
	}
	if neg == 0 {
		if pos == 0 {
			return 50
		}
		return 100
	}
	return 100 - 100/(1+pos/neg)
}

// williamsR — Williams %R(период n), значения [−100,0] (последнее).
func williamsR(cs []strategy.Candle, n int) []float64 {
	p := closes(cs)
	if len(p) < n {
		return nil
	}
	out := make([]float64, len(p))
	for i := n - 1; i < len(p); i++ {
		hh, ll := p[i], p[i]
		for j := i - n + 1; j <= i; j++ {
			if cs[j].High > hh {
				hh = cs[j].High
			}
			if cs[j].Low < ll {
				ll = cs[j].Low
			}
		}
		if hh-ll == 0 {
			out[i] = -50
		} else {
			out[i] = -100 * (hh - p[i]) / (hh - ll)
		}
	}
	return out
}
