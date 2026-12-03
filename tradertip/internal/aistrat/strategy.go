package aistrat

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/strategy"
)

// AIStrategy — Блоки 4/5. Тонкая обёртка-стратегия, которую движок вызывает на каждый
// бар. Связывает три блока в конвейер:
//
//	OnTick (движок)  →  запись в DataRecorder (Блок 1)
//	                 →  BuildFeatures + TradingModel.Predict (Блок 3)
//	                 →  реально-временная рекомендация (Блок 5)
//	CloseDay (EOD)   →  DayAnalyzer размечает день (Блок 2)
//	                 →  TradingModel.train() на скользящем окне + валидация
//	                 →  SaveModel (персистентность Блок 3/6)
//
// Интеграционные точки существующей программы (Блок 6):
//   - engine_cycle.go (Cycle): для каждой котировки собираем BarRecord и зовём
//     aiStrategy.OnTick(ticker, candles, strats);
//   - main.go: создаём AIStrategy из флага --ai-strategy и держим ссылку в движке;
//   - web.go: регистрируем страницу /ai-strategy (графики точек входа/выхода).
//
// Потокобезопасность: OnTick может вызываться из цикла движка, а рекомендации читать
// web-handler, поэтому всё состояние защищено mutex'ом.

// fcTTL — срок жизни кэшированного прогноза графика (см. AIStrategy.forecastCache).
// Достаточно короткий, чтобы прогноз успевал за растущими в течение дня барами, но
// заметно больше 5-секундного опроса дашборда — иначе расчёт для всех тикеров всё равно
// дублировался бы каждый цикл и блок «Рынок» снова тонул.
const fcTTL = 15 * time.Second

// fcKey — ключ кэша прогноза: день, тикер и минута точки at (at.IsZero() → "0").
type fcKey struct {
	epoch  uint64
	day    string
	ticker string
	at     string
}

// fcItem — запись кэша прогноза: момент расчёта и готовые точки.
type fcItem struct {
	at     time.Time
	points []ForecastPoint
}

// planItem — запись кэша ГОТОВОГО плана «ИИ-прогноз»: момент расчёта и сам план.
type planItem struct {
	at   time.Time
	plan *ForecastTradePlan
}

type AIStrategy struct {
	cfg                Config
	rec                *DataRecorder
	anl                *DayAnalyzer
	mdl                *TradingModel
	modelStorageID     string // model hash observed at startup or last successful publication
	storageError       string
	forecastStoreID    string // protected by forecastMu; storage identity, not fit provenance
	forecastStoreError string // protected by forecastMu
	log                func(string)
	// fnet — отдельная нейросеть прогноза графика (см. forecast_net.go). nil, если
	// модель ещё не обучена (тогда прогноз на странице — гладкий к целевой цене).
	fnet *fnet
	// fCalib — самообученная калибровка смещения прогноза (walk-forward, см.
	// forecast_wserf.go): средняя ошибка (прогноз−факт) по (тикер, час суток),
	// вычитается из выхода сети, чтобы убрать устойчивое систематическое смещение.
	fCalib *fCalibStore
	// sCalib — калибровка смещения SHAPE-прогноза (walk-forward оценка --shape-eval,
	// см. shape_wserf.go): та же структура, но накопленная по ошибкам основного
	// shape-графика, а не нейросети. Если есть — shape-путь применяет её (своя
	// инструментальная ошибка точнее чужой); иначе fallback на fCalib.
	sCalib *fCalibStore
	// shapes — статистические профили «типичного» внутридневного движения по тикерам
	// (см. shape.go): остаток типичного пути → реалистичный прогноз с учётом прошлых
	// дней/недель и общего вида поведения акции. Заполняются при Open/CloseDay.
	shapes map[string]*shapeProfile
	// shapesLock — отдельный мьютекс под картой профилей: чтение профиля (Forecast)
	// и его подмена (refreshShapes) идут часто и не должны блокировать рекомендации.
	shapesLock          sync.RWMutex
	shapeRefreshMu      sync.Mutex           // serialize detached profile builds
	startupShapes       *startupShapeRefresh // guarded by shapeRefreshMu
	shapeHistoryID      string               // protected by shapesLock; a read receipt, not fit provenance
	shapeHistoryError   string               // protected by shapesLock
	shapeHistoryQuality ShapeHistoryQuality  // protected by shapesLock

	// forecastMu — мьютекс ПРОГНОЗНОГО состояния (fnet + recs). Прогнозные чтения
	// (ForecastAt/ReversalPlanAt/ForecastTradePlan* — страницы /ai-strategy и /ai-forecast)
	// берут forecastMu.RLock(), НЕ s.mu: тяжёлое фоновое переобучение модели (TrainBackfill,
	// стартовая сверка) долго держит s.mu.Lock, но прогнозное состояние не трогает — без этого
	// страницы «ИИ-прогноз»/«ИИ-модуль» висели бы на «загрузка…» всё время обучения. Писатели
	// fnet и recs берут forecastMu.Lock (коротко), соблюдая порядок s.mu → forecastMu.
	forecastMu    sync.RWMutex
	forecastEpoch atomic.Uint64

	// forecastCache — мемо-кэш ГОТОВЫХ прогнозов графика (см. ForecastAt). Прогноз дорогой
	// (чтение raw-файла тикера + построение shape/нейросети), а между 5-секундными опросами
	// дашборда почти не меняется. Без кэша /api/market и /api/ai-strategy/forecasts считали бы
	// прогноз для КАЖДОГО тикера на каждый опрос — при 112 бумагах блок «Рынок» (и график под
	// ним) тонул и не успевал загрузиться. Короткий TTL держит прогноз свежим (см. fcTTL).
	forecastCacheMu sync.Mutex
	forecastCache   map[fcKey]fcItem

	// planCache — мемо-кэш ГОТОВОГО плана «ИИ-прогноз» (ForecastTradePlan: прогнозная кривая +
	// live-реверс + выбор пар). Кривая кэшируется отдельно (forecastCache), но мердж/реверс/
	// optimalPairs пересчитывались на каждый вызов — блок «Рынок» (/api/market) звал план для
	// КАЖДОГО тикера на каждый 5-секундный опрос. Кэш плана (fcTTL) убирает этот расчёт.
	planCacheMu sync.Mutex
	planCache   map[fcKey]planItem
	// planRefreshing/planRefreshMu — single-flight фонового освежения протухшего плана
	// (stale-while-revalidate в ForecastTradePlan): по ключу пересчитывает одна горутина.
	planRefreshMu  sync.Mutex
	planRefreshing map[fcKey]bool

	mu                     sync.RWMutex
	sandboxAdmissionMu     sync.RWMutex
	sandboxAdmission       *sandboxModelGeneration
	sandboxRecommendations map[string]*RecommendationObservation
	labelMu                sync.Mutex              // destructive relabelling is single-flight
	catchUpClassifier      *catchUpClassifierStage // guarded by labelMu
	catchUpMu              sync.Mutex              // whole background workflow, including phase recovery
	catchUpHistory         *catchUpHistory         // guarded by catchUpMu
	lifecycleMu            sync.Mutex              // recorder Open/reopen/flush and complete EOD ownership
	finalizationMu         sync.RWMutex
	finalizationState      FinalizationStatus
	// последний бар на тикер (нужен как prev для признаков).
	last map[string]*BarRecord
	// реально-временные рекомендации (Блок 5), последнее предсказание на тикер.
	recs                map[string]Recommendation
	recommendationAudit *recommendationAuditState // optional bounded original-input evidence; not model parameters
	// accStore — пер-тикерная историческая точность ИИ-модуля ([T320] пункт 5):
	// копится на валидации после каждого обучения, весит гейт/размер байпасов
	// «сильный сигнал ИИ» в движке. Персистентна: models/ticker_accuracy.json.
	accStore *TickerAccuracyStore
	// накопленный размеченный датасет за окно обучения (в памяти + на диске).
	dataset []LabeledBar
	// Completed archive commits observed in this process; not a fit count.
	eodRuns int
	running bool

	stratSetVal *strategy.Set
}

// Recommendation — реально-временная рекомендация по тикеру (Блок 5).
type Recommendation struct {
	SourceVolumeReceiptID string      `json:"sourceVolumeReceiptID,omitempty"`
	BarBegin              time.Time   `json:"bar_begin,omitempty"`
	DataAvailableAt       time.Time   `json:"data_available_at,omitempty"`
	Coverage              BarCoverage `json:"coverage"`
	Ticker                string      `json:"ticker"`
	Time                  time.Time   `json:"time"`   // время получения текущего наблюдения
	Action                string      `json:"action"` // BUY / SELL / HOLD
	Confidence            float64     `json:"confidence"`
	Price                 float64     `json:"price"` // текущая (последняя) цена
	TargetPrice           float64     `json:"target_price"`
	StopLoss              float64     `json:"stop_loss"`
	Source                string      `json:"source"`  // "ai-strategy"
	Trained               bool        `json:"trained"` // модель уже обучена (иначе режим «сбор данных»)
	Probs                 Prob        `json:"probs"`   // P(buy/sell/hold)
	// VetoReason — причина гашения рекомендации гейтом «покупка только у минимума»
	// (applyMinGate); пусто — рекомендация прошла без вето.
	VetoReason string `json:"veto_reason,omitempty"`
}

