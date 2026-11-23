package aistrat

import (
	"math"
	"time"
)

// forecast.go — прогноз цены на оставшуюся часть торгового дня для страницы ИИ-модуля.
// На странице график за сегодня: реальные бары дня рисуются синей линией, а поверх —
// от последней реальной цены до 00:00 (полночи по МСК) жёлтой линией рисуется ПРОГНОЗ.
// Если обучена отдельная нейросеть прогноза (см. forecast_net.go), линия строится
// авторегрессионно: сеть предсказывает доходность следующего бара по окну последних
// доходностей и времени суток — прогноз реалистичный, с моментумом и внутридневной
// динамикой. Без сети — гладкая траектория к целевой цене последней рекомендации
// (BUY → TargetPrice, SELL → StopLoss, иначе флэт). Так график с первой минуты
// сессии закрывает ВЕСЬ торговый день целиком (до 00:00).

// mskZone — фиксированный часовой пояс МСК (+03:00, без перехода на летнее время).
// Все времена бара/прогноза пакет хранит и сериализует ПО МСК: свечи дня на диске
// лежат вперемешку смещений ("…Z" и "…+03:00" — один и тот же момент), а внутридневные
// «минуты сессии» (t.Hour()*60+…) и прогноз считаются именно по МСК. Нормализация
// к mskZone (в decodeLine и загрузке дня) даёт каноническую запись "+03:00" и
// согласует расчёт с отрисовкой (toMin приводит момент к МСК).
var mskZone = time.FixedZone("MSK", 3*60*60)

// ForecastPoint — точка прогнозной линии цены.
type ForecastPoint struct {
	Time  string  `json:"time"`  // RFC 3339, целевое время закрытия прогнозной свечи
	Price float64 `json:"price"` // прогнозная цена закрытия бара
	// Lo/Hi — квантильный конус распределения «похожих дней» (15/85%): честный
	// разброс исходов вокруг центральной линии. 0 — конуса нет (старые данные).
	Lo               float64 `json:"lo,omitempty"`
	Hi               float64 `json:"hi,omitempty"`
	networkSaturated bool
}

// SessionEnd — время конца торгового дня: 00:00 следующих суток (МСК, локаль day).
// Прогноз и график на странице растягиваются до полночи.
func SessionEnd(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location()).AddDate(0, 0, 1)
}

// Forecast строит прогноз цены тикера за оставшуюся часть торгового дня: от последнего
// реального бара (DayBars) до 00:00, шаг = cfg.AnalysisIntervalMin. Последний прогнозный
// бар — строго до полуночи (чтобы не было точки 00:00, которая на оси дня уходит в начало).
// Это синоним ForecastAt с нулевой точкой отсечки (прогноз по всем барам дня).
func (s *AIStrategy) Forecast(day time.Time, ticker string) []ForecastPoint {
	return s.ForecastAt(day, ticker, time.Time{})
}

// barsAtOrBefore selects only source candles whose closes are available at at.
// Zero-duration legacy raw records use the documented one-minute source contract.
// The returned slice owns its storage; the input is never filtered in place.
func barsAtOrBefore(bars []BarRecord, at time.Time) []BarRecord {
	if at.IsZero() {
		return append([]BarRecord(nil), bars...)
	}
	out := make([]BarRecord, 0, len(bars))
	for _, b := range bars {
		minutes := forecastSourceMinutes(b)
		if minutes > 0 && minutes <= 1440 && !b.Bar.Time.IsZero() && !b.Bar.Time.Add(time.Duration(minutes)*time.Minute).After(at) {
			out = append(out, b)
		}
	}
	return out
}

// ForecastAt — прогноз цены тикера, построенный «на момент at» (точка времени, на которую
// считается прогноз): используются завершённые интервалы анализа, доступные к at.
// На выходе остаются точки строго позже at. Нулевой at — текущий/полный дневной
// вид (= Forecast). Веса моделей берутся текущие: один cutoff рыночных баров
// не доказывает историческую доступность обучения и не является OOS-проверкой.
func (s *AIStrategy) ForecastAt(day time.Time, ticker string, at time.Time) []ForecastPoint {
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	day = day.In(mskZone)
	source, sp := s.forecastSourceLocked(day, ticker, at)
	if source.Issue != "" {
		return nil
	}
	return s.forecastAtLocked(day, ticker, at, sp)
}

