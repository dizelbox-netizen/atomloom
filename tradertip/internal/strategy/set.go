package strategy

// Файл set.go — «набор» торговых стратегий. Вместо единственной композитной
// стратегии программа оценивает список независимых стратегий (пробой-ретест,
// отскок от уровня, ложный пробой, канал, паттерны, объёмы, Фибоначчи, пивоты,
// отскок по тренду и композит), и итоговая рекомендация строится как OR: если
// сработала ЛЮБАЯ стратегия (подала Buy или Sell) — её сигнал становится итоговым.
// Набор реализует интерфейс CandleScored, поэтому все существующие вызовы
// strategy.Evaluate(ind, cs) продолжают работать без изменений.

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

// Result — результат оценки одной стратегии по свечам.
type Result struct {
	Name   string  // имя стратегии (ключ для логов, аналитики, фильтров)
	Signal Signal  // Buy / Sell / Hold
	Score  float64 // сила в [-1,1], >0 — «бычья», <0 — «медвежья»
	Fired  bool    // стратегия подала ненулевой сигнал (Buy или Sell)
	Detail string  // человекочитаемые расчёты (уровни, RVOL, паттерн) для лога/UI
	// TP/SL — целевая цена выхода (тейк-профит) и ориентир защитного стоп-лосса в
	// денежных единицах, если стратегия задаёт их явно (например, «канал»: тейк у
	// верхней границы, стоп у нижней). 0 — стратегия своих уровней не задаёт,
	// тогда движок берёт общий расчёт из волатильности/ATR.
	TP float64
	SL float64
	// Components — 14 баллов композита. Заполняется только результатом стратегии
	// «композит»; поле позволяет переиспользовать один проход вместо повторного
	// ComponentsCandles на каждом баре.
	Components []float64
}

// NamedStrategy — торговая стратегия с именем и свечной оценкой.
type NamedStrategy interface {
	Name() string
	Evaluate(cs []Candle) Result
}

// SetConfig — конфигурация набора стратегий.
type SetConfig struct {
	// Enabled — какие стратегии включить по имени; nil или пустая — все.
	Enabled map[string]bool
	// Composite — композитная стратегия (первая в наборе, источник 14 компонентов
	// для модели). nil — создаётся NewComposite().
	Composite *Composite
	// AISignal — внешний провайдер сигнала ИИ-модуля по тикеру (12-я стратегия набора).
	// Не влияет на свечные стратегии и набор aistrat; nil — набор из 11 свечных стратегий
	// (ИИ-модуль отсутствует, его признак = 0).
	AISignal func(ticker string) Result
}

// Set — набор стратегий в фиксированном порядке (первая — «композит»).
type Set struct {
	mu        sync.RWMutex // защита mutable-состояния «пробоя-ретеста» при web+trade
	list      []NamedStrategy
	enabled   map[string]bool            // nil — все включены
	composite *Composite                 // ссылка на композит для Components/ComponentsMap
	breakout  *breakout                  // ссылка на «пробой-ретест» для выключения вне окна сессии (nil, если не включён)
	ai        func(ticker string) Result // 12-я стратегия «ИИ-модуль»: сигнал по тикеру из внешнего модуля (nil — нет)
	aiProg    func(ticker string) Result // 13-я стратегия «ИИ-прогноз»: сигнал по тикеру из aistrat (nil — нет)
	ai2       func(ticker string) Result // 14-я стратегия «ИИ2-модуль»: сигнал по тикеру из python-ансамбля (nil — нет)
	ai2Prog   func(ticker string) Result // 15-я стратегия «ИИ2-прогноз»: балл ожидаемой доходности из python-ансамбля (nil — нет)
}