// newAIStrategyState allocates owned local state without filesystem reads or jobs.
func newAIStrategyState(cfg Config, log func(string)) *AIStrategy {
	cfg = cfg.Clone()
	if log == nil {
		log = func(string) {}
	}
	s := &AIStrategy{
		cfg: cfg,
		rec: NewDataRecorder(cfg, log),
		anl: NewDayAnalyzer(cfg, nil, log),
		mdl: NewTradingModel(cfg.Model, FeatureDim(cfg)),
		log: log,
		// A forecast network is installed only by loading/training. Random
		// initialization is an optimizer seed, never an available forecast.
		last:           map[string]*BarRecord{},
		recs:           map[string]Recommendation{},
		shapes:         map[string]*shapeProfile{},
		forecastCache:  map[fcKey]fcItem{},
		planCache:      map[fcKey]planItem{},
		planRefreshing: map[fcKey]bool{},
		stratSetVal:    strategy.NewSet(strategy.SetConfig{}),
	}
	s.mdl.SetStrategyNames(cfg.StrategyNames)
	s.accStore = NewTickerAccuracyStore(s.tickerAccPath())
	return s
}

// stratSet — набор стратегий системы для оценки силы сигнала на каждом баре.
// Используется ИИ-модулем автономно (одинаково и для обучения, и для прогноза),
// поэтому порядок признаков стратегий всегда синхронизирован с Names() набора.
func (s *AIStrategy) stratSet() *strategy.Set { return s.stratSetVal }

// forecastCacheGet — прогноз из кэша, если он свежий (моложе fcTTL). Просроченная запись
// удаляется. Отдельный forecastCacheMu, а не forecastMu: доступ к кэшу по короткому локеру
// не должен сериализоваться с тяжёлым расчётом прогноза.
func (s *AIStrategy) forecastCacheGet(key fcKey) ([]ForecastPoint, bool) {
	s.forecastCacheMu.Lock()
	defer s.forecastCacheMu.Unlock()
	c, ok := s.forecastCache[key]
	if !ok || time.Since(c.at) > fcTTL {
		delete(s.forecastCache, key)
		return nil, false
	}
	return append([]ForecastPoint(nil), c.points...), true
}

// forecastCachePut — сохранить посчитанный прогноз. Кэш ограничиваем по размеру: при
// переполнении чистим просроченные записи (ключи тикер×день×at не могут расти безгранично).
func (s *AIStrategy) forecastCachePut(key fcKey, pts []ForecastPoint) {
	s.forecastCacheMu.Lock()
	defer s.forecastCacheMu.Unlock()
	if len(s.forecastCache) > 512 {
		for k, v := range s.forecastCache {
			if time.Since(v.at) > fcTTL {
				delete(s.forecastCache, k)
			}
		}
	}
	s.forecastCache[key] = fcItem{at: time.Now(), points: append([]ForecastPoint(nil), pts...)}
}

// planCacheGetTouched — готовый план «ИИ-прогноз» из кэша + флаг свежести. В отличие от
// обычного TTL-кэша, ПРОСРОЧЕННЫЙ план НЕ удаляем, а возвращаем (stale): чтобы /api/market
// мгновенно отдал прежний результат, а освежил его фоном (stale-while-revalidate). ok=false
// значит «плана ещё нет» (рестарт/мало данных) — тогда считаем синхронно.
func (s *AIStrategy) planCacheGetTouched(key fcKey) (plan *ForecastTradePlan, fresh bool, ok bool) {
	s.planCacheMu.Lock()
	defer s.planCacheMu.Unlock()
	c, exists := s.planCache[key]
	if !exists {
		return nil, false, false
	}
	return cloneForecastPlan(c.plan), time.Since(c.at) <= fcTTL, true
}

// planRefreshMark — single-flight фонового освежения плана по ключу: true, если освежение
// надо запустить (ещё не идёт). Иначе false — уже пересчитывается другой горутиной.
func (s *AIStrategy) planRefreshMark(key fcKey) bool {
	s.planRefreshMu.Lock()
	defer s.planRefreshMu.Unlock()
	if s.planRefreshing[key] {
		return false
	}
	s.planRefreshing[key] = true
	return true
}

// planRefreshDone — снять метку освежения ключа (по завершении фонового пересчёта).
func (s *AIStrategy) planRefreshDone(key fcKey) {
	s.planRefreshMu.Lock()
	defer s.planRefreshMu.Unlock()
	delete(s.planRefreshing, key)
}

// planCachePut — сохранить посчитанный план (только не-nil). При переполнении чистим
// просроченные записи (тот же TTL, что у кривой прогноза — см. fcTTL).
func (s *AIStrategy) planCachePut(key fcKey, plan *ForecastTradePlan) {
	if plan == nil {
		return
	}
	s.planCacheMu.Lock()
	defer s.planCacheMu.Unlock()
	if len(s.planCache) > 512 {
		for k, v := range s.planCache {
			if time.Since(v.at) > fcTTL {
				delete(s.planCache, k)
			}
		}
	}
	s.planCache[key] = planItem{at: time.Now(), plan: cloneForecastPlan(plan)}
}

func cloneForecastPlan(plan *ForecastTradePlan) *ForecastTradePlan {
	if plan == nil {
		return nil
	}
	owned := *plan
	owned.Points = append([]ForecastTradePoint(nil), plan.Points...)
	return &owned
}

// ProcessCandles — точка интеграции Блоков 4/5: движок (или фоновый цикл main)
// отдаёт окно свечей СБОРА по тикеру (обычно 1м). Модуль:
//  1. пишет сырые бары сбора в DataRecorder (Блок 1, архив на тонком шаге);
//  2. агрегирует их до cfg.AnalysisIntervalMin (напр. 5м) и считает на этом шаге
//     14 индикаторов + выходы набора стратегий (анализ-бары);
//  3. предсказывает действие моделью по последнему анализ-бару и обновляет
//     реально-временную рекомендацию.
//
// То есть сбор идёт каждую минуту, а точки входа/разметка и признаки модели — на
// 5-минутном шаге (горизонт разметки 12 баров = 1 час, как в исходной настройке).
//
// bars — свечи с полным OHLCV+Time (движок конвертирует из своего источника).
func (s *AIStrategy) ProcessCandles(ticker string, bars []Bar) *Recommendation {
	return s.ProcessCandlesAt(ticker, bars, sourceInterval(bars), time.Now())
}

// resampleBarsToMin агрегирует бары сбора в бары анализа: группирует по целому
// AnalysisIntervalMin (время юзаем как начало группы) и берёт Open первого бара,
// максимум High, минимум Low, последние Close/Time, сумму Volume.
func resampleBarsToMin(bars []Bar, min int) []Bar {
	source := sourceInterval(bars)
	out, _, err := ResampleClosed(bars, source, min, historicalCoverageEnd(bars, source))
	if err != nil {
		return nil
	}
	return out
}

// buildRecords строит BarRecord'ы по бару с шагом как в bars (без агрегации):
// для каждого бара окна считает 14 индикаторов и выходы набора стратегий.
// Архив OHLCV использует rawObservations и не зависит от прогрева индикаторов.
func (s *AIStrategy) buildRecords(ticker string, bars []Bar) []BarRecord {
	if len(bars) == 0 {
		return nil
	}
	return s.makeRecords(ticker, bars)
}

// analyze — главный шаг анализа: агрегирует сырые бары сбора (1м) до
// cfg.AnalysisIntervalMin и строит анализ-бары (индикаторы + стратегии). Именно
// на этих барах размечаются точки входа и считаются признаки модели.
func (s *AIStrategy) analyze(ticker string, collection []Bar) []BarRecord {
	if len(collection) == 0 {
		return nil
	}
	abars := resampleBarsToMin(collection, s.cfg.AnalysisIntervalMin)
	return s.makeRecords(ticker, abars)
}

// AnalyzeBars — публичный доступ к анализу (агрегация сбора → анализ-бары).
func (s *AIStrategy) AnalyzeBars(ticker string, collection []Bar) []BarRecord {
	return s.analyze(ticker, collection)
}

// analyzeIsolated — анализ на СОБСТВЕННОМ экземпляре набора стратегий: реплей
// грида («Подобрать сейчас») не должен трогать общий s.stratSetVal (живой движок
// гоняет по нему рекомендации concurrently — иначе гонка данных и искажение
// live-рекомендаций; найдено разбором зависания цикла 05.10.2026).
// SetStrategyNames не вызывается: набор строится с теми же именами, что и у
// живого, порядок признаков модели не меняется.
func (s *AIStrategy) analyzeIsolated(ticker string, collection []Bar) []BarRecord {
	if len(collection) == 0 {
		return nil
	}
	set := strategy.NewSet(strategy.SetConfig{}) // тот же состав/порядок, что и stratSetVal
	abars := resampleBarsToMin(collection, s.cfg.AnalysisIntervalMin)
	return s.makeRecordsWith(ticker, abars, set)
}

// windowKnifeLows — число нисходящих минимумов («падений» падающего ножа) в окне
// свечей: признак модели (BarRecord.KnifeLows), чтобы GBM училась входить по «падающему
// ножу» только после набора минимумов, а не на первом падении (см. descendingMinima).
func windowKnifeLows(win []strategy.Candle) int {
	lows := make([]float64, len(win))
	for i, c := range win {
		lows[i] = c.Low
	}
	return descendingMinima(lows)
}

// ctxRetHorizons — горизонты «вектора развития» в барах анализа (5м): 5м, 10м, 30м,
// 1ч, 2ч, 4ч назад от текущего бара. Индексы CtxRets (12.10.2026 — признаки много-
// масштабного контекста: ситуация не только «в моменте», но и минут/часы назад).
var ctxRetHorizons = [6]int{1, 2, 6, 12, 24, 48}

// dayKeyOf — календарный день бара (МСК) одним числом ГГГГММДД.
func dayKeyOf(t time.Time) int {
	t = t.In(mskZone)
	return t.Year()*10000 + int(t.Month())*100 + t.Day()
}