// Caller holds forecastMu and has checked the selected source before any cache.
func (s *AIStrategy) forecastAtLocked(day time.Time, ticker string, at time.Time, sp *shapeProfile) []ForecastPoint {
	// Короткий кэш ГОТОВОГО прогноза: между 5-секундными опросами дашборда прогноз почти
	// не меняется, и не надо пересчитывать его для каждого тикера из /api/market и
	// /api/ai-strategy/forecasts — иначе блок «Рынок» (и график под ним) тонет в тяжёлом
	// расчёте (чтение raw + shape/нейросеть) для всех бумаг и не успевает загрузиться.
	atKey := "0"
	if !at.IsZero() {
		atKey = at.UTC().Format(time.RFC3339Nano)
	}
	cutoff := forecastCutoff(day, at, time.Now())
	key := fcKey{epoch: s.forecastEpoch.Load(), day: day.Format("2006-01-02"), ticker: ticker, at: atKey}
	if p, ok := s.forecastCacheGet(key); ok {
		return forecastAfter(p, cutoff)
	}
	computeAt := at
	if at.IsZero() && !cutoff.IsZero() {
		computeAt = cutoff
	}
	pts := s.forecastFromSelectedInput(day, ticker, computeAt, s.DayBars(day, ticker), sp)
	s.forecastCachePut(key, pts)
	return forecastAfter(pts, cutoff)
}

// forecastAtCompute — тяжёлый (не закешированный) расчёт прогноза «на момент at».
// Отдельно от ForecastAt, чтобы кэширование готового результата не жонглировало локом
// прогнозного состояния вокруг дорогого чтения raw + построения shape/нейросети.
func (s *AIStrategy) forecastAtCompute(day time.Time, ticker string, at time.Time) []ForecastPoint {
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	return s.forecastFromInput(day, ticker, at, s.DayBars(day, ticker))
}

// Shared mathematical path for ordinary forecasts and detached offline replay.
// The caller supplies the observations; this method has no storage access.
func (s *AIStrategy) forecastFromInput(day time.Time, ticker string, at time.Time, records []BarRecord) []ForecastPoint {
	source, sp := s.forecastSourceLocked(day, ticker, at)
	if source.Issue != "" {
		return nil
	}
	return s.forecastFromSelectedInput(day, ticker, at, records, sp)
}

func (s *AIStrategy) forecastFromSelectedInput(day time.Time, ticker string, at time.Time, records []BarRecord, sp *shapeProfile) []ForecastPoint {
	// Смещение дня приводим к МСК: time.Parse("2006-01-02") отдаёт UTC, и без этого
	// time.Date(..., day.Location()) сериализовал бы прогнозные минуты дня (по МСК) как
	// UTC — со сдвигом +3ч и «обёртыванием» хвоста за полночь в начало графика.
	day = day.In(mskZone)
	at = forecastClock(day, at)

	return s.forecastFromClosedInput(day, ticker, at, s.forecastInputAt(day, records, at), sp)
}

