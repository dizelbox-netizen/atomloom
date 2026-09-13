package strategy

import (
	"fmt"
	"math"
	"strings"
)

// Composite — «композитная» стратегия: считает ВСЕ доступные индикаторы, нормирует
// каждый в балл [-1, 1] и берёт их СРЕДНЕЕ (все веса равны). Это единственная
// стратегия программы: рекомендация всегда строится как средневзвешенный сигнал
// по совокупности индикаторов, без выбора отдельной стратегии.
//
// Компоненты (14, с равным весом):
//   - 6 ценовых: тренд (цена vs медленная SMA), RSI, MACD-гистограмма, моментум,
//     позиция в диапазоне (%K), полосы Боллинджера (возврат к среднему);
//   - 8 свечных (лучшие практики трейдеров): StochRSI, CCI, ADX/DMI, Supertrend,
//     Donchian, Parabolic SAR, Ichimoku, RSI(2).
//
// Значения всех 14 компонентов выдаются наружу (`ComponentsCandles`), чтобы
// самообучаемая модель получала на вход комбинацию значений каждого индикатора,
// а не один свёрнутый балл.
type Composite struct {
	Fast        int
	Slow        int
	RSI         int
	MACDFast    int
	MACDSlow    int
	MACDSignal  int
	Momentum    int
	RangePeriod int
	BollPeriod  int
	BollMult    float64

	BuyThr  float64 // балл >= BuyThr → ПОКУПАТЬ
	SellThr float64 // балл <= -SellThr → ПРОДАВАТЬ

	// Кворум голосов индикаторов (StockHero): 0 — выключено. При MinAgree>0 сигнал Buy
	// засчитывается, только если минимум MinAgree компонентов показали балл >= AgreeThr
	// (Sell — если <= -AgreeThr). Это фильтрует сигналы, усреднённые из слабого
	// большинства, требуя согласия по-настоящему сильных компонентов.
	MinAgree int
	AgreeThr float64

	// Veto — список обязательных компонентов (из compositeNames, через запятую, например
	// "тренд,RSI2"), каждый из которых обязан согласоваться с направлением: без согласия
	// ЛЮБОГО из них вход не засчитывается, даже если среднее и кворум согласны. Удобен
	// для трендовых компонентов (тренд обязан подтвердить направление). "" — выключено.
	Veto string

	// OscVeto — ЗАЩИТНОЕ вето осцилляторов перекупленности/перепроданности (список имён
	// из compositeNames через запятую, напр. "RSI2" или "RSI2,Bol"). В отличие от Veto,
	// здесь НЕ требуется согласия с направлением: покупка блокируется, когда осциллятор
	// СИЛЬНО против (значение ≤ −OscVetoThr — рыночная вершина), продажа — когда сильно
	// за (≥ +OscVetoThr — перепроданное дно). Это лечит «покупку вершины» разогретого
	// имнульса: Buy 0.40 при RSI2=−0.79 (общий тренд вверх, но короткий RSI перекуплен) —
	// защитное вето не даст войти в лонг против перекупленности. "" — выключено.
	OscVeto string
	// OscVetoThr — порог силы защитного вето осциллятора (0..1): |балл| ≥ порога блокирует.
	OscVetoThr float64
}

// compositeNames — порядок и имена компонентов, соответствующий compositeScores().
var compositeNames = []string{
	"тренд", "RSI", "MACD", "мом", "диапазон", "бол",
	"StochRSI", "CCI", "ADX", "Supertrend", "Donchian", "SAR", "Ichimoku", "RSI2",
}

// NewComposite создаёт композитную стратегию со значениями по умолчанию.
func NewComposite() *Composite {
	return &Composite{
		Fast: 9, Slow: 21, RSI: 14,
		MACDFast: 12, MACDSlow: 26, MACDSignal: 9,
		Momentum: 10, RangePeriod: 14, BollPeriod: 20, BollMult: 2,
		// Небольшой порог: возврат к среднему (Боллинджер) и осцилляторы выступают
		// противовесом трендовым компонентам, частично гася их.
		BuyThr: 0.15, SellThr: 0.15,
		// По умолчанию кворум и вето выключены — поведение «равновесное среднее» сохраняется.
		MinAgree: 0, AgreeThr: 0.5, Veto: "", OscVeto: "", OscVetoThr: 0.6,
	}
}