// ctxState — состояние сессии при построении «вектора развития» по ряду баров
// (ctxFillBar): календарный день (МСК), открытие/экстремумы сессии на текущий
// момент и сессионные якоря (закрытия предыдущих сессий из сырого архива).
type ctxState struct {
	dayKey               int
	open, lo, hi         float64
	prevClose, weekClose float64
}

// ctxFillBar — «вектор развития» бара i ряда series (по возрастанию времени,
// много-сессионного): возвраты на горизонтах ctxRetHorizons (каузально — только
// предыдущие бары ряда, включая предыдущие сессии), гэп открытия сессии к закрытию
// предыдущей (GapPct), ходы от закрытия предыдущей сессии («день назад», RetDayPct)
// и 5-й сессии назад («неделю назад», RetWeekPct) и положение закрытия в диапазоне
// текущей сессии (PosDay). st — состояние ряда (пустое перед первым баром).
func (s *AIStrategy) ctxFillBar(ticker string, st *ctxState, series []Bar, i int) (rets [6]float64, gap, retDay, retWeek, posDay float64) {
	return fillFeatureContext(ticker, st, series, i, s.rec.sessionAnchors)
}

func fillFeatureContext(ticker string, st *ctxState, series []Bar, i int, anchors func(string, time.Time) (float64, float64)) (rets [6]float64, gap, retDay, retWeek, posDay float64) {
	posDay = 0.5
	bar := series[i]
	c := bar.Close
	if c <= 0 {
		return
	}
	dk := dayKeyOf(bar.Time)
	if dk != st.dayKey {
		st.dayKey = dk
		st.open, st.lo, st.hi = bar.Open, bar.Low, bar.High
		st.prevClose, st.weekClose = anchors(ticker, bar.Time)
	} else {
		if bar.Low > 0 && (st.lo == 0 || bar.Low < st.lo) {
			st.lo = bar.Low
		}
		if bar.High > st.hi {
			st.hi = bar.High
		}
	}
	for k, h := range ctxRetHorizons {
		if j := i - h; j >= 0 && series[j].Close > 0 {
			rets[k] = (c/series[j].Close - 1) * 100
		}
	}
	if st.prevClose > 0 {
		if st.open > 0 {
			gap = (st.open/st.prevClose - 1) * 100
		}
		retDay = (c/st.prevClose - 1) * 100
	}
	if st.weekClose > 0 {
		retWeek = (c/st.weekClose - 1) * 100
	}
	if st.lo > 0 && st.hi > st.lo {
		posDay = (c - st.lo) / (st.hi - st.lo)
	}
	return
}

// windowRangePos — «где сейчас цена» относительно недавнего экстремума (признаки
// MinGate и основа гейта «покупка только у минимума»): по последним n барам окна
// возвращает положение закрытия последнего бара в диапазоне [minLow..maxHigh]
// (0 = на минимуме окна, 1 = на максимуме, при вырожденном диапазоне 0.5),
// удаление закрытия от минимума окна в % и от максимума окна в %, а также сколько
// баров назад был минимум (0 — минимум на последнем баре окна).
func windowRangePos(win []strategy.Candle, n int) (pos, minDistPct, maxDistPct float64, barsFromMin int) {
	pos, barsFromMin = 0.5, 0
	if n <= 0 {
		n = 12
	}
	if len(win) == 0 {
		return
	}
	if len(win) > n {
		win = win[len(win)-n:]
	}
	lo, hi := win[0].Low, win[0].High
	loAt := 0
	for i, c := range win {
		if c.Low < lo {
			lo, loAt = c.Low, i
		}
		if c.High > hi {
			hi = c.High
		}
	}
	close := win[len(win)-1].Close
	if close <= 0 || lo <= 0 || hi <= 0 {
		return 0.5, 0, 0, 0
	}
	if hi > lo {
		pos = (close - lo) / (hi - lo)
	}
	minDistPct = (close/lo - 1) * 100
	maxDistPct = (hi/close - 1) * 100
	barsFromMin = len(win) - 1 - loAt
	return
}

// makeRecords — общая начинка buildRecords/analyze: индикаторы + стратегии по каждому
// бару окна (по скользящему окну warmup) → BarRecord. Синхронизирует порядок имён
// стратегий модели с фактическим набором (защита от рассинхрона).
func (s *AIStrategy) makeRecords(ticker string, bars []Bar) []BarRecord {
	return s.makeRecordsWith(ticker, bars, s.stratSet())
}

// makeRecordsWith — makeRecords с явным набором (реплей грида передаёт
// изолированный экземпляр).
func (s *AIStrategy) makeRecordsWith(ticker string, bars []Bar, set *strategy.Set) []BarRecord {
	return s.makeRecordsWithContext(context.Background(), ticker, bars, set)
}

func (s *AIStrategy) makeRecordsWithContext(ctx context.Context, ticker string, bars []Bar, set *strategy.Set) []BarRecord {
	for i, b := range bars {
		if workCheck(ctx) != nil {
			return nil
		}
		if !validObservationBar(b) || i > 0 && !b.Time.After(bars[i-1].Time) {
			return nil
		}
	}
	sc := make([]strategy.Candle, len(bars))
	for i, b := range bars {
		sc[i] = strategy.Candle{High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}
	}
	const warmup = historicalFeatureWindow
	out := make([]BarRecord, 0, len(bars))
	var st ctxState // состояние сессии для «вектора развития» (много-сессионный ряд)
	for i := range bars {
		if workCheck(ctx) != nil {
			return nil
		}
		start := i + 1 - warmup
		if start < 0 {
			start = 0
		}
		win := sc[start : i+1]
		var prior *Bar
		if i > 0 {
			prior = &bars[i-1]
		}
		// Session open/extremes are known even before indicators have enough
		// bars. Dropping those observations changes the day's later position.
		rets, gap, retDay, retWeek, posDay := s.ctxFillBar(ticker, &st, bars, i)
		rec, ready := featureWindowRecord(s.cfg, ticker, bars[i], prior, win, set)
		if !ready {
			continue
		}
		// «Вектор развития»: много-горизонтные возвраты и междневной контекст сессии
		// (каузально по ходу ряда — в т.ч. через границу дня, если ряд много-сессионный).
		rec.CtxRets, rec.GapPct, rec.RetDayPct, rec.RetWeekPct, rec.PosDay = rets, gap, retDay, retWeek, posDay
		out = append(out, rec)
	}
	return out
}

// Shared exact numerical kernel. Both the established runtime builder and
// bounded supplied-source replay use the same indicators and strategy rules.
func featureWindowRecord(cfg Config, ticker string, bar Bar, prior *Bar, win []strategy.Candle, set *strategy.Set) (BarRecord, bool) {
	ind := ComputeIndicators(win)
	if ind == nil {
		return BarRecord{}, false
	}
	res := set.EvaluateAll(win)
	strats := make([]StrategyOut, 0, len(res))
	for _, r := range res {
		strats = append(strats, StrategyOut{Name: r.Name, Signal: string(r.Signal), Score: r.Score, Fired: r.Fired})
	}
	rp, md, xd, bm := windowRangePos(win, cfg.MinGate.WindowBars)
	observation := observationContext(prior)
	observation.IntervalMinutes = bar.DurationMinutes
	return BarRecord{Observation: observation, Ticker: ticker, Bar: bar, Ind: ind, IndN: indicatorOrder(), Strats: strats, KnifeLows: windowKnifeLows(win), RangePos: rp, MinDistPct: md, MaxDistPct: xd, BarsFromMin: bm}, true
}

// minGateBlocks — чистое правило гейта «покупка только у минимума» для одного бара:
// BUY блокируется, если закрытие УШЛО от минимума окна (MinDistPct) дальше допуска
// maxAboveMinPct% — «цена на пике от предыдущего минимума» — ИЛИ закрылось в верхней
// части диапазона окна (RangePos > maxRangePos). Отсутствие данных (0 — начало окна,
// −1 — старые строки датасета без колонок) гейт пропускает: нет данных — нет вето.
func minGateBlocks(rec BarRecord, maxAboveMinPct, maxRangePos float64) bool {
	if maxAboveMinPct > 0 && rec.MinDistPct > maxAboveMinPct {
		return true
	}
	if maxRangePos > 0 && maxRangePos < 1 && rec.RangePos > maxRangePos {
		return true
	}
	return false
}

// applyMinGate — гейт «покупка только у минимума» (и зеркально «продажа только у
// максимума») на выходе модели: рекомендация гасится в HOLD, если цена не у
// экстремума окна. Так live-рекомендация совпадает с разметкой (BUY ставится только
// в локальных минимумах — pairCandidates/pivotLabel): обученная модель может ошибочно
// дать BUY вдали от дна (CHMF 12.10.2026: BUY в 12:26 при минимуме 11:56 — покупка
// вершины отскока +0.3% вместо входа в минимум), и гейт такие входы не пропускает.
// Второе возвращаемое — причина вето для UI (пусто — рекомендация не гасилась).
func (s *AIStrategy) applyMinGate(rec BarRecord, pred Prediction) (Prediction, string) {
	g := s.cfg.MinGate
	if !g.Enabled || pred.Action == "HOLD" {
		return pred, ""
	}
	hold := func(why string) (Prediction, string) {
		pred.Action = "HOLD"
		pred.ActionProb = pred.Probs.Hold
		return pred, why
	}
	switch pred.Action {
	case "BUY":
		if minGateBlocks(rec, g.MaxAboveMinPct, g.MaxRangePos) {
			return hold(fmt.Sprintf("мин-гейт: цена вдали от минимума окна (откл. %.2f%%, пол. %.2f)", rec.MinDistPct, rec.RangePos))
		}
	case "SELL":
		if g.SellMirror && (g.MaxAboveMinPct > 0 && rec.MaxDistPct > g.MaxAboveMinPct ||
			g.MaxRangePos > 0 && g.MaxRangePos < 1 && rec.RangePos < 1-g.MaxRangePos) {
			return hold(fmt.Sprintf("мин-гейт: цена вдали от максимума окна (до верш. %.2f%%, пол. %.2f)", rec.MaxDistPct, rec.RangePos))
		}
	}
	return pred, ""
}