// AIStrategyName — имя 12-й стратегии набора: ИИ-модуль (aistrat). В отличие от
// остальных, она не оценивается по свечам: её результат подставляется по тикеру из
// внешнего ИИ-модуля через Set.SetAISignal (см. EvaluateAllForTicker). Во внутреннем
// наборе aistrat (без провайдера) её балл всегда 0, поэтому признаки модели aistrat
// размерности не меняют.
const AIStrategyName = "ИИ-модуль"

// AIProgName — имя 13-й стратегии набора: «ИИ-прогноз» (по прогнозной кривой цены дня).
// Как и ИИ-модуль, она не оценивается по свечам: результат по тикеру подставляет
// внешний провайдер через Set.SetAIProgSignal (aistrat.ForecastTradePlan).
const AIProgName = "ИИ-прогноз"

// AI2StrategyName — имя 14-й стратегии набора: «ИИ2-модуль» (python-ансамбль
// LightGBM+TCN+Attention из trading_system). Не оценивается по свечам: направление
// и уверенность мета-модели подставляются по тикеру из predictions.json через
// Set.SetAI2Signal.
const AI2StrategyName = "ИИ2-модуль"

// AI2ProgName — имя 15-й стратегии набора: «ИИ2-прогноз» — нормированная ожидаемая
// доходность гор.10 баров от python-ансамбля + путь прогноза для графика (розовый).
const AI2ProgName = "ИИ2-прогноз"

// NStrategies — число стратегий набора (стабильный размер признакового вектора модели).
// 11 свечных стратегий + ИИ-модуль (12-я) + ИИ-прогноз (13-я) + ИИ2-модуль (14-я) +
// ИИ2-прогноз (15-я); последние четыре подставляются по тикеру.
const NStrategies = 15

// defaultOrder — имена стратегий в порядке набора (стабильный порядок признаков модели).
var defaultOrder = []string{
	"композит", "пробой-ретест", "отскок-уровень", "ложный-пробой", "канал",
	"паттерны", "объёмы", "фибоначчи", "пивот", "отскок-тренд", "моментум",
	AIStrategyName, AIProgName, AI2StrategyName, AI2ProgName,
}

// MTFCandles — мультитаймфреймовые данные для MTF-стратегий (например трёхшагового
// «пробоя-ретеста»): высокий таймфрейм задаёт уровень/диапазон, средний — подтверждение
// (закрытие за уровнем), рабочий — точку входа (ретест + разворотная свеча).
type MTFCandles struct {
	Working []Candle // свечи рабочего интервала (для прочих стратегий набора)
	Daily   []Candle // дневные (1440) — вчерашние High/Low как диапазон
	M15     []Candle // 15-минутные — закрытие за границей (фильтр ложных проколов)
	M5      []Candle // 5-минутные — ретест уровня и разворотная свеча (вход)
}

// MTFStrategy — торговая стратегия, чувствительная к мультитаймфреймовым данным.
// Стратегии, реализующие этот интерфейс, при оценке через EvaluateAllMTF получают
// MTFCandles; остальные в наборе оцениваются по рабочим свечам как обычно.
type MTFStrategy interface {
	NamedStrategy
	EvaluateMTF(c MTFCandles) Result
}

// NewSet собирает набор всех стратегий в порядке defaultOrder. Стратегии, выключенные
// через cfg.Enabled, в набор не попадают.
func NewSet(cfg SetConfig) *Set {
	comp := cfg.Composite
	if comp == nil {
		comp = NewComposite()
	}
	// «Пробой-ретест» — указатель, чтобы движок мог включать/выключать его по окну
	// торговой сессии (первые 30 минут после открытия).
	bk := &breakout{Period: 20, RVOLThr: 1.15}
	ret := &Set{enabled: cfg.Enabled, composite: comp, ai: cfg.AISignal}
	all := []NamedStrategy{
		compositeNamed{comp},
		bk,
		bounce{Period: 20, ATRMult: 1.5},
		falseBreak{Period: 20, ATRMult: 0.75},
		channel{Period: 20, RangePct: 0.35},
		patterns{},
		volume{RVOLThr: 1.3, Window: 20},
		fibonacci{Window: 60},
		pivot{AVOLThr: 1.1},
		trendBounce{Fast: 10, Slow: 30, ATRMult: 1.0},
		momentum{Slow: 30, Fast: 10, MomWindow: 10, MomMin: 0.01, RVOL: 1.2, MaxStretch: 3, PullBars: 3},
	}
	list := make([]NamedStrategy, 0, len(all))
	for _, s := range all {
		if len(cfg.Enabled) > 0 && !cfg.Enabled[s.Name()] {
			continue
		}
		list = append(list, s)
	}
	ret.list = list
	if len(cfg.Enabled) == 0 || cfg.Enabled["пробой-ретест"] {
		ret.breakout = bk
	}
	return ret
}