// vetoIndices возвращает индексы обязательных компонентов Veto (список через запятую)
// в compositeNames. Пустой/неизвестный список → пустой срез (вето не действует).
func (c *Composite) vetoIndices() []int {
	return c.nameIndices(c.Veto)
}

// need возвращает минимальное число свечей для расчёта ценовых компонентов.
func (c *Composite) need() int {
	if c.Slow < c.MACDSlow {
		return c.MACDSlow + c.MACDSignal + 2
	}
	return c.Slow + c.MACDSignal + 2
}

// compositeScores вычисляет 14 нормированных баллов в порядке compositeNames.
// Каждый компонент в [-1,1]; при недостатке данных для конкретного индикатора его
// балл равен 0 (нейтрально, не искажает среднее опасным мусором). Возвращаемые
// значения всегда конечные (NaN/Inf заменяются на 0) — это критично для
// JSON-сериализации веб-интерфейса и корректности признаков модели.
func (c *Composite) compositeScores(cs []Candle) []float64 {
	prices := Closes(cs)
	vals := []float64{
		trendScore(prices, c.Fast, c.Slow),
		rsiScore(prices, c.RSI),
		macdScore(prices, c.MACDFast, c.MACDSlow, c.MACDSignal),
		momentumScore(prices, c.Momentum),
		rangeScore(prices, c.RangePeriod),
		bollScore(prices, c.BollPeriod, c.BollMult),
		NewStochRSI().ScoreCandles(cs),
		NewCCI().ScoreCandles(cs),
		NewADX().ScoreCandles(cs),
		NewSupertrend().ScoreCandles(cs),
		NewDonchian().ScoreCandles(cs),
		NewSAR().ScoreCandles(cs),
		NewIchimoku().ScoreCandles(cs),
		NewRSI2().ScoreCandles(cs),
	}
	for i, v := range vals {
		vals[i] = finite(v)
	}
	return vals
}

// finite заменяет NaN/±Inf на 0 (нейтральный балл), оставляя конечные значения.
func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// ScoreCandles возвращает средний балл 14 компонентов в [-1, 1].
// Свечной путь — основной в программе (вызывается через strategy.Evaluate).
func (c *Composite) ScoreCandles(candidates []Candle) float64 {
	if len(candidates) < c.need() {
		return 0
	}
	_, _, score, _ := c.evaluateCandlesDetailed(candidates)
	return score
}

// ComponentsCandles возвращает 14 значений компонентов (в порядке compositeNames)
// — входной вектор признаков для самообучаемой модели и подсветки UI. При
// недостатке данных возвращает нулевой вектор (нейтрально), без NaN.
func (c *Composite) ComponentsCandles(cs []Candle) []float64 {
	if len(cs) < c.need() {
		return make([]float64, len(compositeNames))
	}
	return c.compositeScores(cs)
}

// ComponentsMap возвращает компоненты как карту «имя → балл» (для UI-чипов).
func (c *Composite) ComponentsMap(cs []Candle) map[string]float64 {
	vals := c.ComponentsCandles(cs)
	m := make(map[string]float64, len(vals))
	for i, v := range vals {
		m[compositeNames[i]] = v
	}
	return m
}

// SignalCandles выводит рекомендацию из среднего балла компонентов.
func (c *Composite) SignalCandles(cs []Candle) (Signal, string) {
	sig, reason, _, _ := c.evaluateCandlesDetailed(cs)
	return sig, reason
}