// recommendFrom строит реально-временную рекомендацию по готовому анализ-бару
// (Блок 5): признаки → прогноз модели → цены цель/стоп, сохраняет и возвращает.
func (s *AIStrategy) recommendFrom(rec BarRecord) *Recommendation {
	at := rec.Bar.Time.Add(time.Duration(s.cfg.AnalysisIntervalMin) * time.Minute)
	return s.recommendObserved(rec, at, BarCoverage{})
}
func (s *AIStrategy) recommendObserved(rec BarRecord, at time.Time, coverage BarCoverage) *Recommendation {
	return s.recommendObservedWithVolumeReceipt(rec, at, coverage, "")
}
func (s *AIStrategy) recommendObservedWithVolumeReceipt(rec BarRecord, at time.Time, coverage BarCoverage, receiptID string) *Recommendation {
	return s.publishObservedRecommendation(rec, at, coverage, receiptID, true)
}

func (s *AIStrategy) publishObservedRecommendation(rec BarRecord, at time.Time, coverage BarCoverage, receiptID string, captureSandbox bool) *Recommendation {
	s.mu.Lock()
	s.last[rec.Ticker] = &rec
	work := s.mdl.detached()
	pred, veto := work.predictDetachedObservation(s.cfg, rec)
	if veto == "" {
		pred, veto = s.applyMinGate(rec, pred)
	}
	// Ориентиры цены целевой/стоп по правилам разметки (Блок 2).
	target, stop := s.priceTargets(rec, pred.Action)
	recM := Recommendation{
		SourceVolumeReceiptID: receiptID,
		Ticker:                rec.Ticker, Time: at, BarBegin: rec.Bar.Time, DataAvailableAt: rec.Bar.Time.Add(time.Duration(s.cfg.AnalysisIntervalMin) * time.Minute), Coverage: coverage, Action: pred.Action,
		Confidence: pred.ActionProb, Price: rec.Bar.Close,
		TargetPrice: target, StopLoss: stop, Source: "ai-strategy",
		Trained: work.trained, Probs: pred.Probs, VetoReason: veto,
	}
	s.captureRecommendationLocked(rec, recM, work)
	if captureSandbox {
		s.captureSandboxRecommendationLocked(rec, at, coverage)
	}
	// recs читаются прогнозом (ForecastAt — якорь гладкого прогноза) под forecastMu.RLock,
	// поэтому запись держим под forecastMu.Lock (кратко, уже под s.mu).
	s.forecastMu.Lock()
	s.recs[rec.Ticker] = recM
	s.forecastMu.Unlock()
	s.mu.Unlock()
	return &recM
}

// FeatureDim — размерность вектора признаков (должна совпадать между обучением,
// предсказанием и сохранённой моделью): 14 индикаторов + N стратегий + 6 OHLCV/
// размах + 3 производных + 1 (KnifeLows) + 4 (RangePos/MinDistPct/MaxDistPct/
// BarsFromMin — «где сейчас цена») + 10 («вектор развития»: 6 возвратов на горизонтах
// 5м..4ч + гэп + ход от «день назад» + ход от «неделю назад» + положение в сессии).
func FeatureDim(cfg Config) int {
	return indicatorCount() + len(cfg.StrategyNames) + 6 + 3 + 1 + 4 + 10
}

// Model returns an owned research view; callers cannot mutate the active model.
func (s *AIStrategy) Model() *TradingModel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mdl.detached()
}

// SaveModel persists an immutable model and atomically publishes its reference.
// ModelArtifactPath resolves the authoritative bytes for external inspection.
func (s *AIStrategy) SaveModel() error {
	_, err := s.SaveModelContext(context.Background())
	return err
}

// modelBaseline binds an off-lock fit to the exact installed model it observed.
func (s *AIStrategy) modelBaseline() (*TradingModel, uint64, []string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := s.mdl
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m, m.generation, append([]string(nil), m.names...)
}

// publishModel persists before publication and rejects stale concurrent fits.
// A nil dataset preserves the newer records accumulated during EOD fitting.
func (s *AIStrategy) publishModel(previous *TradingModel, generation uint64, candidate *TradingModel, ds []LabeledBar) error {
	return s.publishTraining(previous, generation, candidate, ds, nil)
}

func (s *AIStrategy) publishTraining(previous *TradingModel, generation uint64, candidate *TradingModel, ds []LabeledBar, batch *trainingBatch) error {
	return s.publishTrainingContext(context.Background(), previous, generation, candidate, ds, batch)
}

func (s *AIStrategy) publishTrainingContext(ctx context.Context, previous *TradingModel, generation uint64, candidate *TradingModel, ds []LabeledBar, batch *trainingBatch) error {
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
		return err
	}
	defer previous.mu.RUnlock()
	if s.mdl != previous || previous.generation != generation {
		return fmt.Errorf("модель изменилась во время обучения; кандидат не применён")
	}
	if batch != nil && batch.requireCleanStorage && (s.storageError != "" || s.modelStorageID != batch.base.Model) {
		return fmt.Errorf("training storage hold or installed model changed; explicit recovery/reload required")
	}
	if batch != nil && batch.beforePublish != nil {
		if err := batch.beforePublish(ctx); err != nil {
			return err
		}
	}
	if batch != nil {
		var raw []byte
		if candidate != nil {
			var err error
			raw, err = candidate.modelBytes()
			if err != nil {
				return err
			}
		}
		v, err := batch.commitContext(ctx, raw)
		if err != nil {
			return fmt.Errorf("набор и модель не опубликованы: %w", err)
		}
		s.modelStorageID = v.Model
	} else if err := s.persistTrainingModel(candidate); err != nil {
		return fmt.Errorf("модель не сохранена: %w", err)
	}
	if candidate != nil {
		s.mdl = candidate
	}
	if candidate != nil || batch != nil {
		s.invalidateRecommendationsLocked()
	}
	s.storageError = ""
	if ds != nil {
		s.dataset = ds
	}
	if batch != nil && batch.completedEOD {
		s.eodRuns++
	}
	return nil
}

// Config возвращает конфигурацию модуля.
func (s *AIStrategy) Config() Config { return s.cfg.Clone() }

// Trained сообщает, есть ли у модели веса (режим «только сбор данных» до первого EOD).
func (s *AIStrategy) Trained() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mdl.Trained()
}

// Open (on_market_open) — начало торгового дня: старт записи, сборка счётчиков.
func (s *AIStrategy) Open() {
	ctx, cancel, work, err := s.workerContext(context.Background())
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR запуск: %v", err))
		return
	}
	defer cancel()
	_, err = s.openResearchContext(ctx, work, "legacy_open", true, false)
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR запуск не завершён: %v", err))
	}
}

// modelPath — путь к файлу сохранённой модели.
func (s *AIStrategy) modelPath() string {
	path, err := s.ModelArtifactPath()
	if err != nil {
		return ""
	}
	return path
}

// tickerAccPath — путь к файлу пер-тикерной точности ([T320] пункт 5).
func (s *AIStrategy) tickerAccPath() string {
	return filepath.Join(s.cfg.BaseDir(), "models", "ticker_accuracy.json")
}

// ApplyTickerAccuracy вливает пер-тикерную точность очередного обучения в
// накопленную статистику (с затуханием старой) и сохраняет на диск. Вызывается
// после каждого Evaluate на отложенной выборке (EOD, backfill, переобучение).
func (s *AIStrategy) ApplyTickerAccuracy(res *EvalResult) {
	if s.accStore == nil || res == nil || len(res.PerTicker) == 0 {
		return
	}
	// Затухание 0.7: три последних обучения дают ~97% веса — модель меняется,
	// точность «прошлогодней модели» по тикеру уже не её точность.
	if err := s.accStore.MergeChecked(res.PerTicker, 0.7); err != nil {
		s.log("[aistrat] ERROR accuracy: обновление отклонено; требуется проверенное восстановление статистики")
		return
	}
	if err := s.accStore.Save(); err != nil {
		s.log(fmt.Sprintf("[aistrat] WARN сохранение пер-тикерной точности: %v", err))
	}
	if worst, best := s.accStore.Summary(3); len(worst) > 0 {
		s.log(fmt.Sprintf("[aistrat] точность ИИ по тикерам (вал.): худшие %v | лучшие %v", worst, best))
	}
}

// TickerAccuracy — историческая точность ИИ-модуля по тикеру (0..1) и объём
// выборки; ok=false — данных ещё нет (движок считает тикер нейтральным).
func (s *AIStrategy) TickerAccuracy(ticker string) (acc float64, n int, ok bool) {
	if s.accStore == nil {
		return 0, 0, false
	}
	return s.accStore.Get(ticker)
}

// forecastNetPath — путь к файлу сохранённой нейросети прогноза графика.
func (s *AIStrategy) forecastNetPath() string {
	dir, err := s.cfg.Dir("models")
	if err != nil {
		return filepath.Join(s.cfg.BaseDir(), forecastModelFile)
	}
	return filepath.Join(dir, forecastModelFile)
}