// SetBreakoutWindow включает/выключает стратегию «пробой-ретест» (поле Disabled на
// общей ссылке). Движок вызывает её каждый цикл по таймовому окну: стратегия считается
// только в первые 30 минут торговой сессии (по закрытию вчерашнего дня), вне окна — Hold.
func (s *Set) SetBreakoutWindow(on bool) {
	if s.breakout != nil {
		s.mu.Lock()
		s.breakout.Disabled = !on
		s.mu.Unlock()
	}
}

// Names возвращает имена включённых стратегий в порядке набора.
func (s *Set) Names() []string {
	out := make([]string, len(s.list))
	for i, st := range s.list {
		out[i] = st.Name()
	}
	return out
}

// NameSet возвращает имена всех стратегий (включая отключённые) — для валидации флагов.
func NameSet() []string {
	return append([]string(nil), defaultOrder...)
}

// EvaluateAll оценивает каждую включённую стратегию и возвращает результаты
// в порядке набора.
func (s *Set) EvaluateAll(cs []Candle) []Result {
	out := make([]Result, len(s.list))
	for i, st := range s.list {
		out[i] = s.evaluate(st, cs)
	}
	return out
}

// EvaluateAllMTF оценивает стратегии набора с учётом мультитаймфреймовых данных.
// MTF-стратегии (реализуют MTFStrategy) вызываются EvaluateMTF(bias), прочие —
// Evaluate(work). Пустой bias (нет Daily/M15/M5) равносилен обычному EvaluateAll(work).
func (s *Set) EvaluateAllMTF(work []Candle, bias MTFCandles) []Result {
	out := make([]Result, len(s.list))
	bias.Working = work
	for i, st := range s.list {
		if m, ok := st.(MTFStrategy); ok && len(bias.Daily)+len(bias.M15)+len(bias.M5) > 0 {
			s.mu.RLock()
			out[i] = m.EvaluateMTF(bias)
			s.mu.RUnlock()
		} else {
			out[i] = s.evaluate(st, work)
		}
	}
	return out
}

// EvaluateMTFResult сводит оценку набора с MTF-данными к (сигнал, балл, причина)
// и возвращает результаты каждого компонента (для Winning/Strats/StratsMap).
func (s *Set) EvaluateMTFResult(work []Candle, bias MTFCandles) (Signal, float64, string, []Result) {
	rs := s.EvaluateAllMTF(work, bias)
	sig, score, reason := s.aggregate(rs)
	return sig, score, reason, rs
}

// SetAISignal — поздняя привязка 12-й стратегии «ИИ-модуль» к набору (ИИ-модуль
// создаётся после набора в main). Ниже callable — функция, возвращающая Result ИИ-модуля
// по тикеру; nil или nil-функция отключает 12-ю стратегию (набор из 11 свечных).
func (s *Set) SetAISignal(f func(ticker string) Result) {
	s.mu.Lock()
	s.ai = f
	s.mu.Unlock()
}

// SetAIProgSignal — поздняя привязка 13-й стратегии «ИИ-прогноз» к набору: провайдер по
// тикеру возвращает Result из aistrat.ForecastTradePlan. nil отключает стратегию.
func (s *Set) SetAIProgSignal(f func(ticker string) Result) {
	s.mu.Lock()
	s.aiProg = f
	s.mu.Unlock()
}