// evaluateCandlesDetailed — единый проход, который возвращает и сигнал, и 14
// компонентов. Это позволяет набору/движку не пересчитывать композит отдельно
// ради признаков модели и UI.
func (c *Composite) evaluateCandlesDetailed(cs []Candle) (Signal, string, float64, []float64) {
	if len(cs) < c.need() {
		return Hold, fmt.Sprintf("недостаточно данных (нужно >= %d свечей, есть %d)", c.need(), len(cs)), 0, make([]float64, len(compositeNames))
	}
	votes := c.compositeScores(cs)
	sc := meanScore(votes)
	vi := c.vetoIndices()
	// Число компонентов, согласных с направлением достаточно сильно (кворум).
	pos, neg := 0, 0
	for _, v := range votes {
		if v >= c.AgreeThr {
			pos++
		}
		if v <= -c.AgreeThr {
			neg++
		}
	}
	quorumBuy := pos >= c.MinAgree
	quorumSell := neg >= c.MinAgree
	sig := Hold
	// Мандаторное вето (StockHero): КАЖДЫЙ обязательный компонент (список через запятую)
	// должен согласоваться с направлением, иначе вход не засчитываем даже при сильном
	// среднем балле — так можно требовать согласия и тренда, и осциллятора заодно.
	if len(vi) > 0 {
		buyVetoOK := true
		for _, i := range vi {
			if i < 0 || i >= len(votes) || votes[i] <= 0.2 {
				buyVetoOK = false
				break
			}
		}
		if buyVetoOK && sc >= c.BuyThr && quorumBuy {
			sig = Buy
		}
		sellVetoOK := true
		for _, i := range vi {
			if i < 0 || i >= len(votes) || votes[i] >= -0.2 {
				sellVetoOK = false
				break
			}
		}
		// Если обе стороны одновременно прошли порог/кворум, выбираем более сильную.
		// Иначе последовательная проверка всегда отдавала предпочтение Sell.
		if sellVetoOK && sc <= -c.SellThr && quorumSell {
			if sig == Hold || math.Abs(sc) > math.Abs(c.BuyThr) {
				sig = Sell
			}
		}
	} else {
		// Без вето: кворум (если включён) либо обычный порог среднего балла.
		switch {
		case c.MinAgree > 0 && quorumBuy && sc >= c.BuyThr:
			sig = Buy
		case c.MinAgree > 0 && quorumSell && sc <= -c.SellThr:
			sig = Sell
		case c.MinAgree == 0 && sc >= c.BuyThr:
			sig = Buy
		case c.MinAgree == 0 && sc <= -c.SellThr:
			sig = Sell
		}
	}
	// Защитное вето осциллятора: НЕ блокирует вход при нейтральном/согласном осцилляторе,
	// а гасит вход против сильной перекупленности/перепроданности:
	//   - покупка (лонг): любой осциллятор ≤ −OscVetoThr → рынок на вершине → Hold;
	//   - продажа (шорт): любой осциллятор ≥ +OscVetoThr → перепроданное дно → Hold.
	if sig != Hold {
		for _, i := range c.oscVetoIndices() {
			if i < 0 || i >= len(votes) {
				continue
			}
			if sig == Buy && votes[i] <= -c.OscVetoTrh() {
				return Hold, fmt.Sprintf("композит %+.2f | %s | osc-вето (%s %+.2f ≤ −%.2f: вершина)", sc, c.detailFromScores(votes), compositeNames[i], votes[i], c.OscVetoTrh()), sc, votes
			}
			if sig == Sell && votes[i] >= c.OscVetoTrh() {
				return Hold, fmt.Sprintf("композит %+.2f | %s | osc-вето (%s %+.2f ≥ %.2f: дно)", sc, c.detailFromScores(votes), compositeNames[i], votes[i], c.OscVetoTrh()), sc, votes
			}
		}
	}
	return sig, fmt.Sprintf("композит %+.2f | %s", sc, c.detailFromScores(votes)), sc, votes
}

// EvaluateCandles реализует оптимизированный интерфейс для strategy.Evaluate.
func (c *Composite) EvaluateCandles(cs []Candle) (Signal, string, float64) {
	sig, reason, score, _ := c.evaluateCandlesDetailed(cs)
	return sig, reason, score
}