// OnTick (on_bar) — движок сообщает новый закрытый бар по тикеру. Строим BarRecord
// (OHLCV + 14 индикаторов + выходы стратегий), пишем его в рекордер и получаем
// реально-временную рекомендацию. Возвращаемая рекомендация сохраняется и отдаётся в web.
//
// bar — полный OHLCV бара (время/цена открытия движок берёт из своей котировки);
// candles — окно свечей тикера (для индикаторов, требует ≥60 баров);
// strats — силы/сигналы набора стратегий на текущем баре.
func (s *AIStrategy) OnTick(ticker string, bar Bar, candles []strategy.Candle, strats []StrategyOut) *Recommendation {
	ind := ComputeIndicators(candles)
	if ind == nil {
		return nil // недостаточно истории для индикаторов
	}
	rp, md, xd, bm := windowRangePos(candles, s.cfg.MinGate.WindowBars)
	rec := BarRecord{
		Ticker:    ticker,
		Bar:       bar,
		Ind:       ind,
		IndN:      indicatorOrder(),
		Strats:    strats,
		KnifeLows: windowKnifeLows(candles),
		RangePos:  rp, MinDistPct: md, MaxDistPct: xd, BarsFromMin: bm,
	}
	// «Вектор развития» — много-горизонтные возвраты по окну свечей. Междневные якоря
	// (GapPct/RetDayPct/RetWeekPct) в этом legacy-пути не считаются (свечи набора без
	// времени) — сентинел −1 «нет данных»; живой путь рекомендаций — ProcessCandles →
	// makeRecordsWith, где контекст считается полностью по много-сессионному ряду.
	rec.GapPct, rec.RetDayPct, rec.RetWeekPct = -1, -1, -1
	for k, h := range ctxRetHorizons {
		if j := len(candles) - 1 - h; j >= 0 && candles[j].Close > 0 && bar.Close > 0 {
			rec.CtxRets[k] = (bar.Close/candles[j].Close - 1) * 100
		}
	}

	s.mu.Lock()
	// This legacy interface has no timestamp for the preceding candle. Do not
	// manufacture a dense context from the last polled recommendation.
	s.last[ticker] = &rec
	s.rec.recordBar(rec)
	work := s.mdl.detached()
	pred, veto := work.predictDetachedObservation(s.cfg, rec)
	if veto == "" {
		pred, veto = s.applyMinGate(rec, pred)
	}
	// Ориентиры цены целевой/стоп по правилам разметки (Блок 2).
	target, stop := s.priceTargets(rec, pred.Action)
	recM := Recommendation{
		Ticker: ticker, Time: rec.Bar.Time, Action: pred.Action,
		Confidence: pred.ActionProb, Price: rec.Bar.Close,
		TargetPrice: target, StopLoss: stop, Source: "ai-strategy",
		Trained: work.trained, Probs: pred.Probs, VetoReason: veto,
	}
	// This legacy interface has no closed-bar receipt. Preserve its signal but
	// never reuse evidence from a preceding complete ProcessCandlesAt call.
	s.forgetRecommendationLocked(ticker)
	// recs читаются прогнозом под forecastMu.RLock — запись под forecastMu.Lock (см. выше).
	s.forecastMu.Lock()
	s.recs[ticker] = recM
	s.forecastMu.Unlock()
	s.mu.Unlock()
	return &recM
}

// priceTargets — ориентиры target/stop для рекомендации на основе правил разметки:
// у покупки цель = рост на MinProfitPct, стоп = падение на MaxDrawdownPct (зеркально
// для продажи). При HOLD возвращаются нули.
func (s *AIStrategy) priceTargets(rec BarRecord, action string) (target, stop float64) {
	if rec.Bar.Close <= 0 || action == "HOLD" {
		return 0, 0
	}
	lb := s.cfg.Labeling
	switch action {
	case "BUY":
		return rec.Bar.Close * (1 + lb.MinProfitPct/100),
			rec.Bar.Close * (1 - lb.MaxDrawdownPct/100)
	case "SELL":
		return rec.Bar.Close * (1 - lb.MinProfitPct/100),
			rec.Bar.Close * (1 + lb.MaxDrawdownPct/100)
	}
	return 0, 0
}

// Recommendations возвращает последние рекомендации по всем тикерам (копия для web).
func (s *AIStrategy) Recommendations() []Recommendation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Recommendation, 0, len(s.recs))
	for _, r := range s.recs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ticker < out[j].Ticker })
	return out
}

// Caller holds s.mu. A replacement or failure must not reuse decisions or
// model-anchored previews from the preceding model. Epochs reject late cache puts.
func (s *AIStrategy) invalidateRecommendationsLocked() {
	s.forecastMu.Lock()
	s.recs = map[string]Recommendation{}
	if s.recommendationAudit != nil {
		s.recommendationAudit = newRecommendationAuditState()
	}
	s.forecastEpoch.Add(1)
	s.forecastMu.Unlock()
	s.forecastCacheMu.Lock()
	clear(s.forecastCache)
	s.forecastCacheMu.Unlock()
	s.planCacheMu.Lock()
	clear(s.planCache)
	s.planCacheMu.Unlock()
}

// RecommendationByTicker возвращает рекомендацию по тикеру (или nil).
func (s *AIStrategy) RecommendationByTicker(ticker string) *Recommendation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.recs[ticker]
	if !ok {
		return nil
	}
	return &r
}

// CloseDay (on_market_close) — конец дня: финализация записи, пост-анализ и разметка
// дня (Блок 2), дообучение модели на скользящем окне с валидацией (Блок 3),
// сохранение модели и датасета (Блок 6).
func (s *AIStrategy) CloseDay(day time.Time) {
	if err := s.CloseDayContext(context.Background(), day); err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR обработка конца дня не завершена: %v", err))
	}
}

// ReopenDay (reopen_day) — переоткрытие записи нового торгового дня в ДОЛГОЖИВУЩЕМ
// процессе. CloseDay (после 23:10 МСК) останавливает рекордер, а Open() зовётся только
// при старте процесса — после первой же полуночи сбор сырых баров навсегда гас, и
// DayBars за «сегодня» пуст: график блока «Рынок · подготовка заявок» по фолбэку
// (DayShown) показывал вчерашний день, пока движок не перезапустят. Метод лёгкий:
// только рестарт записи и флаг running — модель/датасет/прогнозная сеть уже в памяти,
// перезагружать их (в отличие от Open) не нужно.
func (s *AIStrategy) ReopenDay() error {
	return s.ReopenDayContext(context.Background())
}

func (s *AIStrategy) ReopenDayContext(parent context.Context) error {
	ctx, cancel, _, err := newWorkContext(parent, s.cfg.CatchUpWork)
	if err != nil {
		return err
	}
	defer cancel()
	if !s.lifecycleMu.TryLock() {
		return fmt.Errorf("AI recording lifecycle busy")
	}
	defer s.lifecycleMu.Unlock()
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if s.running {
		status := s.rec.RecordingStatus()
		if status.Available && status.Running {
			return nil
		}
		if !status.Available && status.Issue == "raw_recording_busy" {
			return fmt.Errorf("raw recording state busy")
		}
	}
	if err := s.rec.startRecordingContext(ctx); err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR переоткрытие записи отклонено: %v", err))
		s.running = false
		return err
	}
	s.running = true
	s.log("[aistrat] новый торговый день: запись сырых баров переоткрыта")
	return nil
}

func (s *AIStrategy) RawRecordingStatus() RawRecordingStatus { return s.rec.RecordingStatus() }

// dayData — загружает сырые бары за день из рекордера (Блок 1 файлы).
func (s *AIStrategy) dayData(day time.Time) []BarRecord {
	d, err := s.rec.getDayData(day)
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] WARN загрузка дня %s: %v", day.Format("2006-01-02"), err))
		return nil
	}
	return d
}

// trimWindow оставляет в dataset только последние RetrainWindowDays торговых дней
// (считаем по календарной дате бара). Раньше здесь стояло второе условие
// `lb.Bar.Time.Day() == today.Day()` (равенство ЧИСЛА месяца) — оно удерживало бары
// ЛЮБОГО месяца с тем же числом, что у сегодня (напр. все «8-е» числа всех месяцев),
// навсегда втаскивая старые бары сверх окна в обучение и раздувая датасет. Сегодняшний
// день и так новее cutoff — дополнительное условие не нужно.
func (s *AIStrategy) trimWindow(ds []LabeledBar, today time.Time) []LabeledBar {
	cutoff := today.AddDate(0, 0, -s.cfg.Model.RetrainWindowDays)
	out := ds[:0]
	for _, lb := range ds {
		if lb.Bar.Time.After(cutoff) {
			out = append(out, lb)
		}
	}
	return out
}

// trainAndValidate — делит окно на train/val, дообучает модель и оценивает на val.
// Вызывается ВНЕ s.mu (см. CloseDay): обучается КОПИЯ модели, затем подменяется
// под замком. ds — снапшот датасета на момент старта обучения.
func (s *AIStrategy) trainAndValidate(today time.Time, ds []LabeledBar) {
	lb := s.cfg.Labeling
	trainSet, valSet := s.splitVal(ds, today)
	_ = lb
	nTr, nVal := len(trainSet), len(valSet)
	if nTr == 0 {
		return
	}
	// Новая модель, чтобы не крутить fitBoost под s.mu: порядок стратегий берём
	// у текущей модели (SetStrategyNames синхронизирует его в makeRecords).
	previous, generation, names := s.modelBaseline()
	newMdl := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	newMdl.SetStrategyNames(names)
	if err := newMdl.train(trainSet, true); err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR обучение: %v", err))
		return
	}
	var res *EvalResult
	if nVal > 0 {
		var err error
		res, err = newMdl.evaluateCandidateContext(context.Background(), valSet)
		if err != nil {
			s.log(fmt.Sprintf("[aistrat] ERROR проверка модели: %v", err))
			return
		}
		if res != nil && newMdl.Trained() {
			s.log(fmt.Sprintf(
				"[aistrat] обучение дня: тренировочных=%d валидационных=%d | F1 buy=%.3f recall=%.3f | F1 sell=%.3f recall=%.3f | калибровка T=%.2f",
				nTr, nVal, res.F1Buy, res.RecallBuy, res.F1Sell, res.RecallSell, newMdl.temperature()))
		}
	} else {
		s.log(fmt.Sprintf("[aistrat] обучение дня: тренировочных=%d (валидации нет пренебрежимо мало)", nTr))
	}
	if err := s.publishModel(previous, generation, newMdl, nil); err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR публикация модели дня: %v", err))
		return
	}
	s.ApplyTickerAccuracy(res)
}