// SetAI2Signal — поздняя привязка 14-й стратегии «ИИ2-модуль»: провайдер по тикеру
// возвращает Result (направление/уверенность мета-модели python-ансамбля). nil отключает.
func (s *Set) SetAI2Signal(f func(ticker string) Result) {
	s.mu.Lock()
	s.ai2 = f
	s.mu.Unlock()
}

// SetAI2ProgSignal — поздняя привязка 15-й стратегии «ИИ2-прогноз»: провайдер по тикеру
// возвращает Result (нормированная ожидаемая доходность). nil отключает стратегию.
func (s *Set) SetAI2ProgSignal(f func(ticker string) Result) {
	s.mu.Lock()
	s.ai2Prog = f
	s.mu.Unlock()
}

// aiResult возвращает результат 12-й стратегии «ИИ-модуль» по тикеру, либо (nil, false),
// если провайдер не задан.
func (s *Set) aiResult(ticker string) (Result, bool) {
	s.mu.RLock()
	f := s.ai
	s.mu.RUnlock()
	if f == nil {
		return Result{}, false
	}
	return f(ticker), true
}

// aiProgResult возвращает результат 13-й стратегии «ИИ-прогноз» по тикеру, либо
// (Result{}, false), если провайдер не задан.
func (s *Set) aiProgResult(ticker string) (Result, bool) {
	s.mu.RLock()
	f := s.aiProg
	s.mu.RUnlock()
	if f == nil {
		return Result{}, false
	}
	return f(ticker), true
}

// ai2Result возвращает результат 14-й стратегии «ИИ2-модуль» по тикеру, либо
// (Result{}, false), если провайдер не задан.
func (s *Set) ai2Result(ticker string) (Result, bool) {
	s.mu.RLock()
	f := s.ai2
	s.mu.RUnlock()
	if f == nil {
		return Result{}, false
	}
	return f(ticker), true
}

// ai2ProgResult возвращает результат 15-й стратегии «ИИ2-прогноз» по тикеру, либо
// (Result{}, false), если провайдер не задан.
func (s *Set) ai2ProgResult(ticker string) (Result, bool) {
	s.mu.RLock()
	f := s.ai2Prog
	s.mu.RUnlock()
	if f == nil {
		return Result{}, false
	}
	return f(ticker), true
}

