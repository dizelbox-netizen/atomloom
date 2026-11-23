// Пакет regime — блок адаптации: определяет текущий режим рынка (тренд/боковик/
// волатильность), чтобы движок мог включать/отключать подсистемы и менять размер
// позиции. Рынок меняется — стратегия должна учитывать режим, а не деградировать.
package regime

import "math"

// Mode — режим рынка.
type Mode int

const (
	Unknown  Mode = iota
	Trend         // выраженный тренд
	Range         // боковик (средняя волатильность, слабый тренд)
	Volatile      // высокая волатильность (режет размер, осторожнее)
)

func (m Mode) String() string {
	switch m {
	case Trend:
		return "тренд"
	case Range:
		return "боковик"
	case Volatile:
		return "волатильность"
	}
	return "неопределён"
}

// Result — режим и вспомогательные величины для адаптации.
type Result struct {
	Mode          Mode
	TrendSlope    float64 // нормированный наклон SMA (направление/сила)
	Volatility    float64 // std арифметических доходностей входных баров, не годовая величина
	VolPercentile float64 // перцентиль волатильности в окне (0..1)
	SizeFactor    float64 // коэффициент размера позиции из режима (<=1 в волатильном)
	DataIssue     string  `json:",omitempty"` // повреждённый вход/арифметика; Unknown и нулевой размер
}

// Detect определяет режим рынка по ценам закрытия. Использует наклон быстрой/медленной
// SMA (сила тренда) и std арифметических доходностей в перцентилях. Вход — только
// доступный закрытый префикс. Неполный валидный warmup отличается от повреждённых
// данных: последний возвращает Unknown, SizeFactor=0 и явную причину.
func Detect(prices []float64) Result {
	n := len(prices)
	for _, price := range prices {
		if price <= 0 || !regimeFinite(price) {
			return Result{DataIssue: "regime_prices_invalid"}
		}
	}
	r := Result{SizeFactor: 1}
	if n < 30 {
		r.Mode = Unknown
		return r
	}
	fast := sma(prices, 10)
	slow := sma(prices, 30)
	if !regimeFinite(fast) || !regimeFinite(slow) || slow <= 0 {
		return Result{DataIssue: "regime_arithmetic_invalid"}
	}
	slope := (fast - slow) / slow // нормированный разрыв: сила/направление тренда
	vols := realizedVolWindow(prices, 20)
	// An invalid earlier volatility window must not disappear merely because
	// the final window is finite: it would corrupt the percentile denominator.
	for _, vol := range vols {
		if !regimeFinite(vol) || vol < 0 {
			return Result{DataIssue: "regime_arithmetic_invalid"}
		}
	}
	if !regimeFinite(slope) || len(vols) == 0 {
		return Result{DataIssue: "regime_arithmetic_invalid"}
	}
	r.TrendSlope = slope
	r.Volatility = vols[len(vols)-1]
	r.VolPercentile = percentileRank(vols, r.Volatility)

	absSlope := math.Abs(slope)
	switch {
	case r.VolPercentile >= 0.7:
		r.Mode = Volatile
		r.SizeFactor = 0.5
	case absSlope >= 0.01:
		r.Mode = Trend
	default:
		r.Mode = Range
	}
	return r
}

func regimeFinite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

// realizedVolWindow — std арифметических доходностей входных баров (в долях).
func realizedVolWindow(prices []float64, win int) []float64 {
	rets := make([]float64, len(prices)-1)
	for i := 1; i < len(prices); i++ {
		if prices[i-1] > 0 {
			rets[i-1] = prices[i]/prices[i-1] - 1
		}
	}
	if len(rets) < 2 {
		return nil
	}
	var vols []float64
	for i := win; i <= len(rets); i++ {
		segs := rets[i-win : i]
		vols = append(vols, stdev(segs))
	}
	return vols
}

func sma(prices []float64, win int) float64 {
	n := len(prices)
	if n < win {
		win = n
	}
	s := 0.0
	for i := n - win; i < n; i++ {
		s += prices[i]
	}
	return s / float64(win)
}

func stdev(xs []float64) float64 {
	m := 0.0
	for _, v := range xs {
		m += v
	}
	m /= float64(len(xs))
	v := 0.0
	for _, x := range xs {
		d := x - m
		v += d * d
	}
	return math.Sqrt(v / float64(len(xs)))
}

func percentileRank(xs []float64, v float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	below := 0.0
	equal := 0.0
	for _, x := range xs {
		if x <= v {
			below++
		}
		if x == v {
			equal++
		}
	}
	// Связанные значения дают середину ранга. Иначе в абсолютно ровном рынке
	// текущая нулевая волатильность получала ранг 1 и режим ошибочно считался
	// «волатильным» с двукратным сжатием позиции.
	return (below - 0.5*equal) / float64(len(xs))
}