// splitVal делит датасет на train и val: валидация — последние ValDays торговых дней.
func (s *AIStrategy) splitVal(ds []LabeledBar, today time.Time) (train, val []LabeledBar) {
	cutoff := today
	if s.cfg.Model.ValDays > 0 {
		t := today.In(mskZone)
		cutoff = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, mskZone).AddDate(0, 0, -s.cfg.Model.ValDays)
	}
	for _, lb := range ds {
		// Unknown maturity is not proof that a historical target was available.
		if lb.LabelKnownAt.IsZero() || !lb.LabelKnownAt.After(lb.Bar.Time) || lb.LabelKnownAt.After(today) {
			continue
		}
		if _, err := BuildFeaturesChecked(Config{StrategyNames: s.cfg.StrategyNames}, lb.BarRecord); err != nil {
			continue
		}
		if lb.Bar.Time.Before(cutoff) {
			if !lb.LabelKnownAt.After(cutoff) {
				train = append(train, lb)
			}
		} else {
			val = append(val, lb)
		}
	}
	return
}

// DatasetSize — число размеченных точек в окне (для UI).
func (s *AIStrategy) DatasetSize() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.dataset)
}

// EODRuns is the legacy name for local completed archive passes, not fits.
func (s *AIStrategy) EODRuns() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.eodRuns
}

// ModelInfo — сводка о состоянии модели для страницы отчёта (Блок 6/UI).
type ModelInfo struct {
	SandboxAdmission     SandboxAdmissionStatus  `json:"sandbox_admission"`
	ActivityScope        string                  `json:"activity_scope"`
	Finalization         FinalizationStatus      `json:"finalization"`
	RawRecording         RawRecordingStatus      `json:"raw_recording"`
	ShapeHistoryID       string                  `json:"shape_history_id,omitempty"`
	ShapeHistoryError    string                  `json:"shape_history_error,omitempty"`
	ShapeHistoryQuality  ShapeHistoryQuality     `json:"shape_history_quality"`
	Scope                string                  `json:"scope"`
	ModelArtifactID      string                  `json:"model_artifact_id,omitempty"`
	ForecastStorageID    string                  `json:"forecast_storage_id,omitempty"`
	ForecastStorageError string                  `json:"forecast_storage_error,omitempty"`
	StorageError         string                  `json:"storage_error,omitempty"`
	AccuracyStorageError string                  `json:"accuracy_storage_error,omitempty"`
	FeatureSchema        string                  `json:"feature_schema"`
	FeatureInputReady    bool                    `json:"feature_input_ready"`
	Trained              bool                    `json:"trained"`
	ClassifierTraining   *ClassifierTrainingInfo `json:"classifier_training,omitempty"`
	ForecastNetwork      bool                    `json:"forecast_network"`
	ForecastNetworkIssue string                  `json:"forecast_network_issue,omitempty"`
	ForecastTraining     *ForecastTrainingInfo   `json:"forecast_training,omitempty"`
	Dataset              int                     `json:"dataset_size"`
	EODRuns              int                     `json:"eod_runs"`
	LastEval             *EvalResult             `json:"last_eval,omitempty"`
	DecisionThr          float64                 `json:"decision_threshold"`
	Algorithm            string                  `json:"algorithm"`
}

// Info собирает метаданные модели для UI (справедливо и без обучения).
func (s *AIStrategy) Info() ModelInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	s.shapesLock.RLock()
	defer s.shapesLock.RUnlock()
	schema, ready := s.mdl.featureInputStatus(s.cfg.StrategyNames)
	var forecastTraining *ForecastTrainingInfo
	var forecastNetworkIssue string
	if s.forecastStoreError == "" && s.fnet != nil {
		forecastTraining = s.fnet.Fit.trainingInfo()
		if s.fnet.failedPriceCheck(time.Now()) {
			forecastNetworkIssue = ForecastNetworkFailedPriceCheck
		}
	}
	classifierTraining, evaluation := s.mdl.classifierDiagnostics()
	if s.storageError != "" {
		classifierTraining = nil
	}
	return ModelInfo{
		SandboxAdmission: s.SandboxAdmissionStatus(), ActivityScope: "CURRENT_PROCESS_ARCHIVE_COMMITS_ONLY",
		Finalization: s.FinalizationStatus(),
		RawRecording: s.rec.RecordingStatus(),
		Scope:        "RESEARCH_ONLY", ModelArtifactID: s.modelStorageID,
		ShapeHistoryID: s.shapeHistoryID, ShapeHistoryError: s.shapeHistoryError, ShapeHistoryQuality: s.shapeHistoryQuality,
		StorageError: s.storageError, ForecastStorageID: s.forecastStoreID, ForecastStorageError: s.forecastStoreError,
		AccuracyStorageError: s.accStore.IntegrityIssue(),
		FeatureSchema:        schema, FeatureInputReady: ready,
		Trained:              s.mdl.Trained(),
		ClassifierTraining:   classifierTraining,
		ForecastNetwork:      s.forecastStoreError == "" && s.fnet != nil,
		ForecastNetworkIssue: forecastNetworkIssue,
		ForecastTraining:     forecastTraining,
		Dataset:              len(s.dataset),
		EODRuns:              s.eodRuns,
		LastEval:             evaluation,
		DecisionThr:          s.cfg.Model.DecisionThreshold,
		Algorithm:            s.cfg.Model.Algorithm,
	}
}

// AvailableDays — даты (YYYY-MM-DD), по которым в raw есть данные по тикеру.
// Страницы ИИ используют их, чтобы предложить перейти к предыдущей сессии.
func (s *AIStrategy) AvailableDays(ticker string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec.availableDaysTicker(ticker)
}

// DayBars — ВСЕ сырые бары дня по тикеру (включая HOLD). Нужны странице отчёта,
// чтобы нарисовать линию цены за день, даже когда за этот день нет ни одной
// размеченной точки BUY/SELL (тогда DayPoints пуст, а данные в raw есть).
func (s *AIStrategy) DayBars(day time.Time, ticker string) []BarRecord {
	if ticker != "" {
		// Быстрый путь: читаем/разбираем только файл нужного тикера. getDayData ради
		// одного тикера разбирает ВЕСЬ день (112 файлов, десятки МБ) — холодное чтение
		// даты ~2 с «вешало» загрузку графика ИИ-прогноз. Здесь ReadFile одного файла.
		return s.rec.getTickerDayData(day, ticker)
	}
	data, err := s.rec.getDayData(day)
	if err != nil {
		return nil
	}
	return data
}

// labelCtxSessions — сколько предыдущих торговых сессий сырья подмешивать перед
// днём разметки: прогрев индикаторов и «вектора развития» через границу дня —
// возвраты на 2ч/4ч (24/48 анализ-баров) у утренних баров берутся из предыдущей
// сессии, как в live-рекомендации (окно сбора покрывает прошлый день).
const labelCtxSessions = 2

