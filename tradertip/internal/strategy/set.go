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

	"tradertip/internal/openingrange"
)

// Result — результат оценки одной стратегии по свечам.
type Result struct {
	Name   string  // имя стратегии (ключ для логов, аналитики, фильтров)
	Signal Signal  // Buy / Sell / Hold
	Score  float64 // сила в [-1,1], >0 — «бычья», <0 — «медвежья»
	Fired  bool    // стратегия подала ненулевой сигнал (Buy или Sell)
	Detail string  // человекочитаемые расчёты (уровни, RVOL, паттерн) для лога/UI
	// Set only by the checked external-source boundary, never parsed from Detail.
	providerIssue string
	// Immutable, opt-in research receipt. Never interpreted as a trading signal
	// or exported through Result's JSON/UI fields.
	providerObservation         string
	aiRecommendationObservation string
	aiRecommendationModel       string
	forecastObservation         string
	forecastParameters          string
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
	mu               sync.RWMutex      // защита mutable-состояния «пробоя-ретеста» при web+trade
	providerAdapters map[string]string // declared native wiring; never execution authority
	list             []NamedStrategy
	enabled          map[string]bool               // nil — все включены
	composite        *Composite                    // ссылка на композит для Components/ComponentsMap
	breakout         *breakout                     // ссылка на «пробой-ретест» для выключения вне окна сессии (nil, если не включён)
	ai               func(ticker string) Result    // 12-я стратегия «ИИ-модуль»: сигнал по тикеру из внешнего модуля (nil — нет)
	aiProg           func(ticker string) Result    // 13-я стратегия «ИИ-прогноз»: сигнал по тикеру из aistrat (nil — нет)
	ai2              func(ticker string) Result    // 14-я стратегия «ИИ2-модуль»: сигнал по тикеру из python-ансамбля (nil — нет)
	ai2Prog          func(ticker string) Result    // 15-я стратегия «ИИ2-прогноз»: балл ожидаемой доходности из python-ансамбля (nil — нет)
	ai2Pair          func(string) (Result, Result) // one AI2 observation for both components of an evaluation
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

// AI2ProgName — имя стратегии «ИИ2-прогноз». Сигнал считает изменение цены
// по проверенной точке на заявленном горизонте Python-модели.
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
	// Own selection parameters just as the constructed candle list owns its
	// membership. Later writes to the caller's map must not alter providers or
	// make SnapshotDefinition disagree with that already constructed list.
	if cfg.Enabled != nil {
		selected := make(map[string]bool, len(cfg.Enabled))
		for name, enabled := range cfg.Enabled {
			selected[name] = enabled
		}
		cfg.Enabled = selected
	}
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
	for _, name := range openingrange.Names() {
		if cfg.Enabled[name] {
			variant, _ := openingrange.DefaultConfig().ForVariant(name)
			rule, err := openingrange.New(variant)
			if err != nil {
				panic(err)
			}
			list = append(list, openingRangeNamed{name: name, rule: rule})
		}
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

// BreakoutNeedsM15 reports whether the M15 close could change the breakout
// result. Call it with verified daily and M5 inputs. Missing inputs are not a
// reason to skip a required read.
func (s *Set) BreakoutNeedsM15(daily, m5 []Candle) bool {
	if s.breakout == nil {
		return false
	}
	if len(daily) == 0 || len(m5) < 2 {
		return true
	}
	bull, bear := breakoutRetestPatterns(daily[len(daily)-1], m5)
	return bull != "" || bear != ""
}

// Names возвращает имена включённых стратегий в порядке набора.
func (s *Set) Names() []string {
	out := make([]string, len(s.list))
	for i, st := range s.list {
		out[i] = st.Name()
	}
	return out
}

// TechnicalNames returns the requested candle strategies in evaluation order.
// An empty selection uses all candle strategies.
func TechnicalNames(selection []string) ([]string, error) {
	names := NewSet(SetConfig{}).Names()
	if len(selection) == 0 {
		return names, nil
	}
	if _, err := OpeningRangeSelection(selection); err != nil {
		return nil, err
	}
	names = append(names, openingrange.Names()...)
	requested := make(map[string]bool, len(selection))
	for _, name := range selection {
		requested[name] = true
	}
	var selected []string
	for _, name := range names {
		if requested[name] {
			selected = append(selected, name)
		}
	}
	if len(selected) != len(selection) {
		return nil, fmt.Errorf("укажите уникальные имена свечных стратегий")
	}
	return selected, nil
}

// NameSet lists the standard strategies in the fixed model feature order.
func NameSet() []string {
	return append([]string(nil), defaultOrder...)
}

// AvailableNames also includes the variants that need an explicit profile.
func AvailableNames() []string { return append(NameSet(), openingrange.Names()...) }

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
	delete(s.providerAdapters, AIStrategyName)
	s.mu.Unlock()
}

// SetAIProgSignal — поздняя привязка 13-й стратегии «ИИ-прогноз» к набору: провайдер по
// тикеру возвращает Result из aistrat.ForecastTradePlan. nil отключает стратегию.
func (s *Set) SetAIProgSignal(f func(ticker string) Result) {
	s.mu.Lock()
	s.aiProg = f
	delete(s.providerAdapters, AIProgName)
	s.mu.Unlock()
}

// SetAI2Signal — поздняя привязка 14-й стратегии «ИИ2-модуль»: провайдер по тикеру
// возвращает Result (направление/уверенность мета-модели python-ансамбля). nil отключает.
func (s *Set) SetAI2Signal(f func(ticker string) Result) {
	s.mu.Lock()
	s.detachAI2PairLocked()
	s.ai2 = f
	delete(s.providerAdapters, AI2StrategyName)
	s.mu.Unlock()
}

// SetAI2ProgSignal — поздняя привязка 15-й стратегии «ИИ2-прогноз»: провайдер по тикеру
// возвращает Result (нормированная ожидаемая доходность). nil отключает стратегию.
func (s *Set) SetAI2ProgSignal(f func(ticker string) Result) {
	s.mu.Lock()
	s.detachAI2PairLocked()
	s.ai2Prog = f
	delete(s.providerAdapters, AI2ProgName)
	s.mu.Unlock()
}

// EvaluateAllForTicker — как EvaluateAll, плюс (если подключён ИИ-модуль) 12-я
// стратегия «ИИ-модуль» по этому тикеру: её сигнал становится частью композита/балла
// набора и строки [стратегии]. Используется анализом движка; набор aistrat (без
// провайдера) остаётся из 11 свечных стратегий.
func (s *Set) EvaluateAllForTicker(cs []Candle, ticker string) []Result {
	providers := s.selectedProviders(ticker)
	return appendProviderResults(s.EvaluateAll(cs), ticker, providers)
}

// EvaluateMTFResultForTicker evaluates the same selected source set as the
// ordinary and all-results MTF routes. Aggregate exactly these returned results.
func (s *Set) EvaluateMTFResultForTicker(work []Candle, bias MTFCandles, ticker string) (Signal, float64, string, []Result) {
	rs := s.EvaluateAllMTFForTicker(work, bias, ticker)
	sig, score, reason := s.aggregate(rs)
	return sig, score, reason, rs
}

// EvaluateAllMTFForTicker includes only configured, enabled external providers.
func (s *Set) EvaluateAllMTFForTicker(work []Candle, bias MTFCandles, ticker string) []Result {
	providers := s.selectedProviders(ticker)
	return appendProviderResults(s.EvaluateAllMTF(work, bias), ticker, providers)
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

// WinningFrom returns the source of the direction selected from these results.
func (s *Set) WinningFrom(rs []Result) string {
	return s.SelectFrom(rs).Winner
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
	selected := s.SelectFrom(rs)
	return selected.TP, selected.SL
}

func (s *Set) aggregate(rs []Result) (Signal, float64, string) {
	selected := s.SelectFrom(rs)
	return selected.Signal, selected.Score, selected.Reason
}

// Selection binds a direction, its provenance and its levels to a single
// evaluation. A tied recommendation has no winning strategy or levels.
type Selection struct {
	Signal Signal
	Score  float64
	Reason string
	Winner string
	TP, SL float64
}

// SelectFrom combines one already evaluated strategy set. The score retains
// its original units, including the mean of the components when none fired.
func (s *Set) SelectFrom(rs []Result) Selection {
	bestBuy, bestSell := -1.0, -1.0
	buyIndex, sellIndex := -1, -1
	buyFired, sellFired := false, false
	var fired []string
	sum := 0.0
	for i, r := range rs {
		sum += r.Score
		if !r.Fired {
			continue
		}
		switch r.Signal {
		case Buy:
			buyFired = true
			if a := math.Abs(r.Score); a > bestBuy {
				bestBuy, buyIndex = a, i
			}
			fired = append(fired, fmt.Sprintf("%s (%s)", r.Name, r.Detail))
		case Sell:
			sellFired = true
			if a := math.Abs(r.Score); a > bestSell {
				bestSell, sellIndex = a, i
			}
			fired = append(fired, fmt.Sprintf("%s (%s)", r.Name, r.Detail))
		}
	}
	sig := Hold
	score := 0.0
	winner := -1
	switch {
	case buyFired && sellFired:
		switch {
		case bestBuy > bestSell:
			sig, score, winner = Buy, bestBuy, buyIndex
		case bestSell > bestBuy:
			sig, score, winner = Sell, -bestSell, sellIndex
		}
	case buyFired:
		sig, score, winner = Buy, bestBuy, buyIndex
	case sellFired:
		sig, score, winner = Sell, -bestSell, sellIndex
	default:
		if len(rs) > 0 {
			score = sum / float64(len(rs))
		}
	}
	reason := ""
	if len(fired) > 0 {
		reason = "Сработали стратегии: " + strings.Join(fired, "; ")
	}
	selected := Selection{Signal: sig, Score: score, Reason: s.providerReason(rs, sig, reason)}
	if winner >= 0 && score != 0 {
		r := rs[winner]
		selected.Winner, selected.TP, selected.SL = r.Name, r.TP, r.SL
	}
	return selected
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