// EvaluateAllForTicker — как EvaluateAll, плюс (если подключён ИИ-модуль) 12-я
// стратегия «ИИ-модуль» по этому тикеру: её сигнал становится частью композита/балла
// набора и строки [стратегии]. Используется анализом движка; набор aistrat (без
// провайдера) остаётся из 11 свечных стратегий.
func (s *Set) EvaluateAllForTicker(cs []Candle, ticker string) []Result {
	rs := s.EvaluateAll(cs)
	if r, ok := s.aiResult(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.aiProgResult(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.ai2Result(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.ai2ProgResult(ticker); ok {
		rs = append(rs, r)
	}
	return rs
}

// EvaluateMTFResultForTicker — MTF-аналог EvaluateMTFResult с подключением ИИ-модуля
// по тикеру (12-я стратегия набора).
func (s *Set) EvaluateMTFResultForTicker(work []Candle, bias MTFCandles, ticker string) (Signal, float64, string, []Result) {
	rs := s.EvaluateAllMTF(work, bias)
	if r, ok := s.aiResult(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.aiProgResult(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.ai2Result(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.ai2ProgResult(ticker); ok {
		rs = append(rs, r)
	}
	sig, score, reason := s.aggregate(rs)
	return sig, score, reason, rs
}

// EvaluateAllMTFForTicker — версия EvaluateAllMTF с подключением ИИ-модуля по тикеру.
func (s *Set) EvaluateAllMTFForTicker(work []Candle, bias MTFCandles, ticker string) []Result {
	rs := s.EvaluateAllMTF(work, bias)
	if r, ok := s.aiResult(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.aiProgResult(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.ai2Result(ticker); ok {
		rs = append(rs, r)
	}
	if r, ok := s.ai2ProgResult(ticker); ok {
		rs = append(rs, r)
	}
	return rs
}

// ScoresFrom переводит готовые результаты стратегий в признаковый вектор силы в
// стабильном порядке defaultOrder (размер NStrategies) — для MTF-пути оценки.
func (s *Set) ScoresFrom(rs []Result) []float64 {
	out := make([]float64, NStrategies)
	byName := make(map[string]float64, len(rs))
	for _, r := range rs {
		byName[r.Name] = r.Score
	}
	for i, name := range defaultOrder {
		if v, ok := byName[name]; ok {
			out[i] = v
		}
	}
	return out
}

// WinningFrom возвращает имя сильнейшей сработавшей стратегии из готовых результатов.
func (s *Set) WinningFrom(rs []Result) string {
	best, bestAbs := "", 0.0
	for _, r := range rs {
		if !r.Fired {
			continue
		}
		if a := math.Abs(r.Score); a > bestAbs {
			best, bestAbs = r.Name, a
		}
	}
	return best
}

// ScoreMapFrom возвращает силу каждой стратегии как карту «имя → балл».
func (s *Set) ScoreMapFrom(rs []Result) map[string]float64 {
	m := make(map[string]float64, len(rs))
	for _, r := range rs {
		m[r.Name] = r.Score
	}
	return m
}

// FiredMap возвращает карту «имя стратегии → подал ли она сигнал» для текущего бара.
// Нужна движку для конфликт-вето: ненулевой балл стратегии в Hold — это сила тренда,
// а не противоположная рекомендация, и вход блокировать нельзя.
func (s *Set) FiredMap(cs []Candle) map[string]bool {
	return s.FiredMapFrom(s.EvaluateAll(cs))
}

// FiredMapFrom переводит готовые результаты в карту сработавших стратегий.
func (s *Set) FiredMapFrom(rs []Result) map[string]bool {
	m := make(map[string]bool, len(rs))
	for _, r := range rs {
		m[r.Name] = r.Fired
	}
	return m
}

// Scores возвращает силу каждой стратегии набора в стабильном порядке defaultOrder
// (признаковый вектор для самообучаемой модели). Отключённые стратегии дают 0 —
// размер вектора всегда NStrategies.
func (s *Set) Scores(cs []Candle) []float64 {
	return s.ScoresFrom(s.EvaluateAll(cs))
}

// ScoreMap возвращает силу каждой включённой стратегии как карту «имя → балл»
// (для UI-чипов и debug-лога).
func (s *Set) ScoreMap(cs []Candle) map[string]float64 {
	return s.ScoreMapFrom(s.EvaluateAll(cs))
}

// Components возвращает 14 значений композита (признаки модели) — в порядке
// compositeNames. Пустой вектор при недостатке данных.
func (s *Set) Components(cs []Candle) []float64 {
	return s.composite.ComponentsCandles(cs)
}

// ComponentsFrom переиспользует вектор из уже посчитанного результата композита.
// Если композит отключен, делает fallback-расчет, чтобы размер признаков не менялся.
func (s *Set) ComponentsFrom(rs []Result, cs []Candle) []float64 {
	for _, r := range rs {
		if r.Name == "композит" && len(r.Components) == len(compositeNames) {
			return r.Components
		}
	}
	return s.composite.ComponentsCandles(cs)
}

// ComponentsMap возвращает компоненты композита как карту «имя → балл» (для UI-чипов).
func (s *Set) ComponentsMap(cs []Candle) map[string]float64 {
	return s.composite.ComponentsMap(cs)
}

// SignalCandles — итоговая рекомендация набора (OR): Buy, если любая стратегия
// подала Buy; иначе Sell, если любая подала Sell; иначе Hold. При одновременном
// Buy и Sell берётся сторона с большей |Score| (равенство → Hold). Reason — список
// сработавших стратегий с деталями.
func (s *Set) SignalCandles(cs []Candle) (Signal, string) {
	sig, reason, _ := s.EvaluateCandles(cs)
	return sig, reason
}

// ScoreCandles — агрегированная сила набора в [-1,1]: |Score| самой сильной
// сработавшей стратегии со своим знаком; если ни одна не сработала — среднее
// по всем (нейтральный «держать»).
func (s *Set) ScoreCandles(cs []Candle) float64 {
	_, _, score := s.EvaluateCandles(cs)
	return score
}

// EvaluateCandles — единая точка для CandleEvaluated: один проход по набору
// гарантирует, что сигнал и балл получены из одного и того же состояния стратегий.
func (s *Set) EvaluateCandles(cs []Candle) (Signal, string, float64) {
	sig, score, reason := s.AggregateFrom(s.EvaluateAll(cs))
	return sig, reason, score
}

// AggregateFrom — чистая агрегация готовых результатов; позволяет считать набор
// один раз и переиспользовать rs для модели/UI/уровней стратегии.
func (s *Set) AggregateFrom(rs []Result) (Signal, float64, string) {
	return s.aggregate(rs)
}

// Winning возвращает имя сильнейшей сработавшей стратегии («», если ни одна не сработала).
// Используется для записи в аналитику и Trade.Strategy.
func (s *Set) Winning(cs []Candle) string {
	return s.WinningFrom(s.EvaluateAll(cs))
}

// evaluate читает общее состояние набора под RLock: несколько горутин (автотрейдер
// и дашборд) могут одновременно считать один и тот же ind.
func (s *Set) evaluate(st NamedStrategy, cs []Candle) Result {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return st.Evaluate(cs)
}

// SignalLevels возвращает явные ориентиры (тейк-профит, стоп-лосс) сильнейшей
// сработавшей стратегии — той же, что выбирает Winning. Если ни одна стратегия не
// задала уровней (TP/SL == 0), возвращает (0, 0): движок использует общий расчёт.
func (s *Set) SignalLevels(cs []Candle) (tp, sl float64) {
	return s.SignalLevelsFrom(s.EvaluateAll(cs))
}

// SignalLevelsFrom — чистая версия SignalLevels для уже посчитанных результатов.
// Важно использовать ровно тот же rs, из которого собран сигнал: при MTF-пути
// уровни «канала» иначе могут прийти от другого прохода по обычным свечам.
func (s *Set) SignalLevelsFrom(rs []Result) (tp, sl float64) {
	bestAbs := 0.0
	for _, r := range rs {
		if !r.Fired {
			continue
		}
		if a := math.Abs(r.Score); a > bestAbs {
			bestAbs = a
			tp, sl = r.TP, r.SL
		}
	}
	return tp, sl
}

// aggregate сводит результаты в (сигнал, балл, причина). Реализация OR по плану:
// любые Buy → Buy (если нет Sell с большей силой), иначе любые Sell → Sell.
func (s *Set) aggregate(rs []Result) (Signal, float64, string) {
	bestBuy, bestSell := -1.0, -1.0
	buyFired, sellFired := false, false
	var fired []string
	sum := 0.0
	for _, r := range rs {
		sum += r.Score
		if !r.Fired {
			continue
		}
		switch r.Signal {
		case Buy:
			buyFired = true
			if a := math.Abs(r.Score); a > bestBuy {
				bestBuy = a
			}
			fired = append(fired, fmt.Sprintf("%s (%s)", r.Name, r.Detail))
		case Sell:
			sellFired = true
			if a := math.Abs(r.Score); a > bestSell {
				bestSell = a
			}
			fired = append(fired, fmt.Sprintf("%s (%s)", r.Name, r.Detail))
		}
	}
	sig := Hold
	score := 0.0
	switch {
	case buyFired && sellFired:
		switch {
		case bestBuy > bestSell:
			sig, score = Buy, bestBuy
		case bestSell > bestBuy:
			sig, score = Sell, -bestSell
		}
	case buyFired:
		sig, score = Buy, bestBuy
	case sellFired:
		sig, score = Sell, -bestSell
	default:
		if len(rs) > 0 {
			score = sum / float64(len(rs))
		}
	}
	reason := ""
	if len(fired) > 0 {
		reason = "Сработали стратегии: " + strings.Join(fired, "; ")
	}
	return sig, score, reason
}

// compositeNamed — обёртка Composite в NamedStrategy (первая стратегия набора).
type compositeNamed struct{ c *Composite }

func (w compositeNamed) Name() string { return "композит" }

func (w compositeNamed) Evaluate(cs []Candle) Result {
	// Один проход сразу дает сигнал, балл и 14 компонентов; иначе ComponentsCandles
	// повторно запускает все индикаторы на каждом баре.
	sig, det, score, comps := w.c.evaluateCandlesDetailed(cs)
	return Result{Name: "композит", Signal: sig, Score: score, Fired: sig != Hold,
		Detail: det, Components: comps}
}

// --------- общие хелперы для стратегий ---------

// rvolLast возвращает относительный объём: сумма объёмов последних k свечей к
// предыдущим k. >1 — повышенная активность (подтверждение пробоя/распределения).
func rvolLast(cs []Candle, k int) float64 {
	n := len(cs)
	if n < 2*k {
		return 1
	}
	recent, earlier := 0.0, 0.0
	for i := n - k; i < n; i++ {
		recent += cs[i].Volume
	}
	for i := n - 2*k; i < n-k; i++ {
		earlier += cs[i].Volume
	}
	if earlier <= 0 {
		return 1
	}
	return recent / earlier
}

// rangeK возвращает нормализованную позицию последней цены внутри диапазона
// [lo, hi] последних период баров (аналог %K): 0 — у нижней границы, 1 — у верхней.
// NaN при недостатке данных.
func rangeK(cs []Candle, period int) (k float64, lo, hi float64) {
	n := len(cs)
	if n < period+1 || period <= 0 {
		return math.NaN(), 0, 0
	}
	lo, hi = math.Inf(1), math.Inf(-1)
	for i := n - period; i < n; i++ {
		if cs[i].Low < lo {
			lo = cs[i].Low
		}
		if cs[i].High > hi {
			hi = cs[i].High
		}
	}
	last := cs[n-1].Close
	if hi <= lo {
		return math.NaN(), lo, hi
	}
	return (last - lo) / (hi - lo), lo, hi
}

// swingHigh/Low находят пик/дно свежего движения: максимальный High / минимальный
// Low за последние window баров, без учета последнего бара.
func swingHigh(cs []Candle, window int) float64 {
	n := len(cs)
	if n < 2 {
		return math.NaN()
	}
	from := 0
	if n-1-window > from {
		from = n - 1 - window
	}
	hi := cs[from].High
	for i := from; i < n-1; i++ {
		if cs[i].High > hi {
			hi = cs[i].High
		}
	}
	return hi
}

func swingLow(cs []Candle, window int) float64 {
	n := len(cs)
	if n < 2 {
		return math.NaN()
	}
	from := 0
	if n-1-window > from {
		from = n - 1 - window
	}
	lo := cs[from].Low
	for i := from; i < n-1; i++ {
		if cs[i].Low < lo {
			lo = cs[i].Low
		}
	}
	return lo
}

// sortedCopy — вспомогательная копия с сортировкой (для квартилей/пивотов).
func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	c := append([]float64(nil), v...)
	sort.Float64s(c)
	return c[len(c)/2]
}