// ctxSessionsRaw — бары сбора предыдущих торговых сессий тикера из сырого архива
// (для прогрева признаков при разметке дня; праздники/выходные пропускаются).
func (s *AIStrategy) ctxSessionsRaw(ticker string, day time.Time) []Bar {
	var out []Bar
	found := 0
	for i := 1; i <= 14 && found < labelCtxSessions; i++ {
		bars := s.rec.getTickerDayData(day.AddDate(0, 0, -i), ticker)
		if len(bars) == 0 {
			continue
		}
		found++
		for _, r := range bars {
			out = append(out, r.Bar)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// labelDay размечает день day по АНАЛИЗ-барам (cfg.AnalysisIntervalMin), построенным
// агрегацией сырых баров сбора (1м) С КОНТЕКСТОМ предыдущих сессий (labelCtxSessions):
// индикаторы, стратегии и «вектор развития» (возвраты 2ч/4ч, ход от закрытия
// предыдущей сессии) у утренних баров дня считаются по междневному ряду — так же,
// как в live-рекомендации. Размечаются ТОЛЬКО бары самого дня (контекстные сессии —
// только прогрев: они размечены в свои дни, повторная разметка задваивала датасет).
func (s *AIStrategy) labelDay(day time.Time, dayBars []BarRecord) []LabeledBar {
	dayKey := dayKeyOf(day)
	byT := map[string][]Bar{}
	var order []string
	for _, r := range dayBars {
		if _, ok := byT[r.Ticker]; !ok {
			order = append(order, r.Ticker)
		}
		byT[r.Ticker] = append(byT[r.Ticker], r.Bar)
	}
	var out []LabeledBar
	for _, t := range order {
		// Контекстные сессии (прогрев) + день разметки — единый ряд для анализа.
		merged := append(s.ctxSessionsRaw(t, day), byT[t]...)
		recs := s.analyze(t, merged)
		dayRecs := make([]BarRecord, 0, len(recs))
		for _, r := range recs {
			if dayKeyOf(r.Bar.Time) == dayKey {
				dayRecs = append(dayRecs, r)
			}
		}
		out = append(out, s.anl.TrainingBars(dayRecs)...)
	}
	return out
}

// DayPoints — размеченные точки (BUY/SELL) дня по тикеру для страницы отчёта/графика
// (/ai-strategy). В отличие от обучающей разметки (labelDay — с прогревом индикаторов),
// здесь размечается ВЕСЬ день на анализ-барах (5м) без требования индикаторного
// прогрева: разметке нужен только OHLCV, поэтому маркеры входа/выхода видны и в
// начале сессии (напр. покупка на утреннем минимуме 10:30).
func (s *AIStrategy) DayPoints(day time.Time, ticker string) []LabeledBar {
	data, err := s.rec.getDayData(day)
	if err != nil {
		return nil
	}
	labeled := s.labelAllDay(data)
	if ticker == "" {
		return labeled
	}
	out := labeled[:0]
	for _, lb := range labeled {
		if lb.Ticker == ticker {
			out = append(out, lb)
		}
	}
	return out
}

// labelAllDay размечает весь день на анализ-барах без индикаторного прогрева
// (агрегация сбора до cfg.AnalysisIntervalMin + разметка BUY/SELL). Используется
// для отображения точек на графике (/ai-strategy).
func (s *AIStrategy) labelAllDay(dayBars []BarRecord) []LabeledBar {
	byT := map[string][]Bar{}
	var order []string
	for _, r := range dayBars {
		if _, ok := byT[r.Ticker]; !ok {
			order = append(order, r.Ticker)
		}
		byT[r.Ticker] = append(byT[r.Ticker], r.Bar)
	}
	var out []LabeledBar
	for _, t := range order {
		abars := resampleBarsToMin(byT[t], s.cfg.AnalysisIntervalMin)
		recs := make([]BarRecord, 0, len(abars))
		for _, b := range abars {
			recs = append(recs, BarRecord{Ticker: t, Bar: b})
		}
		labeled := s.anl.LabelBars(recs)
		// Парные тейк-профиты у каждой покупки. Окно поиска выходов — ДО КОНЦА ДНЯ
		// (а не LookaheadBars ≈ 1 часа): на графике «где можно было выгодно продать»
		// нужны все последующие разворотные хаи дня, включая более поздние. Определение
		// самой точки покупки (pivotLabel) это не меняет (свой горизонт 1 часа), обучение
		// модели attachExits не использует вовсе — правка только визуализация/отчёт.
		attachExits(recs, labeled, len(recs), s.cfg.Labeling.MinProfitPct)
		out = append(out, labeled...)
	}
	return out
}

// attachExits — для каждой точки ПОКУПКИ находит выгодные свинг-хаи в пределах
// следующего горизонта LookaheadBars recs (бары AnalysisIntervalMin) и:
//   - в TakeProfits собирает КАЖДЫЙ локальный топ (разворотный хай) в окне, дающий
//     прибыль ≥ minProfitPct от цены входа — это ВСЕ места, где можно было выгодно
//     зафиксировать прибыль по открытому лонгу (не только глобальный пик);
//   - наивысший свинг-хай окна ставит как точку выхода (ExitTime/ExitPrice).
//
// Это парная к входу метка фиксации прибыли по открытому лонгу (в отличие от
// TargetSell, которая означает «цена упадёт — короткая позиция»).
func attachExits(recs []BarRecord, labeled []LabeledBar, n int, minProfitPct float64) {
	idx := map[time.Time]int{}
	for i, r := range recs {
		idx[r.Bar.Time] = i
	}
	last := len(recs)
	for k := range labeled {
		lb := &labeled[k]
		if lb.Target != TargetBuy {
			continue
		}
		i, ok := idx[lb.Bar.Time]
		if !ok {
			continue
		}
		limit := i + n
		if limit > last {
			limit = last
		}
		// Глобальный максимум High окна → точка выхода (ExitTime/ExitPrice).
		hi, hiAt := lb.Bar.Close, lb.Bar.Time
		for j := i + 1; j < limit; j++ {
			if recs[j].Bar.High > hi {
				hi = recs[j].Bar.High
				hiAt = recs[j].Bar.Time
			}
		}
		if hi > lb.Bar.Close {
			lb.ExitPrice = hi
			lb.ExitTime = hiAt
		}
		// Локальные топы (свинг-хаи) окна с прибылью ≥ minProfitPct → TakeProfits, НО
		// только нарастающие максимумы: очередная точка выхода должна быть строго ВЫШЕ
		// предыдущей выбранной вершины. Иначе в список попадали «низшие максимумы» —
		// выход ниже уже достигнутого пика дня с меньшей прибылью (напр. у SBER 2026-09-23:
		// 19:30/20:57/21:49 ниже вершины ~18:57/22:30). Цель — максимальная прибыль на
		// разнице покупка-продажа: фиксируем прибыль только при новых более высоких пиках.
		thr := 0.0
		if lb.Bar.Close > 0 {
			thr = lb.Bar.Close * (1 + minProfitPct/100)
		}
		var tps []TakeProfit
		bestExit := 0.0 // цена последней выбранной (высочайшей) точки выхода
		for j := i + 1; j < limit; j++ {
			if thr <= 0 || recs[j].Bar.High < thr {
				continue
			}
			// Локальный топ: High не ниже обоих соседей (границы окна ослабляем).
			prevOK := j-1 <= i || recs[j].Bar.High >= recs[j-1].Bar.High
			nextOK := j+1 >= limit || recs[j].Bar.High >= recs[j+1].Bar.High
			if prevOK && nextOK && recs[j].Bar.High > bestExit {
				bestExit = recs[j].Bar.High
				tps = append(tps, TakeProfit{Time: recs[j].Bar.Time, Price: recs[j].Bar.High})
			}
		}
		if len(tps) > 0 {
			lb.TakeProfits = tps
		}
	}
}

// ---- Загрузка накопленного датасета с диска (для холодного старта/переобучения) ----

// BackfillTicker — Блоки 1/2 в офлайн-режиме: однократно наполняет модуль историей
// по одному тикеру. candles — непрерывное окно свечей СБОРА (обычно 1м, несколько
// недель → today, с запасом на прогрев индикаторов).
//   - сырые бары сбора (как есть, 1м) пишутся в raw/<год>/<месяц>/<день>/<ticker>.txt;
//   - агрегируются до cfg.AnalysisIntervalMin (5м) и на этих АНАЛИЗ-барах размечаются
//     точки входа/выхода (по правилам DayAnalyzer), копятся в датасет и в
//     labeled/<год>/<мес>/<день>/<ticker>.txt (подкаталогами, как у raw).
//
// Возвращает число размеченных точек.
// WriteRawBackfill — запись 1-м баров сбора в raw-архив (индикаторы + выходы
// стратегий), БЕЗ разметки и датасета: чистое накопление сырья для ИИ-модула и
// ИИ-прогноза (decodeLine/getDayData смогут переобучиться и прогнать forecast по
// этим файлам). Это ровно первая половина BackfillTicker.
//
// skipThroughDay (YYYY-MM-DD, "" — пропускать нечего) — дни не строго ПOСЛЕ этой
// даты не перезаписываются, КРОМЕ самого свежего дня ряда: при докачке горячий
// хвост уже записан с полной предысторией окна, а у первого бара холодного ряда
// окна индикаторов нет — пересчёт испортил бы архив. Самый свежий день перезаписы-
// вается всегда (это либо закрытый день докачки, либо сегодняшний — его бары
// обновляются свежими данными MOEX).
func (s *AIStrategy) WriteRawBackfill(ticker string, candles []Bar, skipThroughDay string) int {
	if !trainingTicker(ticker) {
		return 0
	}
	release, lockErr := lockRawArchive(s.cfg)
	if lockErr != nil {
		s.log("[aistrat] ERROR raw archive writer unavailable; backfill rejected")
		return 0
	}
	defer release()
	source := sourceInterval(candles)
	closed, _, err := ResampleClosed(candles, source, source, time.Now())
	if err != nil {
		return 0
	}
	candles = closed
	if len(candles) == 0 {
		return 0
	}
	collection := rawObservations(ticker, candles)
	rawDir, _ := s.cfg.Dir("raw")
	if rawDir == "" {
		return 0
	}
	byDay := map[string][]BarRecord{}
	var dayKeys []string
	for _, r := range collection {
		key := r.Bar.Time.Format("2006-01-02")
		if _, ok := byDay[key]; !ok {
			dayKeys = append(dayKeys, key)
		}
		byDay[key] = append(byDay[key], r)
	}
	if len(dayKeys) == 0 {
		return 0
	}
	lastKey := dayKeys[0]
	for _, k := range dayKeys[1:] {
		if k > lastKey {
			lastKey = k
		}
	}
	total := 0
	for _, key := range dayKeys {
		if key == lastKey {
			// самый свежий день всегда пишем (см. выше)
		} else if skipThroughDay != "" && key <= skipThroughDay {
			continue
		}
		day, _ := time.Parse("2006-01-02", key)
		path := filepath.Join(rawDir, day.Format("2006"), day.Format("01"), day.Format("02"), ticker+".txt")
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		var sb strings.Builder
		for _, r := range byDay[key] {
			sb.WriteString(encodeLine(r))
		}
		if err := durablefile.Write(path, []byte(sb.String()), 0o600); err != nil {
			s.log(fmt.Sprintf("[aistrat] write raw %s %s: %v", ticker, key, err))
			continue
		}
		total += len(byDay[key])
	}
	s.log(fmt.Sprintf("[aistrat] write raw %s: баров=%d, дней=%d (skip <= %s)", ticker, total, len(dayKeys), skipThroughDay))
	return total
}

func (s *AIStrategy) BackfillTicker(ticker string, candles []Bar) int {
	return s.BackfillTickerAt(ticker, candles, sourceInterval(candles), time.Now())
}
func (s *AIStrategy) BackfillTickerAt(ticker string, candles []Bar, source int, at time.Time) int {
	out, err := s.BackfillTickerAtContext(context.Background(), ticker, candles, source, at)
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR historical import (raw_files=%d labeled=%d committed=%t): %v", out.RawFiles, out.Labeled, out.Committed, err))
	}
	return out.Labeled
}

// TrainBackfill — обучает модель на накопленном backfill-датасете (окно последних
// RetrainWindowDays, валидация — последние ValDays), сохраняет модель и возвращает
// размеры выборок и метрики валидации (Блок 3, офлайн).
func (s *AIStrategy) TrainBackfill() (nTrain, nVal int, eval *EvalResult) {
	result, err := s.TrainBackfillContext(context.Background())
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR offline backfill (published=%v): %v", result.Published, err))
		return 0, result.Validation, nil
	}
	return result.Train, result.Validation, result.Evaluation
}

// TrainBackfillNet also returns signal-count diagnostics. Economic performance
// is unavailable without a separate causal execution study; do not rank by NetEval.
func (s *AIStrategy) TrainBackfillNet(costPct float64) (nTrain, nVal int, eval *EvalResult, net *NetEval) {
	result, err := s.TrainBackfillNetContext(context.Background(), costPct)
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR offline backfill diagnostic (published=%v): %v", result.Published, err))
		return 0, result.Validation, nil, nil
	}
	return result.Train, result.Validation, result.Evaluation, result.Diagnostic
}