func (s *AIStrategy) forecastFromClosedInput(day time.Time, ticker string, at time.Time, bars []BarRecord, sp *shapeProfile) []ForecastPoint {
	day = day.In(mskZone)
	if len(bars) == 0 {
		return nil
	}
	last := bars[0]
	for _, b := range bars {
		if b.Bar.Time.After(last.Bar.Time) {
			last = b
		}
	}

	stepMin := s.cfg.AnalysisIntervalMin
	if stepMin < 1 {
		stepMin = 1
	}
	end := SessionEnd(day)
	endMin := 24 * 60

	// Бары анализа (шаг stepMin) из сырых дня: закрытия и минута с начала суток.
	closes, mins := analysisCloses(bars, stepMin)
	if len(closes) == 0 {
		return nil
	}
	lastMin := mins[len(mins)-1]
	startMin := lastMin + stepMin
	if startMin >= endMin {
		return nil
	}

	// Shape calibration is indexed by elapsed forecast horizon. Network
	// calibration is indexed by the feature anchor's hour. They are not
	// interchangeable, even though both are stored as 24-value tables.
	shapeBias := s.calibReadShape(ticker)

	// Предпочтительный путь — профиль «типичного» дня (shape prior): реалистичная
	// линия с учётом прошлых дней/недель и общего вида поведения акции (см. shape.go).
	// Если по тикеру мало истории для надёжного профиля — откат на нейросеть.
	if sp != nil {
		pts := s.shapeForecast(sp, day, closes, mins, stepMin, startMin, endMin, ticker, shapeBias)
		return forecastPoints(day, stepMin, pts)
	}

	// Предпочтительный путь — отдельная нейросеть прогноза графика (если обучена).
	if s.fnet != nil {
		return s.fnet.forecastDay(day, closes, mins, stepMin, s.calibRead(ticker))
	}

	// Запасной путь — гладкий прогноз к целевой цене последней рекомендации.
	anchor := last.Bar.Close
	haveAnchor := false
	if r, ok := s.recs[ticker]; ok && recommendationKnownAt(r, day, at) {
		if r.Action == "BUY" && r.TargetPrice > 0 {
			anchor, haveAnchor = r.TargetPrice, true
		} else if r.Action == "SELL" && r.StopLoss > 0 {
			anchor, haveAnchor = r.StopLoss, true
		}
	}
	lastAvailable := last.Bar.Time.Add(time.Duration(stepMin) * time.Minute)
	span := end.Sub(lastAvailable).Minutes()
	var out []ForecastPoint
	for _, m := range progressMins(lastMin, stepMin, endMin) {
		cur, ok := forecastTargetTime(day, m, stepMin)
		if !ok {
			continue
		}
		progress := 1.0
		if span > 0 {
			progress = cur.Sub(lastAvailable).Minutes() / span
			if progress > 1 {
				progress = 1
			}
		}
		e := progress * progress * (3 - 2*progress)
		price := last.Bar.Close
		if haveAnchor {
			price = last.Bar.Close + (anchor-last.Bar.Close)*e
		}
		price = roundSig(price)
		out = append(out, ForecastPoint{Time: cur.Format(time.RFC3339), Price: price})
	}
	return out
}

// analysisCloses агрегирует сырые бары (1м) до баров шага stepMin: закрытие — последнее
// в бакете, минута — начало бакета. Возвращает закрытия и минуты анализа-баров.
func analysisCloses(bars []BarRecord, stepMin int) ([]float64, []int) {
	if stepMin < 1 {
		stepMin = 1
	}
	// индексы последнего бара по бакету (детерминированно, по возрастанию времени)
	type item struct {
		close float64
		min   int
	}
	byBucket := map[int]item{}
	var order []int
	for _, b := range bars {
		t := b.Bar.Time
		min := t.Hour()*60 + t.Minute()
		bucket := (min / stepMin) * stepMin
		if _, ok := byBucket[bucket]; !ok {
			order = append(order, bucket)
		}
		byBucket[bucket] = item{close: b.Bar.Close, min: bucket}
	}
	sortInts(order)
	closes := make([]float64, 0, len(order))
	mins := make([]int, 0, len(order))
	for _, bucket := range order {
		it := byBucket[bucket]
		if it.close > 0 {
			closes = append(closes, it.close)
			mins = append(mins, it.min)
		}
	}
	return closes, mins
}

// sortInts — простейшая сортировка вставками (бакетов немного, она не критична).
func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// progressMins — минуты с начала суток от start до end (исключая end) с шагом step.
func progressMins(start, step, end int) []int {
	var out []int
	for m := start + step; m < end; m += step {
		out = append(out, m)
	}
	return out
}

// realizedVol — средняя абсолютная доходность соседних бар анализа (масштаб шума
// при генерации прогноза сетью).
func realizedVol(closes []float64) float64 {
	if len(closes) < 2 {
		return 0
	}
	sum, n := 0.0, 0
	for i := 1; i < len(closes); i++ {
		if closes[i-1] > 0 {
			sum += math.Abs(closes[i]/closes[i-1] - 1)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}