// oscVetoIndices — индексы защитных осцилляторов OscVeto (список через запятую) в compositeNames.
func (c *Composite) oscVetoIndices() []int {
	return c.nameIndices(c.OscVeto)
}

// nameIndices разбирает список имён компонентов через запятую в индексы compositeNames.
func (c *Composite) nameIndices(list string) []int {
	if list == "" {
		return nil
	}
	var idx []int
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		for i, n := range compositeNames {
			if n == name {
				idx = append(idx, i)
				break
			}
		}
	}
	return idx
}

// OscVetoTrh возвращает порог защитного вето (≥0; если не задан — дефолт 0.6).
func (c *Composite) OscVetoTrh() float64 {
	if c.OscVetoThr > 0 {
		return c.OscVetoThr
	}
	return 0.6
}

func (c *Composite) detail(cs []Candle) string {
	return c.detailFromScores(c.ComponentsCandles(cs))
}

// detailFromScores формирует объяснение из уже рассчитанных компонентов: это
// позволяет не пересчитывать все 14 индикаторов ради строки reason.
func (c *Composite) detailFromScores(vals []float64) string {
	var s string
	for i, n := range compositeNames {
		if i > 0 {
			s += " "
		}
		if i < len(vals) {
			s += fmt.Sprintf("%s %+.2f", n, vals[i])
		}
	}
	return s
}

// ---------------- legacy-путь по ряду цен закрытия (для совместимости/тестов) ----------------
// Производственный вызов идёт через свечной Evaluate; эти методы считают те же 6
// ценовых компонентов с равными весами, но без свечных (нет High/Low).

// Score возвращает среднее 6 ценовых компонентов в [-1, 1] (legacy).
func (c *Composite) Score(prices []float64) float64 {
	n := len(prices)
	if n < c.need() {
		return 0
	}
	sc := []float64{
		trendScore(prices, c.Fast, c.Slow),
		rsiScore(prices, c.RSI),
		macdScore(prices, c.MACDFast, c.MACDSlow, c.MACDSignal),
		momentumScore(prices, c.Momentum),
		rangeScore(prices, c.RangePeriod),
		bollScore(prices, c.BollPeriod, c.BollMult),
	}
	return meanScore(sc)
}

// ScoreVol возвращает legacy-балл, подтверждённый объёмом.
func (c *Composite) ScoreVol(prices, volumes []float64) float64 {
	base := c.Score(prices)
	if base == 0 {
		return 0
	}
	return clamp(base*volumeConfirm(volumes), -1, 1)
}

func (c *Composite) Signal(prices []float64) (Signal, string) {
	if len(prices) < c.need() {
		return Hold, fmt.Sprintf("недостаточно данных (нужно >= %d свечей, есть %d)", c.need(), len(prices))
	}
	sc := c.Score(prices)
	sig := Hold
	switch {
	case sc >= c.BuyThr:
		sig = Buy
	case sc <= -c.SellThr:
		sig = Sell
	}
	return sig, fmt.Sprintf("композит %+.2f", sc)
}

// Components возвращает legacy-карту 6 ценовых компонентов.
func (c *Composite) Components(prices []float64) map[string]float64 {
	if len(prices) < c.need() {
		return nil
	}
	return map[string]float64{
		"тренд":    trendScore(prices, c.Fast, c.Slow),
		"RSI":      rsiScore(prices, c.RSI),
		"MACD":     macdScore(prices, c.MACDFast, c.MACDSlow, c.MACDSignal),
		"мом":      momentumScore(prices, c.Momentum),
		"диапазон": rangeScore(prices, c.RangePeriod),
		"бол":      bollScore(prices, c.BollPeriod, c.BollMult),
	}
}

func meanScore(sc []float64) float64 {
	if len(sc) == 0 {
		return 0
	}
	var sum float64
	for _, v := range sc {
		sum += v
	}
	return sum / float64(len(sc))
}