// LabelAllAndRetrainResult — итог принудительной переразметки и переобучения (кнопка UI).
type LabelAllAndRetrainResult struct {
	ProcessedFiles   int         `json:"processedFiles"`
	TotalFiles       int         `json:"totalFiles"`
	RemainingFiles   int         `json:"remainingFiles"`
	VerifiedSources  int         `json:"verifiedSources,omitempty"`
	TotalSources     int         `json:"totalSources,omitempty"`
	StagingSaved     bool        `json:"stagingSaved"`
	StageID          string      `json:"stageId,omitempty"`
	Resumed          bool        `json:"resumed"`
	DatasetUpdated   bool        `json:"datasetUpdated"`
	WorkflowComplete bool        `json:"workflowComplete"`
	ProcessedDays    int         `json:"processedDays"`
	RemainingDays    int         `json:"remainingDays"`
	ResourceDeferred bool        `json:"resourceDeferred"`
	Usage            WorkUsage   `json:"usage"`
	ModelUpdated     bool        `json:"modelUpdated"` // only after persistence and publication
	Points           int         `json:"points"`       // всего размеченных точек
	Days             int         `json:"days"`         // сколько дней из raw обработано
	Train            int         `json:"train"`
	Val              int         `json:"val"`
	Eval             *EvalResult `json:"eval,omitempty"`
	Net              *NetEval    `json:"net,omitempty"`
	Error            string      `json:"error,omitempty"`
}

// LabelAllAndRetrain — принудительная ПОЛНАЯ переразметка всех сырых данных в raw
// (включая те, что ещё не размечены) и переобучение модели по полученным точкам
// покупки/продажи. Вызывается кнопкой на странице ИИ-модуля. Датасет пересобирается
// с нуля без дубликатов: все дни из raw → анализ-бары (cfg.AnalysisIntervalMin) →
// разметка BUY/SELL → labeled/ подкаталогами → обучение + нет-оценка.
//
// Потокобезопасность: НЕ держит s.mu на время операции — разметка и обучение идут
// ВНЕ блокировки (на копии модели), живой цикл не останавливается. s.mdl/s.dataset
// подменяются коротким Lock (как RetrainFromDiskOffLock). До этого полная переразметка
// (десятки ГБ, 10 лет поминутки) держала s.mu десятки минут и вешала торговый цикл
// до срабатывания watchdog'а (11.10.2026). Память ограничена: raw читается и размечается
// ПОСТОЯННО по одному дню (иначе весь raw, десятки ГБ, упал бы в память разом — OOM /
// signal: killed); в памяти держится только окно обучения RetrainWindowDays.
func (s *AIStrategy) LabelAllAndRetrain() LabelAllAndRetrainResult {
	result, _ := s.LabelAllAndRetrainContext(context.Background())
	return result
}

// RetrainFromDisk — переобучает модель из уже размеченного датасета на диске
// (labeled/ подкаталогами), без запроса к бирже. cutBefore — нижняя граница даты
// (нулевое время — все данные). Используется для ежедневного переобучения и
// для повторных прогонов после изменения параметров модели/разметки.
// Обе совместимые обёртки используют журналируемое обучение вне s.mu.
// Вызывать без удержания s.mu; для явной отмены используйте context-вариант.
func (s *AIStrategy) RetrainFromDisk(cutBefore time.Time) (nTrain, nVal int, eval *EvalResult) {
	result, err := s.RetrainFromDiskContext(context.Background(), cutBefore)
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR offline disk retrain (published=%v): %v", result.Published, err))
		return 0, result.Validation, nil
	}
	return result.Train, result.Validation, result.Evaluation
}

// RetrainFromDiskOffLock — то же, что RetrainFromDisk, но обучение выполняет ВНЕ s.mu:
// читает датасет с диска, обучает КОПИЮ модели и подменяет s.mdl/s.dataset под замком
// (как trainAndValidate в CloseDay). Обязателен для фоновых путей рядом с живой
// торговлей: fitBoost на полном датасете (сотни тысяч точек) занимает минуты —
// под s.mu он блокировал RecommendationByTicker/recommendFrom и вешал торговый
// цикл до срабатывания watchdog'а (02.10.2026 00:06, стартовая сверка CatchUpRetrain).
func (s *AIStrategy) RetrainFromDiskOffLock(cutBefore time.Time) (nTrain, nVal int, eval *EvalResult) {
	result, err := s.RetrainFromDiskOffLockContext(context.Background(), cutBefore)
	if err != nil {
		s.log(fmt.Sprintf("[aistrat] ERROR offline disk retrain off-lock (published=%v): %v", result.Published, err))
		return 0, result.Validation, nil
	}
	return result.Train, result.Validation, result.Evaluation
}

// LoadDatasetFromDisk читает размеченный датасет из подкаталогов labeled/<год>/<мес>/<день>/
// <ticker>.txt (как у raw) и возвращает размеченные бары не старше cutBefore. Тикер каждой
// точки следует из имени файла. Также читает устаревший единый labeled/dataset.tsv для
// обратной совместимости (тикер там пустой). Используется для переобучения модели без
// живых EOD-циклов.
func (s *AIStrategy) LoadDatasetFromDisk(cutBefore time.Time) ([]LabeledBar, error) {
	view, err := readTrainingSnapshot(s.cfg)
	if err != nil {
		return nil, err
	}
	return loadTrainingDataset(view, cutBefore)
}

func loadTrainingDataset(view *trainingSnapshot, cutBefore time.Time) ([]LabeledBar, error) {
	return loadTrainingDatasetContext(context.Background(), view, cutBefore)
}

func loadTrainingDatasetContext(ctx context.Context, view *trainingSnapshot, cutBefore time.Time) ([]LabeledBar, error) {
	var out []LabeledBar
	seen := map[string]string{}
	for _, key := range trainingKeys(view) {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if !strings.HasSuffix(key, ".txt") && key != "dataset.tsv" {
			continue
		}
		raw, err := view.fileContext(ctx, key)
		if err != nil {
			return nil, err
		}
		ticker := strings.TrimSuffix(filepath.Base(key), ".txt")
		if key == "dataset.tsv" {
			ticker = ""
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if err := workSpend(ctx, "", 0, 1); err != nil {
				return nil, err
			}
			if i%1024 == 0 {
				if err := workCheck(ctx); err != nil {
					return nil, err
				}
			}
			if strings.TrimSpace(line) == "" {
				continue
			}
			row, ok := decodeDatasetLine(ticker, line)
			if !ok || !trainingOHLC(row.Bar) {
				return nil, fmt.Errorf("invalid training record %s:%d", key, i+1)
			}
			id := ticker + "/" + row.Bar.Time.UTC().Format(time.RFC3339Nano)
			encoded := canonicalTrainingRow(row)
			if previous, exists := seen[id]; exists {
				if previous != encoded {
					return nil, fmt.Errorf("conflicting duplicate training record")
				}
				continue
			}
			seen[id] = encoded
			if cutBefore.IsZero() || !row.Bar.Time.Before(cutBefore) {
				out = append(out, row)
			}
		}
	}
	return out, nil
}

// decodeDatasetLines разбирает TSV-содержимое файла размеченных точек (строки
// <encodeLine бара> + TAB + target) в LabeledBar с заданным тикером, отбрасывая точки
// раньше cutBefore (нулевое время — все данные).
func (s *AIStrategy) decodeDatasetLines(ticker, data string, cutBefore time.Time) []LabeledBar {
	var out []LabeledBar
	seen := map[string]bool{}
	for _, line := range strings.Split(data, "\n") {
		row, ok := decodeDatasetLine(ticker, line)
		if !ok {
			continue
		}
		key := ticker + "/" + row.Bar.Time.UTC().Format(time.RFC3339Nano)
		if seen[key] || (!cutBefore.IsZero() && row.Bar.Time.Before(cutBefore)) {
			continue
		}
		seen[key] = true
		out = append(out, row)
	}
	return out
}