// volumeConfirm возвращает множитель [~0.85, 1.15] уверенности по объёму:
// существенный рост объёма подтверждает движение, резкий спад — ослабляет.
func volumeConfirm(volumes []float64) float64 {
	n := len(volumes)
	if n < 10 {
		return 1
	}
	k := 5
	recent := sumVol(volumes, n-k, n)
	earlier := sumVol(volumes, n-2*k, n-k)
	if earlier <= 0 {
		return 1
	}
	ratio := recent / earlier
	switch {
	case ratio >= 1.25:
		return 1.15
	case ratio <= 0.7:
		return 0.85
	default:
		return 1
	}
}

func sumVol(v []float64, a, b int) float64 {
	var s float64
	for i := a; i < b; i++ {
		s += v[i]
	}
	return s
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

// RecentVol возвращает среднемодульное относительное изменение цены за последние
// ~14 баров — простую оценку волатильности (используется как масштаб для нормировки
// сигналов и для ориентиров stop-loss/take-profit).
func RecentVol(prices []float64) float64 {
	return recentVol(prices)
}

func recentVol(prices []float64) float64 {
	n := len(prices)
	k := 14
	if n-1 < k {
		k = n - 1
	}
	if k <= 0 {
		return 0.02
	}
	var s float64
	for i := n - k; i < n; i++ {
		if prices[i-1] > 0 {
			s += math.Abs(prices[i]-prices[i-1]) / prices[i-1]
		}
	}
	return s / float64(k)
}

// trendScore — цена относительно медленной SMA: >0 при цене выше тренда.
// Порог нормировки подстраивается под волатильность бумаги: в волатильном
// инструменте то же отклонение — это шум, а не сигнал (vol-targeting).
func trendScore(prices []float64, fast, slow int) float64 {
	s := SMA(prices, slow)
	last := prices[len(prices)-1]
	if s <= 0 {
		return 0
	}
	scale := 0.01 + 2*recentVol(prices)
	return clamp((last-s)/s/scale, -1, 1)
}

func rsiScore(prices []float64, period int) float64 {
	r := RSI(prices, period)
	if math.IsNaN(r) {
		return 0
	}
	return clamp((r-50)/35, -1, 1)
}

func macdScore(prices []float64, fast, slow, sig int) float64 {
	line := MACDLine(prices, fast, slow)
	sl := EMA(line, sig)
	last := len(prices) - 1
	hist := line[last] - sl[last]
	scale := prices[last] * 0.02
	if scale == 0 {
		return 0
	}
	return clamp(hist/scale, -1, 1)
}

func momentumScore(prices []float64, period int) float64 {
	if len(prices) < period+1 {
		return 0
	}
	prev := prices[len(prices)-1-period]
	last := prices[len(prices)-1]
	if prev <= 0 {
		return 0
	}
	scale := 0.01 + 1.5*recentVol(prices)
	return clamp((last-prev)/prev/scale, -1, 1)
}

// rangeScore — позиция последней цены внутри диапазона за период (аналог %K).
func rangeScore(prices []float64, period int) float64 {
	n := len(prices)
	if n < period+1 {
		return 0
	}
	window := prices[n-period-1 : n-1]
	lo, hi := window[0], window[0]
	for _, p := range window {
		if p < lo {
			lo = p
		}
		if p > hi {
			hi = p
		}
	}
	last := prices[n-1]
	if hi == lo {
		return 0
	}
	return clamp((last-lo)/(hi-lo)*2-1, -1, 1)
}

// bollScore — положение цены относительно полос Боллинджера (возврат к среднему):
// >0 когда цена у нижней полосы (недорого), <0 — у верхней (дорого).
func bollScore(prices []float64, period int, mult float64) float64 {
	n := len(prices)
	mid, upper, lower := BollingerBands(prices, period, mult, n-1)
	if math.IsNaN(mid) || upper == lower {
		return 0
	}
	posB := (prices[n-1] - lower) / (upper - lower)
	return clamp((0.5-posB)*2, -1, 1)
}
