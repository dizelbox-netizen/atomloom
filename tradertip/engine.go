package main

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/model"
	"tradertip/internal/moex"
	"tradertip/internal/news"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// debugEnabled — выводить подробный отладочный лог (флаг --debug): попытки создания
// автоматических и ручных заявок и детали расчётов. По умолчанию выключено.
var debugEnabled bool

// debugf пишет отладочное сообщение в консоль только при --debug.
func debugf(format string, args ...any) {
	if debugEnabled {
		log.Printf("[debug] "+format, args...)
	}
}

// Action — решение автоторгового движка по одной бумаге.
type Action struct {
	Ticker string
	IsBuy  bool
	Shares int
	Price  float64 // лимитная цена (<=0 — рыночная)
	Reason string
	// Short — это ОТКРЫТИЕ короткой позиции (продажа без наличия). Выставляется
	// только на шорт-входе, чтобы гейтить его как вход и отмечать в журнале.
	Short bool
}

// EngineConfig — настройки принятия решений (без состояния).
type EngineConfig struct {
	TakeProfit bool          // продавать также при достижении TakeProfit
	Cooldown   time.Duration // не пере-открывать покупку по бумаге чаще этого интервала
	MaxShare   float64       // верхняя доля свободного капитала на одну бумагу
	// Trailing — скользящий стоп-лосс: стоп движется только вверх за ценой, чтобы
	// прибыльные позиции «защёлкивали» прибыль и не скатывались в минус.
	Trailing bool
	// MinStopPct — нижняя граница стопа, доля цены. Защищает от ложных стопов на
	// малой волатильности 1-минутных свечей (стоп не должен быть «теснее» этой доли)
	// и одинаково влияет на размер позиции (чем шире стоп — тем меньше риск-размер).
	MinStopPct float64
	// Manual — не исполнять заявки автоматически, а выводить их в список
	// «предложенных» и ждать ручного подтверждения в веб-интерфейсе.
	Manual bool
	// TrendBars — трендовый фильтр НОВЫХ покупок: при > 0 открывать длинные позиции
	// только при цене выше SMA(TrendBars) (не «ловить падающие ножи»). 0 — выключено.
	TrendBars int
	// Short — разрешена ли маржинальная торговля/шорты (открытие короткой позиции
	// по сигналу продажи без бумаги в портфеле). Выключено по умолчанию.
	Short bool
	// Leverage — плечо при открытии шорта (маржа = notional/Leverage). 0 → 1.
	Leverage float64
	// LivePrice — при выставлении заявки дотаскивать лимитную цену до живой
	// биржевой котировки (лучшего ask для покупки / лучшего bid для продажи),
	// если расчётная цена из свечей не пересекает спред. Если живая котировка
	// недоступна (ErrNoLiveQuote) — используется расчётная цена.
	LivePrice bool
	// MaxOrderErrors — после скольких подряд идущих ошибок размещения заявок
	// брокером приостановить НОВЫЕ входы (аналог «Max not hedged» из «Викинга»).
	// 0 — выключено (никогда не паузить). Защитные продажи/стопы не блокируются.
	MaxOrderErrors int

	// GuardExitProfit (из StockHero «Minimum Profit for Indicator Trigger»): выходить
	// по разворотному сигналу (Sell для лонга / Buy для шорта) только если сделка уже
	// в прибыли после издержек; убыточной позиции даём дожить до стопа. Стоп/тейк и
	// жёсткий выход до закрытия дня не затрагиваются.
	GuardExitProfit bool

	// ScaleOut — каскадный тейк-профит (StockHero Trailing Take Profit): при первом
	// достижении тейка фиксировать ScaleFirst-долю позиции (выход частями), остаток
	// «ехать» дальше по скользящему стопу/сигналу. Действует только вместе с TakeProfit.
	ScaleOut   bool
	ScaleFirst float64 // доля позиции, фиксируемая на первом тейке (по умолчанию 0.5)

	// ManageWinners — «контроль прибыли» (управление победителем): при достижении
	// тейк-профита НЕ продавать сразу, а взять позицию на контроль и вести её по
	// скользящему пику, пока бумага растёт; фиксировать прибыль только когда рост
	// закончился — цена откатилась от пика на ManageWinPct (допустимые колебания).
	// Максимизирует прибыль растущего тренда. Действует вместе с TakeProfit.
	ManageWinners bool
	// ManageWinPct — допустимый откат от пика (доля цены), после которого рост
	// считается завершённым и прибыль фиксируется. 0 — по умолчанию 2×волатильности.
	ManageWinPct float64

	// HTFBars — старший таймфрейм как фильтр направления (TrendSpider multi-timeframe):
	// новые длинные входы только при восходящем тренде дневного SMA(HTFBars), шорт — при
	// нисходящем. 0 — выключено. При рабочем интервале >= 1440 не применяется.
	HTFBars int

	// SignalTPPct / SignalSLPct — целевая прибыль и запас стопа для forward-математики
	// качества сигналов (Tickeron: +2% — хит, −2% — мисс). Горизонт — SignalHorizon.
	SignalTPPct   float64
	SignalSLPct   float64
	SignalHorizon time.Duration

	// RVOLMin — нижний порог относительного объёма для НОВЫХ входов (Scanz/TrendSpider):
	// 0 — выключено. При >0 вход по шортиво/лонгу засчитывается только если q.RVOL >= RVOLMin
	// (подтверждение движения объёмом).
	RVOLMin float64

	// KnifePct — страж «падающего ножа»: минимальное свежее падение цены за последние
	// ~10 свечей (имнульс, %), при котором НОВЫЙ длинный вход блокируется (не «ловить нож»);
	// для шортов — блок при резком росте на тот же порог. 0 — выключено.
	KnifePct float64

	// MinEntryScore — минимальный балл композита для НОВЫХ входов (длинных и шортов),
	// |Score| слабее порога не открывается. 0 — выключено. По дневным данным средний
	// балл прибыльных и убыточных входов почти не различается, поэтому это не «отбор
	// сильных» — порог отсекает в основном мелкие стопы и снижает оборот/комиссии.
	MinEntryScore float64

	// MaxPositions — лимит числа одновременных ДЛИННЫХ позиций (топ-N по силе, Trade Ideas
	// Money Machine). 0 — без ограничения. При достижении лимита новые лонги не открываются.
	MaxPositions int

	// BlockedTickers — тикеры, по которым НЕЛЬЗЯ открывать новые входы (устойчиво
	// убыточные бумаги из контура адаптивной обратной связи). Runtime-поле, заполняется
	// в Cycle перед decide; в стабильный конфиг не входит.
	BlockedTickers map[string]bool
	// MaxShorts — то же для одновременных шортов.
	MaxShorts int

	// Rebalance — тримминг перевесов к целевому весу (Composer): держать долю позиции в
	// депозите не выше целевой доли (maxBasketShare), умноженной на TrimThresh. При
	// превышении эмитируется частичная продажа/покрытие на избыток. 0 — выключено.
	Rebalance  bool
	TrimThresh float64 // множитель целевого веса, после которого начинаем урезать (по умолч. 1.5)
}

// PendingOrder — заявка, предложенная движком (в ручном режиме — на
// подтверждение) либо уже выставленная на брокерском счёте. Хранит актуальный
// статус исполнения, чтобы секция «Заявки и автоторговля» отражала реальное
// состояние заявки на бирже.
type PendingOrder struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Ticker  string    `json:"ticker"`
	IsBuy   bool      `json:"isBuy"`
	Short   bool      `json:"short,omitempty"` // открытие шорта (продажа без позиции)
	Shares  int       `json:"shares"`
	Price   float64   `json:"price"`
	Reason  string    `json:"reason"`
	Status  string    `json:"status"` // предложена | в работе | исполнена | отменена | ошибка | частично исполнена
	// Updated — момент последнего изменения статуса (нужен, чтобы исполненные заявки
	// авто-скрывались из списка через минуту после исполнения).
	Updated time.Time `json:"updated"`
	// OrderID — биржевой идентификатор заявки, присвоенный брокерским API
	// (пустой, пока заявка ещё не выставлена на счёт).
	OrderID string `json:"orderId,omitempty"`
	// ErrMsg — расшифрованная ошибка Т-Инвестиций: код, что не так и что делать.
	// Заполняется при статусе «ошибка» и показывается в блоке «Заявки».
	ErrMsg string `json:"errMsg,omitempty"`
}

// Engine — автоторговый движок: получает сигналы стратегии по всему списку,
// сводит с реальными позициями и свободными деньгами брокера и исполняет
// решения (в ручном режиме — после подтверждения в веб-интерфейсе). Движок
// опирается на блоки: риски (стоп/тейк, лимит позиции, дневной стоп), исполнение
// (комиссии/спред) и адаптацию (режим рынка).
type Engine struct {
	cfg EngineConfig
	br  broker.Broker
	jn  *broker.Journal

	rk       *risk.Engine        // блок рисков (может быть nil → default)
	cost     execution.CostModel // модель издержек исполнения
	regimeOn bool                // учитывать режим рынка при размере позиции
	iday     *intraday.Session   // блок внутридневной торговли (nil → выключен)

	mu        sync.Mutex
	manual    bool
	short     bool                 // разрешены ли шорты прямо сейчас (изменяется в веб-интерфейсе)
	lastTrade map[string]time.Time // тикер -> время последней покупки (для cooldown)
	lastBuyAt time.Time            // момент последней заявки на покупку (глобальный лимит 1/с)
	pending   []*PendingOrder      // предложенные/обработанные заявки текущей сессии
	nextOrdID int
	// Защита от «тихой» автопоражения: счётчик подряд идущих ошибок размещения
	// заявок брокером. При превышении MaxOrderErrors новые входы паузируются
	// (самовосстанавливается после успешной заявки).
	errStreak     int
	errHalted     bool
	errHaltReason string

	// Учёт реализованной прибыли/убытка по сделкам (avg-cost) и самообучаемый анализатор.
	trades     *trades.Store         // хранилище закрытых сделок (nil → не вести P/L)
	model      *model.Analyzer       // самообучаемый анализатор (nil → выключен)
	news       *news.Analyzer        // анализатор новостного фона (nil → выключен)
	ledger     map[string]*ledgerPos // средневзвешенные позиции движка для расчёта P/L
	stops      map[string]float64    // тикер → текущий эффективный стоп (ратчет вверх)
	shortStops map[string]float64    // тикер → текущий эффективный стоп шорта (ратчет вниз)
	prevRegime map[string]string     // тикер → режим рынка последнего цикла
	prevInd    map[string][]float64  // тикер → значения 14 индикаторов последнего цикла (для входных признаков сделки)
	prevVol    map[string]float64    // тикер → волатильность последнего цикла (для метки сделки на входе)
	prevScore  map[string]float64    // тикер → балл композита последнего цикла (для метки сигнала на входе)
	deposit    float64               // базовый депозит для кривой equity

	sigTr   *SignalTracker     // forward-метрики качества сигналов (nil → выключен)
	scaled  map[string]bool    // тикер → уже брали «первую фиксацию» каскадного тейка (текущая жизнь позиции)
	winPeak map[string]float64 // тикер → пик цены после взятия «на контроль» (>0 = позиция ведётся)

	ad       *adaptive          // адаптивная обратная связь (рефлексия), nil → выключена
	onClosed func(trades.Trade) // колбэк при закрытии сделки (SSE/метрики), nil → нет

	statePath string // файл персистентности состояния движка ("", если выключено)
}

// NewEngine создаёт движок. Стартовый режим исполнения берётся из cfg.Manual.
// rk — рисковый движок (nil → конфиг по умолчанию), cost — модель издержек.
func NewEngine(cfg EngineConfig, br broker.Broker, jn *broker.Journal, rk *risk.Engine, cost execution.CostModel, regimeOn bool) *Engine {
	if rk == nil {
		rk = risk.New(risk.DefaultConfig())
	}
	return &Engine{cfg: cfg, br: br, jn: jn, manual: cfg.Manual, short: cfg.Short,
		rk: rk, cost: cost, regimeOn: regimeOn,
		lastTrade:  map[string]time.Time{},
		ledger:     map[string]*ledgerPos{},
		stops:      map[string]float64{},
		shortStops: map[string]float64{}, // тикер → текущий эффективный стоп шорта (ратчет вниз)
		prevRegime: map[string]string{},
		prevInd:    map[string][]float64{},
		prevVol:    map[string]float64{},
		prevScore:  map[string]float64{},
		scaled:     map[string]bool{},
		winPeak:    map[string]float64{},
	}
}

// SetSignalTracker подключает накопитель forward-метрик сигналов (nil — выключен)
// и переносит в него параметры точности/горизонта из конфигурации движка.
func (e *Engine) SetSignalTracker(t *SignalTracker) {
	e.sigTr = t
	if t == nil {
		return
	}
	if e.cfg.SignalTPPct > 0 {
		t.TPPct = e.cfg.SignalTPPct
	}
	if e.cfg.SignalSLPct > 0 {
		t.SLPct = e.cfg.SignalSLPct
	}
	if e.cfg.SignalHorizon > 0 {
		t.Horizon = e.cfg.SignalHorizon
	}
}

// SignalTracker возвращает накопитель forward-метрик (nil — выключен).
func (e *Engine) SignalTracker() *SignalTracker { return e.sigTr }

// recordEntrySignal фиксирует открытый вход как «сигнал» для forward-метрик.
// Вызывается из applyFill, где уже захвачен e.mu (prevScore читается под ним же).
func (e *Engine) recordEntrySignal(ticker, dir string, price float64, t time.Time) {
	if e.sigTr == nil || price <= 0 {
		return
	}
	e.sigTr.Open(dir, ticker, price, e.prevScore[ticker], t)
}

// SetTrades подключает хранилище закрытых сделок (nil — не вести P/L).
func (e *Engine) SetTrades(s *trades.Store) { e.trades = s }

// SetAdaptive подключает контур адаптивной обратной связи (nil — выключен) и
// инициализирует его статистику из уже закрытых сделок хранилища.
func (e *Engine) SetAdaptive(a *adaptive) {
	e.ad = a
	if a != nil {
		a.loadFromStore(e.trades, 300)
	}
}

// SetOnClosed задаёт колбэк, вызываемый при каждой закрытой сделке (после записи
// в хранилище и обучения модели). Используется дашбордом для SSE-потока и метрик.
func (e *Engine) SetOnClosed(fn func(trades.Trade)) { e.onClosed = fn }

// SetStatePath включает персистентность состояния движка: состояние сохраняется
// в конец каждого цикла и восстанавливается при RestoreState. Пустой путь — выключено.
func (e *Engine) SetStatePath(path string) { e.statePath = path }

// RestoreState восстанавливает сохранённое при прошлом запуске состояние движка:
// открытые позиции (для realised P/L), скользящие стопы, статус каскадного тейка,
// cooldown и статистику адаптации. Вызывается до начала торговли.
func (e *Engine) RestoreState() {
	if e.statePath == "" {
		return
	}
	st, err := LoadEngineState(e.statePath)
	if err != nil {
		log.Printf("[engine] восстановление состояния: %v", err)
		return
	}
	if st == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for t, j := range st.Ledger {
		lp := &ledgerPos{
			qty: j.Qty, opened: j.Opened, avg: j.Avg, entryTime: j.EntryTime,
			realized: j.Realized,
			entryInd: j.EntryInd, entryVol: j.EntryVol,
			entryRegime: j.EntryRegime, entryNews: j.EntryNews,
		}
		// Скользящие стопы восстанавливаем только по тикерам с открытой позицией,
		// чтобы не «оживлять» стопы закрытых позиций.
		if lp.qty != 0 {
			if v, ok := st.Stops[t]; ok && v > 0 {
				e.stops[t] = v
			}
			if v, ok := st.ShortStops[t]; ok && v > 0 {
				e.shortStops[t] = v
			}
		}
		e.ledger[t] = lp
	}
	e.scaled = map[string]bool{}
	for _, t := range st.Scaled {
		e.scaled[t] = true
	}
	// Контроль прибыли: восстанавливаем только по пикам с открытой позицией — как scaled.
	e.winPeak = map[string]float64{}
	for t, v := range st.WinPeak {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.winPeak[t] = v
		}
	}
	e.lastTrade = map[string]time.Time{}
	for t, tm := range st.LastTrade {
		e.lastTrade[t] = tm
	}
	if e.ad != nil && st.Adaptive != nil {
		e.ad.restore(*st.Adaptive)
	}
	debugf("[персистентность] состояние движка восстановлено: позиций %d, стопов %d, защищено от потери после рестарта", len(st.Ledger), len(st.Stops))
}

// saveState сохраняет текущее внутреннее состояние движка на диск (no-op, если
// персистентность выключена). Мутекс не захватывается — вызывается вне e.mu.
func (e *Engine) saveState() {
	if e.statePath == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	st := engineStateJSON{
		Ledger:     make(map[string]ledgerPosJSON, len(e.ledger)),
		Stops:      copyFMap(e.stops),
		ShortStops: copyFMap(e.shortStops),
		Scaled:     make([]string, 0, len(e.scaled)),
		WinPeak:    copyFMap(e.winPeak),
		LastTrade:  make(map[string]time.Time, len(e.lastTrade)),
	}
	for t := range e.scaled {
		st.Scaled = append(st.Scaled, t)
	}
	for t, tm := range e.lastTrade {
		st.LastTrade[t] = tm
	}
	for t, lp := range e.ledger {
		st.Ledger[t] = ledgerPosJSON{
			Qty: lp.qty, Opened: lp.opened, Avg: lp.avg, EntryTime: lp.entryTime,
			Realized: lp.realized,
			EntryInd: lp.entryInd, EntryVol: lp.entryVol,
			EntryRegime: lp.entryRegime, EntryNews: lp.entryNews,
		}
	}
	if e.ad != nil {
		a := e.ad.stateJSON()
		st.Adaptive = &a
	}
	if err := SaveEngineState(e.statePath, st); err != nil {
		log.Printf("[engine] сохранение состояния: %v", err)
	} else if debugEnabled && len(e.ledger) > 0 {
		debugf("[персистентность] состояние движка сохранено (%d позиций), переживёт рестарт", len(e.ledger))
	}
}

// copyFMap — копия карты float64-значений (для безопасного сохранения).
func copyFMap(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// SetModel подключает самообучаемый анализатор (nil — выключен).
func (e *Engine) SetModel(m *model.Analyzer) { e.model = m }

// SetDepositBase задаёт базовый депозит (для кривой equity на странице «Аналитика»).
func (e *Engine) SetDepositBase(d float64) { e.deposit = d }

// Model возвращает самообучаемый анализатор (nil — выключен).
func (e *Engine) Model() *model.Analyzer { return e.model }

// SetNewsAnalyzer подключает анализатор новостного фона (nil — выключен).
func (e *Engine) SetNewsAnalyzer(n *news.Analyzer) { e.news = n }

// NewsAnalyzer возвращает анализатор новостного фона (nil — выключен).
func (e *Engine) NewsAnalyzer() *news.Analyzer { return e.news }

// ledgerPos — средневзвешенная позиция движка для расчёта реализованного P/L.
type ledgerPos struct {
	qty       int
	opened    int // сколько штук куплено за время жизни позиции (для размера сделки)
	avg       float64
	entryTime time.Time
	realized  float64 // накопленный реализованный P/L открытой позиции
	// Индикаторы на момент открытия позиции — заносятся в сделку при закрытии, чтобы
	// модель видела те же признаки, что при формировании рекомендации.
	entryInd    []float64 // значения всех 14 индикаторов-компонентов на входе
	entryVol    float64
	entryRegime string
	entryNews   []float64 // новостной фон на входе (4 признака), для сети новостей
}

// applyFill обновляет средневзвешенную позицию при фактическом исполнении заявки
// (покупка или продажа). Позиция знаковая: qty<0 — шорт. Покупка при шорте покрывает
// его (прибыль при падении цены), продажа без позиции открывает шорт. При полном
// закрытии позиции формирует сделку (реализованный P/L по средней цене входа), а
// также передаёт её самообучаемому анализатору.
func (e *Engine) applyFill(ticker string, isBuy bool, shares int, price, commission float64, reason string, t time.Time) {
	if price <= 0 || shares <= 0 {
		return
	}
	e.mu.Lock()
	lp := e.ledger[ticker]
	if lp == nil {
		lp = &ledgerPos{}
		e.ledger[ticker] = lp
	}
	var closed *trades.Trade
	if isBuy {
		switch {
		case lp.qty < 0:
			// Покупка при шорте = ПОКРЫТИЕ. Прибыль — при падении цены: (entry - exit).
			cover := shares
			if cover > -lp.qty {
				cover = -lp.qty
			}
			lp.realized += (lp.avg-price)*float64(cover) - commission
			remain := shares - cover
			newQ := lp.qty + cover
			switch {
			case newQ == 0 && remain > 0:
				// Полностью покрыли шорт и докупили сверх → закрываем шорт-сделку и
				// открываем новую длинную позицию на излишек.
				closed = makeClosedTrade(ticker, lp, price, true, reason, t)
				lp.resetPos()
				lp.setEntry(e, ticker, t)
				lp.avg, lp.qty, lp.opened = price, remain, remain
				e.recordEntrySignal("long", ticker, price, t)
			case newQ == 0:
				closed = makeClosedTrade(ticker, lp, price, true, reason, t)
				lp.resetPos()
				delete(e.stops, ticker)
				delete(e.shortStops, ticker)
				delete(e.scaled, ticker)  // позиция закрыта — каскадный тейк начинается заново
				delete(e.winPeak, ticker) // и контроль прибыли сбрасывается
			default:
				lp.qty = newQ // частичное покрытие: средняя открытия шорта не меняется
			}
		case lp.qty == 0:
			// Открываем длинную позицию: фиксируем индикаторы входа для самообучаемой модели.
			lp.setEntry(e, ticker, t)
			lp.avg, lp.qty, lp.opened = price, shares, shares
			e.recordEntrySignal("long", ticker, price, t)
		default:
			// Усреднение длинной позиции вверх.
			newQty := lp.qty + shares
			lp.avg = (lp.avg*float64(lp.qty) + price*float64(shares)) / float64(newQty)
			lp.qty = newQty
			lp.opened += shares
		}
	} else {
		// Продажа.
		if lp.qty <= 0 {
			openedShort := lp.qty == 0 // из отсутствия позиции — это новый шорт-вход
			// Продажа при отсутствии/шорте = ОТКРЫТИЕ или НАРАЩИВАНИЕ шорта.
			// Если была длинная позиция, а продали сверх — остаток становится шортом.
			if lp.qty > 0 {
				lp.realized += (price - lp.avg) * float64(lp.qty)
				lp.qty = 0
			}
			newQ := lp.qty - shares
			if -newQ > 0 {
				cur := -lp.qty
				lp.avg = (lp.avg*float64(cur) + price*float64(shares)) / float64(-newQ)
			}
			lp.qty = newQ
			lp.opened += shares
			if openedShort {
				e.recordEntrySignal("short", ticker, price, t)
			}
			if lp.entryTime.IsZero() {
				lp.setEntry(e, ticker, t)
			}
		} else {
			if shares > lp.qty {
				shares = lp.qty // не продаём больше, чем числится в леджере
			}
			lp.realized += (price-lp.avg)*float64(shares) - commission
			lp.qty -= shares
			if lp.qty <= 0 {
				closed = makeClosedTrade(ticker, lp, price, false, reason, t)
				lp.resetPos()
				delete(e.stops, ticker) // позиция закрыта — её скользящий стоп больше не нужен
				delete(e.scaled, ticker)
				delete(e.winPeak, ticker)
			}
		}
	}
	e.mu.Unlock()

	if closed != nil {
		if e.trades != nil {
			if err := e.trades.Add(*closed); err != nil {
				log.Printf("[engine] сохранение сделки %s: %v", closed.Ticker, err)
			}
		}
		if e.model != nil {
			e.model.Learn(*closed, e.modelFeatures(*closed))
		}
		if e.news != nil {
			// Самообучение новостного анализатора: сеть учится, был ли исход сделки
			// прибыльным при данном новостном фоне бумаги.
			e.news.Learn(*closed, e.newsFeatures(*closed))
		}
		// Адаптивная обратная связь (рефлексия): учесть исход в серии убытков и
		// статистике по тикеру, чтобы гасить серии потерь и блокировать убыточные бумаги.
		if e.ad != nil {
			e.ad.account(*closed)
			if debugEnabled {
				as := e.ad.status()
				state := "серия убытков не активна"
				if as.LossStreak >= as.LossStreakMax {
					state = fmt.Sprintf("серия убытков %d (порог %d) — размер входа ×%.0f%%", as.LossStreak, as.LossStreakMax, as.Scale*100)
				}
				if e.ad.blocked(closed.Ticker) {
					state += fmt.Sprintf("; %s заблокирован как убыточный", closed.Ticker)
				}
				debugf("[адаптация] учтена сделка %s: P/L %.2f → %s", closed.Ticker, closed.PnL, state)
			}
		}
		if e.onClosed != nil {
			e.onClosed(*closed)
		}
		dir := "продажа"
		if closed.IsShort {
			dir = "покрытие"
		}
		log.Printf("[engine] закрыта сделка %s: %s %d шт, P/L %.2f (%.2f%%)",
			closed.Ticker, dir, closed.Qty, closed.PnL, closed.PnLPct)
	}
}

// ledgerPos.setEntry фиксирует признаки рынка на момент открытия позиции — для
// самообучаемой модели (индикаторы, волатильность, режим, новостной фон входа).
func (lp *ledgerPos) setEntry(e *Engine, ticker string, t time.Time) {
	lp.entryTime = t
	lp.entryInd = append([]float64(nil), e.prevInd[ticker]...)
	lp.entryVol = e.prevVol[ticker]
	lp.entryRegime = e.prevRegime[ticker]
	lp.entryNews = e.newsEntryVec(ticker)
}

// makeClosedTrade собирает запись закрытой сделки по состоянию леджера lp (вызывается
// под e.mu). isShort — сделка была открыта как шорт. Прибыль шорта — при падении цены.
func makeClosedTrade(ticker string, lp *ledgerPos, exitPrice float64, isShort bool, reason string, t time.Time) *trades.Trade {
	pnlPct := 0.0
	if lp.avg > 0 && exitPrice > 0 {
		if isShort {
			pnlPct = (lp.avg/exitPrice - 1) * 100
		} else {
			pnlPct = (exitPrice/lp.avg - 1) * 100
		}
	}
	return &trades.Trade{
		ID:         fmt.Sprintf("%s-%d", ticker, time.Now().UnixNano()),
		Ticker:     ticker,
		Qty:        lp.opened,
		EntryPrice: lp.avg,
		ExitPrice:  exitPrice,
		EntryTime:  lp.entryTime.Format(time.RFC3339),
		ExitTime:   t.Format(time.RFC3339),
		PnL:        lp.realized,
		PnLPct:     pnlPct,
		Commission: 0,
		Reason:     reason,
		Regime:     lp.entryRegime,
		Score:      meanOf(lp.entryInd), // композит = среднее индикаторов входа
		Vol:        lp.entryVol,
		Ind:        lp.entryInd,
		NewsInd:    lp.entryNews,
		Win:        lp.realized >= 0,
		IsShort:    isShort,
	}
}

// ledgerPos.resetPos обнуляет состояние позиции после полного закрытия.
func (lp *ledgerPos) resetPos() {
	lp.qty, lp.opened, lp.avg, lp.realized, lp.entryTime = 0, 0, 0, 0, time.Time{}
	lp.entryInd, lp.entryVol, lp.entryRegime, lp.entryNews = nil, 0, "", nil
}

// modelFeatures — признаковая карточка сделки для самообучаемого анализатора.
// Признаки берутся из индикаторов, зафиксированных на момент ВХОДА в позицию:
// значения ВСЕХ 14 индикаторов (Ind), режим, волатильность и день входа (Weekday),
// чтобы обучение совпало с моментом рекомендации. Vol масштабируется в vec().
func (e *Engine) modelFeatures(tr trades.Trade) model.Features {
	f := model.Features{Ticker: tr.Ticker, Regime: tr.Regime, Ind: tr.Ind, Vol: tr.Vol, IsShort: tr.IsShort}
	if entry, err := time.Parse(time.RFC3339, tr.EntryTime); err == nil {
		f.Weekday = entry.Weekday()
	}
	return f
}

// meanOf возвращает среднее арифметическое вектора (0 для пустого).
func meanOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

// newsFeatures — признаковая карточка новостного фона сделки для самообучения сети
// анализатора новостного фона. Для сделок, где фоновый вектор зафиксирован на ВХОДЕ
// в позицию (NewsInd), используется именно он — момент рекомендации; для старых
// сделок без фиксации — текущий фон бумаги.
func (e *Engine) newsFeatures(tr trades.Trade) news.NewsFeatures {
	if e.news == nil {
		return news.NewsFeatures{}
	}
	if len(tr.NewsInd) == 4 {
		return news.FeaturesFromInd(tr.NewsInd)
	}
	return e.news.Features(tr.Ticker)
}

// newsEntryVec — плоский вектор новостного фона (4 признака) на текущий момент, для
// фиксации в открываемой позиции. nil, если анализатор новостей выключен.
func (e *Engine) newsEntryVec(ticker string) []float64 {
	if e.news == nil || !e.news.Enabled() {
		return nil
	}
	return e.news.FeaturesInd(e.news.Features(ticker))
}

// regimeFor возвращает режим рынка тикера последнего цикла (без блокировок — вызов
// под e.mu).
func (e *Engine) regimeFor(ticker string) string { return e.prevRegime[ticker] }

// reconcile сверяет средневзвешенные позиции движка с фактическими позициями
// брокера: для открытых позиций принимает брокерские qty/avg как источник истины,
// отсутствующие у брокера позиции убирает из леджера. Защищает от дрейфа (частичные
// исполнения, ручные сделки в UI), не пересчитывая P/L уже закрытых сделок.
func (e *Engine) reconcile(ps []broker.Position) {
	e.mu.Lock()
	defer e.mu.Unlock()
	brokerQty := map[string]int{}
	for _, p := range ps {
		brokerQty[p.Ticker] = p.Qty
		if lp := e.ledger[p.Ticker]; lp != nil && lp.qty != p.Qty {
			if p.Qty == 0 {
				delete(e.ledger, p.Ticker)
				delete(e.scaled, p.Ticker) // позиция закрыта/продана — сброс каскадного тейка
				delete(e.winPeak, p.Ticker)
				continue
			}
			lp.qty = p.Qty
			// opened — размер (положительный) позиции для записи сделки.
			opened := p.Qty
			if opened < 0 {
				opened = -opened
			}
			lp.opened = opened
			lp.avg = p.AvgPrice
			if lp.entryTime.IsZero() {
				lp.entryTime = time.Now()
			}
		}
	}
	// Убираем из леджера только позиции, которых вовсе нет у брокера (qty==0).
	// Короткая (отрицательная) валидна — её держим.
	for ticker, lp := range e.ledger {
		if lp.qty == 0 || brokerQty[ticker] == 0 {
			delete(e.ledger, ticker)
			delete(e.scaled, ticker)
			delete(e.winPeak, ticker)
		}
	}
}

// RiskState возвращает копию текущего состояния рискового движка.
func (e *Engine) RiskState() risk.State { return e.rk.State() }

// RiskConfig возвращает копию конфигурации рискового движка.
func (e *Engine) RiskConfig() risk.Config { return e.rk.Config() }

// SetIntraday подключает блок внутридневной торговли (nil — выключить).
func (e *Engine) SetIntraday(s *intraday.Session) { e.iday = s }

// Intraday возвращает подключённый блок внутридневной торговли (nil — выключен).
func (e *Engine) Intraday() *intraday.Session { return e.iday }

// decide — чистая функция принятия решения. По котировкам (quotes, уже после
// baseQuote: Price/Score/Signal/StopLoss/TakeProfit), текущим позициям pos и
// свободным деньгам free возвращает список действий. lastTrade/lot используется
// для cooldown и лотности.
// avgp — средняя цена входа по тикеру (для защиты выхода по развороту сигнала
// только в прибыли), scaled — состояние каскадного тейка (мутируется), hurdle —
// порог «прибыли после издержек» (как в eodExit). winPeak — состояние «контроля
// прибыли» (тикер → пик цены, мутируется); вызывает движок передаёт его копией.
func decide(cfg EngineConfig, quotes []Quote, pos map[string]int, free float64,
	lot func(string) int, lastTrade map[string]time.Time, now time.Time,
	avgp map[string]float64, scaled map[string]bool, hurdle float64, winPeak map[string]float64) []Action {

	var acts []Action
	wp := winPeak
	if wp == nil { // на запись нужна не-nil карта (обычные вызовы движка передают её)
		wp = map[string]float64{}
	}

	// Число одновременных позиций по направлениям — для топ-N лимита (Trade Ideas).
	longCount, shortCount := 0, 0
	for _, h := range pos {
		if h > 0 {
			longCount++
		} else if h < 0 {
			shortCount++
		}
	}

	// Ребаланс-тримм (Composer): если доля позиции в депозите превышает целевой вес
	// (maxBasketShare × TrimThresh), частично выходим на избыток. Тример — первый
	// проход; такие бумаги в этом цикле больше не трогаем.
	rebalanced := map[string]bool{}
	if cfg.Rebalance && cfg.TrimThresh > 0 {
		dep := free
		for _, q := range quotes {
			if h := pos[q.Ticker]; h != 0 && q.Price > 0 && q.Error == "" {
				absH := h
				if absH < 0 {
					absH = -absH
				}
				dep += float64(absH) * q.Price
			}
		}
		if dep <= 0 {
			dep = free
		}
		target := dep * maxBasketShare * cfg.TrimThresh
		for i := range quotes {
			q := &quotes[i]
			h := pos[q.Ticker]
			if h == 0 || q.Price <= 0 || q.Error != "" {
				continue
			}
			absH := h
			if absH < 0 {
				absH = -absH
			}
			val := float64(absH) * q.Price
			if val <= target {
				continue
			}
			extra := int((val-target)/q.Price/float64(lot(q.Ticker))) * lot(q.Ticker)
			if extra <= 0 {
				continue
			}
			if h > 0 {
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: extra,
					Price: q.SellLimit, Reason: "ребаланс (перевес позиции)"})
			} else {
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: extra,
					Price: q.BuyLimit, Reason: "ребаланс (перевес шорта)"})
			}
			rebalanced[q.Ticker] = true
		}
	}

	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		held := pos[q.Ticker]
		l := lot(q.Ticker)
		if l < 1 {
			l = 1
		}
		if rebalanced[q.Ticker] {
			continue
		}

		// Движок получает котировки от fetchAllQuotes (baseQuote), где заполняется только
		// Raw (сырой сигнал стратегии); Signal выставляется в finalize только для веб-панели.
		// Для решения движка нужен сырой сигнал: если Signal пуст — берём Raw, иначе
		// автоторговля никогда не увидит рекомендацию «ПОКУПАТЬ» (ту же, что зелёная на карте).
		sig := q.Signal
		if sig == "" {
			sig = q.Raw
		}

		// Защитный стоп: падение ниже StopLoss → немедленная продажа всего.
		if held > 0 && q.StopLoss > 0 && q.Price <= q.StopLoss {
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: 0, Reason: fmt.Sprintf("стоп-лосс (цена %.2f ≤ %.2f)", q.Price, q.StopLoss)})
			continue
		}

		// «Контроль прибыли» (управление победителем): позиция уже взята на контроль
		// после тейка — ведём её по скользящему пику. Пока бумага растёт (или откат не
		// превысил допустимые колебания) держим, даже если пришёл сигнал продажи — не
		// делаем поспешной рекомендации; фиксируем прибыль, когда рост завершился.
		if cfg.TakeProfit && cfg.ManageWinners && held > 0 && wp[q.Ticker] > 0 {
			if q.Price > wp[q.Ticker] {
				wp[q.Ticker] = q.Price // рост продолжается — поднимаем пик
			}
			trail := cfg.ManageWinPct
			if trail <= 0 { // допустимые колебания по умолчанию = 2×волатильности
				trail = 2 * (q.Volatility / 100)
				if trail < 0.005 {
					trail = 0.005
				}
			}
			if q.Price >= wp[q.Ticker]*(1-trail) {
				continue // держим: рост продолжается или колебания в допустимых пределах
			}
			// Рост завершён: откат от пика превысил допустимые колебания — фиксируем прибыль.
			peak := wp[q.Ticker]
			delete(wp, q.Ticker) // контроль закончен — позиция закрывается
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: q.SellLimit, Reason: fmt.Sprintf("контроль прибыли: рост завершён (откат от пика %.2f, колебания %.1f%%)", peak, trail*100)})
			continue
		}

		// Тейк-профит (по желанию): каскадная фиксация — при первом тейке продаём
		// ScaleFirst-долю позиции (выход частями), остаток оставляем «ехать» по
		// скользящему стопу/развороту сигнала (StockHero Trailing Take Profit).
		if held > 0 && cfg.TakeProfit && q.TakeProfit > 0 && q.Price >= q.TakeProfit {
			// При «контроле прибыли» цель — не повод резать позицию: берём её на контроль
			// по скользящему пику (при ScaleOut фиксируем первую долю, остаток едет).
			if cfg.ManageWinners {
				if cfg.ScaleOut && !scaled[q.Ticker] {
					sell := int(float64(held)*cfg.ScaleFirst/float64(l)) * l
					if sell >= l {
						scaled[q.Ticker] = true
						wp[q.Ticker] = q.Price // остаток — на контроль
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: sell,
							Price: 0, Reason: fmt.Sprintf("тейк-профит (фиксация %.0f%%, остаток на контроле)", cfg.ScaleFirst*100)})
						continue
					}
				}
				wp[q.Ticker] = q.Price // берём позицию на контроль (весь объём) и держим
				continue
			}
			if cfg.ScaleOut && !scaled[q.Ticker] {
				sell := int(float64(held)*cfg.ScaleFirst/float64(l)) * l
				if sell >= l {
					scaled[q.Ticker] = true
					acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: sell,
						Price: 0, Reason: fmt.Sprintf("тейк-профит (фиксация %.0f%% позиции)", cfg.ScaleFirst*100)})
					continue
				}
			}
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: 0, Reason: fmt.Sprintf("тейк-профит (цена %.2f ≥ %.2f)", q.Price, q.TakeProfit)})
			continue
		}

		// Сигнал продажи — только по бумагам в наличии.
		if held > 0 && sig == strategy.Sell {
			// Защита прибыли (StockHero «Minimum Profit»): по разворотному сигналу выходим
			// только если позиция уже в прибыли после издержек; убыточной даём дожить до
			// стопа/трейлинга, а не режем раньше времени.
			if cfg.GuardExitProfit && avgp[q.Ticker] > 0 && q.Price <= avgp[q.Ticker]*hurdle {
				continue
			}
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: q.SellLimit, Reason: "сигнал продажи"})
			continue
		}

		// ЗАЩИТА ШОРТА (короткая позиция, held<0): стоп — при росте цены, тейк — при
		// падении; стоп/тейк шорта инвертированы относительно лонга.
		if held < 0 && cfg.Short {
			if q.ShortStop > 0 && q.Price >= q.ShortStop {
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: -held,
					Price: 0, Reason: fmt.Sprintf("стоп-лосс шорта (цена %.2f ≥ %.2f)", q.Price, q.ShortStop)})
				continue
			}
			// «Контроль прибыли» шорта: позиция на контроле — ведём по минимуму («дну»).
			// Пока падение продолжается (или отскок не превысил допустимые колебания)
			// держим, даже при сигнале покупки; покрываем, когда падение завершилось.
			if cfg.TakeProfit && cfg.ManageWinners && held < 0 && wp[q.Ticker] > 0 {
				if q.Price < wp[q.Ticker] {
					wp[q.Ticker] = q.Price // падение продолжается — опускаем «дно»
				}
				trail := cfg.ManageWinPct
				if trail <= 0 { // допустимые колебания по умолчанию = 2×волатильности
					trail = 2 * (q.Volatility / 100)
					if trail < 0.005 {
						trail = 0.005
					}
				}
				if q.Price <= wp[q.Ticker]*(1+trail) {
					continue // держим: падение или отскок в допустимых пределах
				}
				// Падение завершилось: отскок от дна превысил допустимые колебания — покрываем.
				trough := wp[q.Ticker]
				delete(wp, q.Ticker)
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: -held,
					Price: q.BuyLimit, Reason: fmt.Sprintf("контроль прибыли шорта: падение завершено (отскок от дна %.2f, колебания %.1f%%)", trough, trail*100)})
				continue
			}
			if cfg.TakeProfit && q.ShortCover > 0 && q.Price <= q.ShortCover {
				// При «контроле прибыли» цель шорта — не повод закрывать: берём на контроль
				// по «дну» (при ScaleOut фиксируем первую долю, остаток едет).
				if cfg.ManageWinners {
					if cfg.ScaleOut && !scaled[q.Ticker] {
						cover := int(float64(-held)*cfg.ScaleFirst/float64(l)) * l
						if cover >= l {
							scaled[q.Ticker] = true
							wp[q.Ticker] = q.Price // остаток — на контроль
							acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: cover,
								Price: 0, Reason: "тейк-профит шорта (частичное покрытие, остаток на контроле)"})
							continue
						}
					}
					wp[q.Ticker] = q.Price // берём шорт на контроль (весь объём) и держим
					continue
				}
				// Каскадная фиксация шорта: первая часть покрывается раньше, остаток едет дальше.
				if cfg.ScaleOut && !scaled[q.Ticker] {
					cover := int(float64(-held)*cfg.ScaleFirst/float64(l)) * l
					if cover >= l {
						scaled[q.Ticker] = true
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: cover,
							Price: 0, Reason: "тейк-профит шорта (частичное покрытие)"})
						continue
					}
				}
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: -held,
					Price: 0, Reason: fmt.Sprintf("тейк-профит шорта (цена %.2f ≤ %.2f)", q.Price, q.ShortCover)})
				continue
			}
			// Сигнал покупки при шорте = закрытие шорта (выкупаем заёмные бумаги).
			if sig == strategy.Buy {
				// Защита прибыли шорта: закрывать по разворотному сигналу только в прибыли
				// (падение цены ниже входа с учётом издержек); иначе ждём стоп шорта.
				if cfg.GuardExitProfit && avgp[q.Ticker] > 0 && q.Price >= avgp[q.Ticker]/hurdle {
					continue
				}
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: -held,
					Price: q.BuyLimit, Reason: "закрытие шорта по сигналу покупки"})
				continue
			}
		}

		// Сигнал покупки — только по бумагам не в портфеле и с учётом cooldown.
		if held == 0 && sig == strategy.Buy && q.Score > 0 {
			// Порог силы сигнала: слабые входы не открываем (экономим комиссии и
			// отсекаем мелкие стопы — см. MinEntryScore).
			if cfg.MinEntryScore > 0 && q.Score < cfg.MinEntryScore {
				debugf("[min-score] лонг %s отклонён: score=%.2f < порога %.2f", q.Ticker, q.Score, cfg.MinEntryScore)
				continue
			}
			// Адаптивная обратная связь: не входим в устойчиво убыточные бумаги.
			if cfg.BlockedTickers[q.Ticker] {
				debugf("[адаптация] вход %s отклонён: тикер заблокирован как устойчиво убыточный", q.Ticker)
				continue
			}
			// Трендовый фильтр новых входов: не покупаем, пока цена ниже долгой SMA
			// (избегаем «падения ножей»), если он включён.
			if cfg.TrendBars > 0 && !q.TrendOK {
				debugf("[фильтр-тренд] вход %s отклонён: цена ниже SMA(%d) — «падающий нож»", q.Ticker, cfg.TrendBars)
				continue
			}
			// Старший таймфрейм (MTF): новый лонг только при восходящем дневном тренде.
			if cfg.HTFBars > 0 && !q.HTFOK {
				debugf("[HTF-фильтр] вход %s отклонён: старший таймфрейм не восходящий", q.Ticker)
				continue
			}
			// RVOL (Scanz/TrendSpider): вход только при повышенном относительном объёме.
			if cfg.RVOLMin > 0 && q.RVOL < cfg.RVOLMin {
				debugf("[RVOL] вход %s отклонён: RVOL=%.2f ниже порога %.2f", q.Ticker, q.RVOL, cfg.RVOLMin)
				continue
			}
			// Страж «падающего ножа»: не входим в лонг на свежем резком падении.
			if cfg.KnifePct > 0 && q.DropPct <= -cfg.KnifePct {
				debugf("[фильтр-нож] лонг %s отклонён: имнульс %.1f%% за 10 свечей — падающий нож", q.Ticker, q.DropPct)
				continue
			}
			// Топ-N ротация (Trade Ideas): не открываем новый лонг при достигнутом лимите.
			if cfg.MaxPositions > 0 && longCount >= cfg.MaxPositions {
				debugf("[топ-N] вход %s отклонён: уже открыто %d длинных позиций (лимит %d)", q.Ticker, longCount, cfg.MaxPositions)
				continue
			}
			if lt, ok := lastTrade[q.Ticker]; ok && cfg.Cooldown > 0 && now.Sub(lt) < cfg.Cooldown {
				debugf("[cooldown] вход %s отклонён: с прошлой покупки прошло %v < %v", q.Ticker, now.Sub(lt), cfg.Cooldown)
				continue // ещё не прошёл интервал между покупками
			}
			// Лимит капитала на одну бумагу + ограничение свободными деньгами.
			budget := free * cfg.MaxShare
			if budget <= 0 || free <= 0 {
				debugf("[лимит] вход %s отклонён: свободный капитал = %.2f", q.Ticker, free)
				continue
			}
			if budget > free {
				budget = free
			}
			shares := int(budget/q.Price/float64(l)) * l
			if shares <= 0 {
				debugf("[лимит] покупка %s: бюджета недостаточно (free=%.2f, price=%.2f, lot=%d) — пропуск", q.Ticker, free, q.Price, l)
				continue
			}
			debugf("[рекомендация] ПОКУПАТЬ %s: score=%.2f, цена=%.2f, лот=%d, бюджет=%.2f → %d шт", q.Ticker, q.Score, q.Price, l, budget, shares)
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: shares,
				Price: q.BuyLimit, Reason: "сигнал покупки"})
			continue
		}

		// ОТКРЫТИЕ ШОРТА: по сильной рекомендации «продавать» без бумаги в портфеле
		// (при включённой марже) открываем короткую позицию. Только до входа (held==0),
		// по отрицательному баллу и нисходящему тренду. Точный размер пересчитает
		// applyRiskToShort в Cycle с учётом маржевых лимитов.
		if held == 0 && cfg.Short && sig == strategy.Sell && q.Score < 0 {
			// Порог силы сигнала для шорта: балл отрицательный — сила = |Score|.
			if cfg.MinEntryScore > 0 && -q.Score < cfg.MinEntryScore {
				debugf("[min-score] шорт %s отклонён: score=%.2f слабее порога %.2f", q.Ticker, q.Score, cfg.MinEntryScore)
				continue
			}
			// Адаптивная обратная связь: не открываем шорт по устойчиво убыточным бумагам.
			if cfg.BlockedTickers[q.Ticker] {
				debugf("[адаптация] шорт %s отклонён: тикер заблокирован как устойчиво убыточный", q.Ticker)
				continue
			}
			if cfg.TrendBars > 0 && !q.TrendDown {
				debugf("[фильтр-тренд] шорт %s отклонён: тренд не нисходящий (цена выше SMA(%d))", q.Ticker, cfg.TrendBars)
				continue // шорт допустим только при нисходящем тренде
			}
			// Старший таймфрейм (MTF): шорт только при нисходящем дневном тренде.
			if cfg.HTFBars > 0 && !q.HTFDown {
				debugf("[HTF-фильтр] шорт %s отклонён: старший таймфрейм не нисходящий", q.Ticker)
				continue
			}
			// RVOL (Scanz/TrendSpider): вход только при повышенном относительном объёме.
			if cfg.RVOLMin > 0 && q.RVOL < cfg.RVOLMin {
				debugf("[RVOL] шорт %s отклонён: RVOL=%.2f ниже порога %.2f", q.Ticker, q.RVOL, cfg.RVOLMin)
				continue
			}
			// Страж шорта: не шортиро на резкий рост («восходящий нож»).
			if cfg.KnifePct > 0 && q.DropPct >= cfg.KnifePct {
				debugf("[фильтр-нож] шорт %s отклонён: имнульс %+.1f%% за 10 свечей — резкий рост", q.Ticker, q.DropPct)
				continue
			}
			// Топ-N ротация (Trade Ideas): не открываем новый шорт при достигнутом лимите.
			if cfg.MaxShorts > 0 && shortCount >= cfg.MaxShorts {
				debugf("[топ-N] шорт %s отклонён: уже открыто %d шортов (лимит %d)", q.Ticker, shortCount, cfg.MaxShorts)
				continue
			}
			if lt, ok := lastTrade[q.Ticker]; ok && cfg.Cooldown > 0 && now.Sub(lt) < cfg.Cooldown {
				debugf("[cooldown] шорт %s отклонён: с прошлой сделки прошло %v < %v", q.Ticker, now.Sub(lt), cfg.Cooldown)
				continue // ещё не прошёл интервал между сделками
			}
			if free <= 0 {
				debugf("[лимит] шорт %s отклонён: свободный капитал = %.2f", q.Ticker, free)
				continue
			}
			lev := cfg.Leverage
			if lev <= 0 {
				lev = 1
			}
			budget := free * lev
			shares := int(budget/q.Price/float64(l)) * l
			if shares <= 0 {
				debugf("[лимит] открытие шорта %s: бюджета недостаточно (free=%.2f, price=%.2f, lot=%d) — пропуск", q.Ticker, free, q.Price, l)
				continue
			}
			debugf("[рекомендация] ШОРТ %s: score=%.2f, цена=%.2f, лот=%d, бюджет=%.2f → %d шт", q.Ticker, q.Score, q.Price, l, budget, shares)
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Short: true, Shares: shares,
				Price: q.SellLimit, Reason: "открытие шорта по сигналу продажи"})
		}
	}
	return acts
}

// Cycle — один цикл движка: получить котировки по всем бумагам, позиции и
// остаток, принять решения и исполнить их.
func (e *Engine) Cycle(ctx context.Context, client *moex.Client, ind interface{},
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64) {

	quotes := fetchAllQuotes(ctx, client, ind, stocks, interval, daysBack, buyBuf, sellBuf, e.cfg.TrendBars, e.cfg.HTFBars)
	posList, err := e.br.Positions()
	if err != nil {
		log.Printf("[engine] позиции: %v", err)
		return
	}
	free, err := e.br.Balance()
	if err != nil {
		log.Printf("[engine] остаток: %v", err)
		return
	}
	pos := make(map[string]int, len(posList))
	priceBy := make(map[string]float64, len(quotes))
	for _, p := range posList {
		pos[p.Ticker] = p.Qty
	}
	for _, q := range quotes {
		if q.Price > 0 {
			priceBy[q.Ticker] = q.Price
		}
	}
	// Сверяем средневзвешенные позиции движка с фактическими позициями брокера
	// (защита от дрейфа при частичных исполнениях и ручных сделках).
	e.reconcile(posList)
	// Запоминаем признаки рынка по бумагам последнего цикла — для сделок, открытых
	// в этом цикле (индикаторы на момент входа идут в запись сделки для самообучения).
	e.mu.Lock()
	for _, q := range quotes {
		e.prevRegime[q.Ticker] = q.Regime
		e.prevInd[q.Ticker] = append([]float64(nil), q.Indicators...)
		e.prevVol[q.Ticker] = q.Volatility
		e.prevScore[q.Ticker] = q.Score
	}
	e.mu.Unlock()

	// Forward-метрики качества сигналов: проверяем открытые входы по текущей цене
	// (достигли целевой прибыли / ушли к стопу / истёк горизонт).
	if e.sigTr != nil {
		e.sigTr.Refresh(priceBy, time.Now())
	}

	// Обновляем статусы ранее выставленных заявок («в работе» → «исполнена»),
	// чтобы секция «Заявки и автоторговля» отражала фактическое исполнение.
	e.refreshWorking(ctx)
	// Заявки, «висящие» в работе дольше 30 минут или оставшиеся к покупке после
	// 18:30 МСК, снимаем через брокера и убираем из списка.
	e.expireWorking(ctx, time.Now())

	now := time.Now()
	// Средства, зарезервированные активными заявками на покупку у брокера
	// («в работе»/«частично исполнена»): их нельзя потратить на новые заявки.
	// При этом они всё ещё на счёте и учитываются в общем капитале для просадки.
	reserved := e.Reserved()
	// Капитал = свободные + стоимость позиций — для учёта дневной просадки.
	holdings := 0.0
	for t, qty := range pos {
		holdings += float64(qty) * priceBy[t]
	}
	e.rk.Update(free+holdings, now)
	canEnter := e.rk.CanEnter(now)
	// Средства, реально доступные для новых заявок: из свободных вычитаем
	// зарезервированные активными заявками на покупку.
	spendable := free - reserved

	e.mu.Lock()
	lastTrade := make(map[string]time.Time, len(e.lastTrade))
	for k, v := range e.lastTrade {
		lastTrade[k] = v
	}
	e.mu.Unlock()

	// Самообучаемый анализатор: добавляет смещение к рекомендациям на основе
	// исторического опыта (положительный опыт → покупки чуть увереннее, негативный →
	// перестраховка). При сильном положительном смещении может усилить «держать» до
	// «покупать»; противоположные сигналы не переворачивает.
	if e.model != nil && e.model.Enabled() {
		for i := range quotes {
			q := &quotes[i]
			if q.Error != "" || q.Price <= 0 {
				continue
			}
			// Для бумаг, где возможен шорт (включён и нет позиции, сырой сигнал —
			// продажа), модель оценивает направление с учётом шорта: у неё отдельные
			// веса на признаке IsShort, чтобы учитывать опыт сделок в обе стороны.
			b := e.model.Bias(model.Features{
				Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility,
				Regime: q.Regime, Weekday: now.Weekday(),
				IsShort: e.ShortEnabled() && q.Raw == strategy.Sell && q.Held == 0,
			})
			q.Score += 0.2 * b
			if q.Score > 1 {
				q.Score = 1
			} else if q.Score < -1 {
				q.Score = -1
			}
			if b > 0.45 && q.Score > 0.2 && q.Raw != strategy.Sell {
				debugf("[модель] %s: положительный опыт усиливает до ПОКУПКИ (bias %+.2f)", q.Ticker, b)
				q.Raw = strategy.Buy // модель усиливает рекомендацию до покупки
			} else if b < -0.45 && q.Raw == strategy.Buy {
				debugf("[модель] %s: негативный опыт придерживает покупку (bias %+.2f)", q.Ticker, b)
				q.Raw = strategy.Hold // негативный опыт — придержать покупку
			} else if e.ShortEnabled() && b < -0.45 && q.Raw != strategy.Sell && q.Held == 0 {
				debugf("[модель] %s: сильный негативный опыт → рекомендация шорта (bias %+.2f)", q.Ticker, b)
				q.Raw = strategy.Sell // сильный негативный опыт — рекомендация шорта
			}
		}
	}

	// Анализатор новостного фона: добавляет к баллу бумаги небольшое смещение по
	// текущим новостям (позитив → чуть увереннее, негатив → перестраховка). Только
	// очень сильный негатив может придержать покупку (Buy→Hold); сигналы в
	// противоположные НЕ переворачиваются.
	if e.news != nil && e.news.Enabled() {
		for i := range quotes {
			q := &quotes[i]
			if q.Error != "" || q.Price <= 0 {
				continue
			}
			b := e.news.Bias(q.Ticker)
			if b == 0 {
				continue
			}
			q.Score += 0.15 * b
			if q.Score > 1 {
				q.Score = 1
			} else if q.Score < -1 {
				q.Score = -1
			}
			if debugEnabled && (b > 0.25 || b < -0.25) {
				debugf("[новости] %s: смещение балла %+.2f (score → %.2f)", q.Ticker, b, q.Score)
			}
			if b < -0.45 && q.Raw == strategy.Buy {
				debugf("[новости] %s: сильный негативный фон придерживает покупку (bias %+.2f)", q.Ticker, b)
				q.Raw = strategy.Hold // сильный негативный новостной фон — придержать покупку
			}
		}
	}

	// Скользящий стоп «не в минус»: стоп движется только вверх за ценой — прибыльные
	// позиции «защёлкивают» прибыль и не скатываются в минус. Нижняя граница MinStopPct
	// страхует от ложных стопов на малой волатильности 1-минутных свечей.
	e.trailStops(quotes, pos)

	// Эффективная конфигурация: runtime-переключатель шортов (e.short) перекрывает
	// стартовый cfg.Short, чтобы тумблер в интерфейсе вступал в силу немедленно.
	effCfg := e.cfg
	effCfg.Short = e.ShortEnabled()
	// Средняя цена входа по позициям — для защиты выхода по разворотному сигналу
	// только в прибыли (StockHero). Источник истины — брокерские позиции.
	avgp := make(map[string]float64, len(posList))
	for _, p := range posList {
		if p.AvgPrice > 0 {
			avgp[p.Ticker] = p.AvgPrice
		}
	}
	// Порог «прибыли после издержек» — тот же, что в eodExit (комиссия+спред+скольжение).
	hurdle := 1 + 2*(e.cost.CommissionPct+e.cost.SpreadPct+e.cost.SlippagePct)
	if hurdle < 1.001 {
		hurdle = 1.001
	}
	// Состояние каскадного тейка и контроля прибыли передаём копией (Cycle и web могут
	// трогать e.scaled/e.winPeak из разных горутин) и записываем результат обратно под мутексом.
	e.mu.Lock()
	scaled := make(map[string]bool, len(e.scaled))
	for k, v := range e.scaled {
		scaled[k] = v
	}
	winPk := make(map[string]float64, len(e.winPeak))
	for k, v := range e.winPeak {
		winPk[k] = v
	}
	e.mu.Unlock()
	// Адаптивная обратная связь: заранее вычисляем тикеры, по которым запрещены
	// новые входы (устойчиво убыточные бумаги), и передаём в decide через cfg.
	blocked := map[string]bool{}
	if e.ad != nil {
		for _, q := range quotes {
			if e.ad.blocked(q.Ticker) {
				blocked[q.Ticker] = true
			}
		}
	}
	effCfg.BlockedTickers = blocked
	acts := decide(effCfg, quotes, pos, spendable, e.br.Lot, lastTrade, now, avgp, scaled, hurdle, winPk)
	e.mu.Lock()
	e.scaled = scaled
	e.winPeak = winPk
	e.mu.Unlock()

	// Внутридневной режим «максимального выхода до закрытия дня»: в зоне фиксации
	// прибыли сметаем рыночной ценой прибыльные позиции (убыточным даём шанс), а с
	// наступлением жёсткого реза закрываем все удерживаемые позиции, кроме разрешённых
	// держать через ночь и тех, что уже закрываются в этом цикле.
	if e.iday != nil && e.iday.ProfitExitZone(now) {
		acts = e.eodExit(now, pos, quotes, acts)
	}

	// Закрыт ли рынок сейчас — вне торговой сессии подавляем шумные построчные
	// «пропуск …: рынок закрыт» (они дублируются для каждой бумаги в каждом цикле).
	marketClosed := !risk.MarketOpen(now)
	for i := range acts {
		a := &acts[i]
		if a.IsBuy || a.Short {
			// Блок рисков: не открываем новые позиции, если робот остановлен,
			// рынок закрыт или сегодня «чёрная» дата. Защитные продажи и стопы
			// не блокируются никогда.
			if !canEnter.Allow {
				// Вне торговой сессии причина — «рынок закрыт»: она дублируется для
				// каждой бумаги в каждом цикле десятками строк, поэтому такие логи
				// подавляем. Остановку робота и «чёрные даты» продолжаем показывать.
				if !marketClosed {
					log.Printf("[engine] пропуск %s %s: %s", a.Ticker, arrow(a.IsBuy), canEnter.Reason)
				}
				continue
			}
			// Пауза входов из-за подряд идущих ошибок размещения заявок брокером
			// («Max not hedged»): новые входы не предлагаются, пока связь/брокер не
			// восстановится (успешная заявка снимает паузу). Защитные выходы не трогаем.
			if e.cfg.MaxOrderErrors > 0 {
				if halted, why := e.ErrHalted(); halted {
					log.Printf("[engine] пропуск %s %s: пауза входов — %s", a.Ticker, arrow(a.IsBuy), why)
					continue
				}
			}
			// Внутридневной режим: новые входы разрешены только в торговые часы и
			// вне зоны запрета перед закрытием.
			if e.iday != nil {
				if ok, why := e.iday.EntryAllowed(now); !ok {
					log.Printf("[engine] пропуск %s %s: %s", a.Ticker, arrow(a.IsBuy), why)
					continue
				}
			}
			if a.IsBuy {
				*a = applyRiskToBuy(e, *a, quotes, spendable, free+holdings)
			} else {
				// Открытие шорта: явлений точный размер по маржевому движку риска.
				*a = applyRiskToShort(e, *a, quotes, spendable, free+holdings)
			}
			if a.Shares <= 0 {
				continue
			}
		}
		debugf("решение по %s: %s %d шт по %.2f (%s)", a.Ticker, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
		if e.isManual() {
			e.propose(*a) // ручной режим: выводим в список на подтверждение — без лимита
		} else {
			// Дедупликация: не создаём повторную заявку по той же бумаге/направлению,
			// если уже есть «в работе». При более выгодной цене старую отменяем и
			// создаём новую; для продажи также добираем недостающее до покрытия
			// позиции количество.
			skip, note := e.dedupeWorking(a, pos[a.Ticker])
			if skip {
				log.Printf("[engine] пропуск %s %s: %s", a.Ticker, arrow(a.IsBuy), note)
				continue
			}
			if note != "" {
				log.Printf("[engine] %s", note)
			}
			// Глобальный лимит частоты покупок в АВТОТОРГОВЛЕ: не более одной заявки
			// на покупку в секунду. Ручные сделки (по кнопкам в веб-интерфейсе) лимит
			// не касается.
			if a.IsBuy && !e.buyAllowed() {
				log.Printf("[engine] пропуск покупки %s: задержка между заявками ещё не истекла (%v)", a.Ticker, minBuyInterval)
				continue
			}
			if err := e.place(ctx, *a, nil); err != nil { // создаём заявку на счёте через API
				log.Printf("[engine] %v", err)
			}
		}
	}
	e.saveState() // персистентность: состояние движка после цикла/обработки заявок
}

// trailStops обновляет скользящий стоп-лосс по удерживаемым позициям: стоп берётся
// из текущей волатильности (не теснее MinStopPct) и никогда не опускается ниже
// прежнего значения — движется только вверх за ценой. Так прибыль «защёлкивается»,
// а ложные стопы на малой 1-минутной волатильности отсекаются нижней границей.
func (e *Engine) trailStops(quotes []Quote, pos map[string]int) {
	if !e.cfg.Trailing {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		held := pos[q.Ticker]
		if held == 0 {
			delete(e.stops, q.Ticker)
			delete(e.shortStops, q.Ticker)
			continue
		}
		floor := e.cfg.MinStopPct
		if floor <= 0 {
			floor = 0.008 // запас по умолчанию, если не задан
		}
		stopPct := 2 * (q.Volatility / 100) // 2× волатильности (как в baseQuote)
		if stopPct < floor {
			stopPct = floor
		}
		if held < 0 {
			// Шорт: стоп при росте цены наверх, ратчет движется ВНИЗ за ценой падения.
			cand := q.Price * (1 + stopPct)
			if prev, ok := e.shortStops[q.Ticker]; ok && prev < cand {
				cand = prev
			}
			e.shortStops[q.Ticker] = cand
			q.ShortStop = cand
			continue
		}
		cand := q.Price * (1 - stopPct)
		// Ратчет: стоп не опускаем, даже если волатильность/цена снизились.
		if prev, ok := e.stops[q.Ticker]; ok && prev > cand {
			cand = prev
		}
		if debugEnabled && e.stops[q.Ticker] != cand {
			debugf("[стоп] %s: скользящий стоп = %.2f (2×волатильности %.2f%%) — движемся за ценой и защёлкиваем прибыль", q.Ticker, cand, q.Volatility)
		}
		e.stops[q.Ticker] = cand
		q.StopLoss = cand
	}
}

// eodExit дополняет список действий выходом к закрытию дня. В зоне фиксации прибыли
// (ProfitExitBefore) сметает рыночной ценой внутридневные позиции, прибыльные после
// издержек: убыточным даёт шанс до жёсткого реза. При наступлении жёсткого реза
// (ExitZone, последние ExitBefore минут) закрывает ВСЕ удерживаемые позиции, кроме
// разрешённых держать через ночь и тех, что уже закрываются в этом цикле.
func (e *Engine) eodExit(now time.Time, pos map[string]int, quotes []Quote, acts []Action) []Action {
	if e.iday == nil {
		return acts
	}
	hard := e.iday.ExitZone(now)
	closing := map[string]bool{}
	for _, a := range acts {
		if !a.IsBuy {
			closing[a.Ticker] = true
		}
	}
	// Цена и средняя цена входа каждой позиции — чтобы отличать прибыль после издержек.
	priceBy := map[string]float64{}
	avgBy := map[string]float64{}
	e.mu.Lock()
	for _, q := range quotes {
		if q.Price > 0 {
			priceBy[q.Ticker] = q.Price
		}
	}
	for t, lp := range e.ledger {
		if lp != nil && lp.qty != 0 && lp.avg > 0 {
			avgBy[t] = lp.avg
		}
	}
	e.mu.Unlock()
	// Порог «прибыли» относительно входа: покрыть комиссии/спред/скольжение на вход и выход.
	hurdle := 1 + 2*(e.cost.CommissionPct+e.cost.SpreadPct+e.cost.SlippagePct)
	if hurdle < 1.001 {
		hurdle = 1.001
	}
	for t, qty := range pos {
		if qty == 0 || closing[t] || e.iday.HoldOvernight(t) {
			continue
		}
		if hard {
			if qty < 0 {
				debugf("[интрадей] %s: жёсткий рез до закрытия дня — покрываю шорт %d шт", t, -qty)
				// Шорт закрывается до конца дня без исключений: покрываем заёмные бумаги.
				acts = append(acts, Action{Ticker: t, IsBuy: true, Short: qty < 0,
					Shares: -qty, Price: 0, Reason: "выход до закрытия дня (жёсткий рез, шорт)"})
			} else {
				debugf("[интрадей] %s: жёсткий рез до закрытия дня — продаю %d шт (позиция не для овернайта)", t, qty)
				acts = append(acts, Action{Ticker: t, IsBuy: false, Shares: qty,
					Price: 0, Reason: "выход до закрытия дня (жёсткий рез)"})
			}
			continue
		}
		price, avg := priceBy[t], avgBy[t]
		if price <= 0 || avg <= 0 {
			continue
		}
		if qty < 0 {
			// Прибыль шорта — при падении цены ниже входа (с учётом издержек).
			if price < avg/hurdle {
				debugf("[интрадей] %s: зона фиксации прибыли — закрываю шорт (цена %.2f < цели %.2f с учётом издержек)", t, price, avg/hurdle)
				acts = append(acts, Action{Ticker: t, IsBuy: true, Short: true,
					Shares: -qty, Price: 0, Reason: "фиксация прибыли шорта к закрытию дня"})
			}
			continue
		}
		if price > avg*hurdle {
			debugf("[интрадей] %s: зона фиксации прибыли — продаю позицию (цена %.2f > цели %.2f с учётом издержек)", t, price, avg*hurdle)
			acts = append(acts, Action{Ticker: t, IsBuy: false, Shares: qty,
				Price: 0, Reason: "фиксация прибыли к закрытию дня"})
		}
	}
	return acts
}

// applyRiskToBuy пересчитывает размер покупки по рисковому движку (риск на сделку
// + лимит суммы сделки — не более MaxPosShare от общего депозита) и применяет
// множитель режима рынка (в волатильность — меньше). deposit = свободные + позиции.
func applyRiskToBuy(e *Engine, a Action, quotes []Quote, free, deposit float64) Action {
	for i := range quotes {
		q := &quotes[i]
		if q.Ticker != a.Ticker || q.Price <= 0 {
			continue
		}
		stopDist := e.rk.Config().StopPct // запас, если стоп не посчитан
		if q.StopLoss > 0 && q.Price > q.StopLoss {
			stopDist = (q.Price - q.StopLoss) / q.Price
		}
		// Стоп для расчёта размера не должен быть «теснее» нижней границы MinStopPct:
		// иначе риск на сделку пересчитывается по слишком узкому стопу (частые ложные
		// стопы на малой 1-минутной волатильности → размер позиции завышен).
		if e.cfg.MinStopPct > 0 && stopDist < e.cfg.MinStopPct {
			stopDist = e.cfg.MinStopPct
		}
		shares, why := e.rk.PositionSize(q.Price, stopDist, free, deposit)
		if e.regimeOn && q.SizeFactor > 0 {
			shares = int(float64(shares) * q.SizeFactor)
		}
		// Адаптивная обратная связь: после серии убытков входим мельче (анти-мартингейл).
		if e.ad != nil {
			if sc := e.ad.scale(); sc < 1 {
				debugf("[адаптация] %s: серия убытков активна — размер входа ×%.0f%%", a.Ticker, sc*100)
				shares = int(float64(shares) * sc)
			}
		}
		// Количество должно быть кратно лоту — иначе брокер отклонит заявку
		// как «меньше одного лота». Округляем вниз до ближайшего кратного.
		if lot := e.br.Lot(a.Ticker); lot > 1 {
			shares = (shares / lot) * lot
		}
		a.Shares = shares
		a.Price = q.BuyLimit
		if shares > 0 {
			a.Reason = fmt.Sprintf("сигнал покупки — %s", why)
		}
		break
	}
	return a
}

// applyRiskToShort пересчитывает размер ШОРТА по маржевому движку риска (зеркало
// applyRiskToBuy): риск на сделку + плечо маржи + доля депозита на бумагу MaxShortShare.
// Стоп берётся из ShortStop (при росте цены), поэтому расстояние тоже инвертировано.
func applyRiskToShort(e *Engine, a Action, quotes []Quote, free, deposit float64) Action {
	for i := range quotes {
		q := &quotes[i]
		if q.Ticker != a.Ticker || q.Price <= 0 {
			continue
		}
		// Запас стопа шорта, если посчитанный ShortStop недоступен.
		stopDist := e.rk.Config().StopPct
		if q.ShortStop > 0 && q.ShortStop > q.Price {
			stopDist = (q.ShortStop - q.Price) / q.Price
		}
		if e.cfg.MinStopPct > 0 && stopDist < e.cfg.MinStopPct {
			stopDist = e.cfg.MinStopPct
		}
		shares, why := e.rk.ShortSize(q.Price, stopDist, free, deposit)
		if e.regimeOn && q.SizeFactor > 0 {
			shares = int(float64(shares) * q.SizeFactor)
		}
		// Адаптивная обратная связь: после серии убытков входим мельче (анти-мартингейл).
		if e.ad != nil {
			if sc := e.ad.scale(); sc < 1 {
				debugf("[адаптация] %s: серия убытков активна — размер входа ×%.0f%%", a.Ticker, sc*100)
				shares = int(float64(shares) * sc)
			}
		}
		if lot := e.br.Lot(a.Ticker); lot > 1 {
			shares = (shares / lot) * lot
		}
		a.Shares = shares
		a.Price = q.SellLimit
		if shares > 0 {
			a.Reason = fmt.Sprintf("открытие шорта — %s", why)
		}
		break
	}
	return a
}

// dedupeWorking перед созданием новой заявки проверяет, нет ли уже «в работе»
// заявки по той же бумаге и направлению, и решает, что делать:
//   - покупка: если новая цена выгоднее (ниже) — отменяет старую и разрешает новую;
//     иначе — пропускает (заявка уже стоит);
//   - продажа: если размер существующей заявки покрывает позицию в портфеле —
//     пропускает; иначе — заменяет на более выгодную (по цене) либо, если новая не
//     выгоднее, уменьшает новую до недостающего до покрытия количества («добор»).
//
// Возвращает skip=true, если создавать заявку не нужно. Может изменять action:
// для продажи при «доборе» корректирует Shares.
func (e *Engine) dedupeWorking(a *Action, held int) (skip bool, note string) {
	w := e.workingFor(a.Ticker, a.IsBuy)
	if w == nil {
		return false, "" // заявок «в работе» по этой бумаге нет — создаём
	}
	if a.IsBuy {
		if betterBuy(a.Price, w.Price) {
			if err := e.replaceOrder(w); err != nil {
				return true, fmt.Sprintf("покупка %s уже в работе — не удалось отменить старую: %v", a.Ticker, err)
			}
			return false, fmt.Sprintf("заменяем покупку %s: цена %.2f → %.2f (выгоднее)", a.Ticker, w.Price, a.Price)
		}
		return true, fmt.Sprintf("заявка на покупку %s уже в работе (по %.2f) — новая не нужна", a.Ticker, w.Price)
	}

	// Продажа: если существующая заявка покрывает позицию — ничего не создаём.
	if w.Shares >= held {
		return true, fmt.Sprintf("заявка на продажу %s уже покрывает позицию (%d шт)", a.Ticker, w.Shares)
	}
	// Позиция не покрыта: либо заменяем полной продажей по более выгодной цене,
	// либо добираем только недостающее количество отдельной заявкой.
	if betterSell(a.Price, w.Price) {
		if err := e.replaceOrder(w); err != nil {
			return true, fmt.Sprintf("продажа %s уже в работе — не удалось отменить старую: %v", a.Ticker, err)
		}
		return false, fmt.Sprintf("заменяем продажу %s: цена %.2f → %.2f (выгоднее)", a.Ticker, w.Price, a.Price)
	}
	rem := held - w.Shares
	if rem <= 0 {
		return true, fmt.Sprintf("заявка на продажу %s уже покрывает позицию", a.Ticker)
	}
	a.Shares = rem // оставляем старую, продаём только недостающее
	return false, fmt.Sprintf("заявка на продажу %s не покрывает позицию — добираем %d шт", a.Ticker, rem)
}

// workingFor возвращает первую «в работе»/«частично исполнена» заявку по тикеру
// и направлению с биржевым OrderID (или nil).
func (e *Engine) workingFor(ticker string, isBuy bool) *PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if p.Ticker == ticker && p.IsBuy == isBuy &&
			(p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			return p
		}
	}
	return nil
}

// replaceOrder отменяет у брокера «в работе» заявку, помечает её «отменена» и пишет
// событие в журнал. Используется, когда новую заявку выгоднее создать вместо старой.
func (e *Engine) replaceOrder(w *PendingOrder) error {
	if err := e.br.CancelOrder(w.OrderID); err != nil {
		log.Printf("[engine] ошибка отмены заявки %s (%s): %v", w.ID, w.Ticker, err)
		return err
	}
	e.mu.Lock()
	w.Status = statusCanceled
	w.Updated = time.Now()
	e.mu.Unlock()
	if e.jn != nil {
		e.jn.Add(broker.Entry{Ticker: w.Ticker, IsBuy: w.IsBuy, Shares: w.Shares, Price: w.Price,
			Status: statusCanceled, Message: "отменена — заменяется более выгодной заявкой"})
	}
	log.Printf("[engine] отменена заявка %s (%s): заменяется новой", w.ID, w.Ticker)
	return nil
}

// betterBuy — новая лимитная цена покупки выгоднее старой («ниже»). Рыночная (<=0)
// считается выгоднее любой лимитной, т.к. гарантирует немедленное исполнение.
func betterBuy(newPrice, oldPrice float64) bool {
	if oldPrice <= 0 {
		return false // у нас уже рыночная — заполнится, заменять не нужно
	}
	if newPrice <= 0 {
		return true // новая рыночная
	}
	return newPrice < oldPrice
}

// betterSell — новая цена продажи выгоднее старой («выше»).
func betterSell(newPrice, oldPrice float64) bool {
	if oldPrice <= 0 {
		return false
	}
	if newPrice <= 0 {
		return true
	}
	return newPrice > oldPrice
}

// Orders возвращает копию всех отслеживаемых заявок текущей сессии (предложенные,
// в работе, исполненные, отменённые), новые — последними.
func (e *Engine) Orders() []*PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*PendingOrder, 0, len(e.pending))
	for _, p := range e.pending {
		cp := *p
		out = append(out, &cp)
	}
	return out
}

// refreshWorking опрашивает брокера о статусах выставленных заявок, которые ещё
// не исполнились, и обновляет их в списке.
func (e *Engine) refreshWorking(ctx context.Context) {
	e.mu.Lock()
	var working []*PendingOrder
	for _, p := range e.pending {
		if (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			working = append(working, p)
		}
	}
	e.mu.Unlock()
	for _, p := range working {
		st, err := e.br.OrderStatus(p.OrderID)
		if err != nil {
			log.Printf("[engine] статус заявки %s: %v", p.OrderID, err)
			continue
		}
		// Нормируем статус брокера к внутреннему и, если заявка исполнилась,
		// запоминаем время покупки для cooldown.
		internal := mapStatus(st)
		e.mu.Lock()
		wasFilled := p.Status == statusFilled || p.Status == statusPartial
		if p.Status != internal {
			p.Updated = time.Now()
		}
		p.Status = internal
		if internal == statusFilled && p.IsBuy {
			e.lastTrade[p.Ticker] = time.Now()
		}
		e.mu.Unlock()
		// Заявка «в работе» перешла в исполненную — фиксируем факт покупки/продажи
		// для учёта P/L (в place учитываются только сразу исполнившиеся заявки).
		if (internal == statusFilled || internal == statusPartial) && !wasFilled && p.Shares > 0 {
			e.applyFill(p.Ticker, p.IsBuy, p.Shares, p.Price, 0, p.Reason, time.Now())
		}
		if internal != st {
			log.Printf("[engine] заявка %s %s %s: %s", p.Ticker, arrow(p.IsBuy), p.OrderID, internal)
		}
	}
	_ = ctx
}

// expireWorking отменяет заявки, которые «висят» в работе/частично исполнена дольше
// orderMaxAge (30 мин) — лимитная цена могла не дойти до рынка; а также ПРИНУДИТЕЛЬНО
// снимает оставшиеся заявки НА ПОКУПКУ после 18:30 МСК — во внутридневном режиме к
// финалу дня входы уже не нужны, и деньги лучше освободить от резервирования, чтобы
// не тащить незаполненную заявку через ночь. Снятые заявки удаляем из списка движка;
// при ошибке отмены возвращаем в список — повторим в следующем цикле.
func (e *Engine) expireWorking(ctx context.Context, now time.Time) {
	// 18:30 МСК — рубеж, после которого висящие покупки снимаем принудительно.
	msk := now.In(time.FixedZone("MSK", 3*60*60))
	buyCut := msk.Hour()*60+msk.Minute() >= buyCutoffMinutes

	e.mu.Lock()
	type staleOrder struct {
		p   *PendingOrder
		why string
	}
	var stale []staleOrder
	kept := make([]*PendingOrder, 0, len(e.pending))
	for _, p := range e.pending {
		if (p.Status != statusWorking && p.Status != statusPartial) || p.OrderID == "" {
			kept = append(kept, p)
			continue
		}
		switch {
		case p.IsBuy && buyCut:
			stale = append(stale, staleOrder{p, "снята после 18:30 — закрытие входов"})
		case time.Since(p.Updated) > orderMaxAge:
			stale = append(stale, staleOrder{p, "заявка висела дольше 30 минут — отменена"})
		default:
			kept = append(kept, p)
		}
	}
	e.pending = kept
	e.mu.Unlock()

	for _, so := range stale {
		p := so.p
		if err := e.br.CancelOrder(p.OrderID); err != nil {
			log.Printf("[engine] ошибка отмены застарелой заявки %s (%s): %v", p.ID, p.Ticker, err)
			e.mu.Lock()
			e.pending = append(e.pending, p)
			e.mu.Unlock()
			continue
		}
		log.Printf("[engine] отменена застарелая заявка %s: %s %d шт (%s): %s", p.ID, arrow(p.IsBuy), p.Shares, p.Ticker, so.why)
		if e.jn != nil {
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: p.Shares, Price: p.Price,
				Status: statusCanceled, Message: so.why})
		}
	}
	_ = ctx
}

// mapStatus приводит статус, сообщённый брокером, к внутреннему статусу движка.
func mapStatus(brStatus string) string {
	switch brStatus {
	case broker.StatusFilled:
		return statusFilled
	case broker.StatusPartial:
		return statusPartial
	case broker.StatusRejected:
		return statusError
	default:
		return statusWorking
	}
}

// isManual возвращает текущий режим исполнения (подтверждать вручную).
func (e *Engine) isManual() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.manual
}

// SetManual переключает режим исполнения: true — вручную, false — автоматически.
func (e *Engine) SetManual(m bool) {
	e.mu.Lock()
	e.manual = m
	e.mu.Unlock()
}

// Manual возвращает текущий режим (true — подтверждать вручную).
func (e *Engine) Manual() bool { return e.isManual() }

// SetShort включает/выключает маржинальную торговлю (шорты) в рантайме.
func (e *Engine) SetShort(v bool) {
	e.mu.Lock()
	e.short = v
	e.mu.Unlock()
}

// ShortEnabled — разрешены ли шорты прямо сейчас.
func (e *Engine) ShortEnabled() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.short
}

// ShortLeverage — плечо для расчёта маржевого бюджета шорта.
func (e *Engine) ShortLeverage() float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	lev := e.cfg.Leverage
	if lev <= 0 {
		lev = 1
	}
	return lev
}

// Status записи в журнале/списке.
const (
	statusProposed = "предложена"         // вручную на подтверждение (на счёт не ушла)
	statusWorking  = broker.StatusWorking // выставлена на бирже, исполняется
	statusPartial  = broker.StatusPartial // частично исполнена на бирже
	statusFilled   = broker.StatusFilled  // полностью исполнена
	statusCanceled = "отменена"
	statusError    = "ошибка"
)

// orderMaxAge — срок «жизни» заявки в работе: если заявка не исполнилась за 30 минут,
// движок снимает её через брокера (лимитная цена могла не дойти до рынка) и убирает из
// списка, чтобы слот не был занят и средства не были зарезервированы впустую.
const orderMaxAge = 30 * time.Minute

// buyCutoffMinutes — минуты от полуночи МСК, после которых висящие заявки на покупку
// снимаются принудительно (18:30): во внутридневном режиме к финалу дня входы уже
// не нужны, оставлять покупку висеть нет смысла.
const buyCutoffMinutes = 18*60 + 30

// minBuyInterval — задержка между заявками на покупку. Сейчас 0 — движок не
// ограничивает частоту покупок (заявки по всем бумагам размещаются без пауз).
// Больше нуля — не более одной покупки за интервал (глобально по всем бумагам).
const minBuyInterval = 0

// buyAllowed резервирует «слот» на заявку на покупку по глобальному ограничению
// «не более одной покупки за minBuyInterval». Возвращает true, если слот свободен
// (и сразу резервирует его). При minBuyInterval == 0 лимит выключен — всегда true.
func (e *Engine) buyAllowed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lastBuyAt.IsZero() || time.Since(e.lastBuyAt) >= minBuyInterval {
		e.lastBuyAt = time.Now()
		return true
	}
	return false
}

// noteOrderError учитывает ещё одну ошибку размещения заявки брокером: при
// превышении MaxOrderErrors приостанавливает НОВЫЕ входы (защита от «тихой»
// автопоражения при сбое подключения/недоступности маржиналки).
func (e *Engine) noteOrderError(a Action) {
	limit := e.cfg.MaxOrderErrors
	if limit <= 0 {
		return // защита выключена
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.errStreak++
	if e.errStreak >= limit {
		e.errHalted = true
		e.errHaltReason = fmt.Sprintf("N ошибок заявок подряд (%d ≥ %d) — пауза новых входов", e.errStreak, limit)
		log.Printf("[engine] ВНИМАНИЕ: %s", e.errHaltReason)
	}
}

// clearOrderErrors сбрасывает счётчик ошибок и снимает паузу входов после
// успешного размещения заявки (самовосстановление при восстановлении связи).
func (e *Engine) clearOrderErrors() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.errStreak = 0
	e.errHalted = false
	e.errHaltReason = ""
}

// ErrHalted возвращает состояние паузы входов из-за ошибок заявок (для UI/рисков).
func (e *Engine) ErrHalted() (bool, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.errHalted, e.errHaltReason
}

// propose добавляет заявку в список «предложенных» (вручную на подтверждение).
// Если для того же тикера и направления уже есть предложенная заявка, она
// обновляется (а не дублируется), чтобы движок не плодил одинаковые заявки.
func (e *Engine) propose(a Action) {
	e.mu.Lock()
	for _, p := range e.pending {
		if p.Status == statusProposed && p.Ticker == a.Ticker && p.IsBuy == a.IsBuy {
			p.Shares = a.Shares
			p.Price = a.Price
			p.Reason = a.Reason
			p.Created = time.Now()
			p.Updated = time.Now()
			e.mu.Unlock()
			return
		}
	}
	e.nextOrdID++
	po := &PendingOrder{
		ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
		Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		Reason: a.Reason, Status: statusProposed, Updated: time.Now(),
	}
	e.pending = append(e.pending, po)
	e.mu.Unlock()
	log.Printf("[engine] предложена %s: %s %d шт (%.2f) — %s", po.ID, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
	e.jn.Add(broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		Status: statusProposed, Message: a.Reason})
}

// PendingOrders возвращает копию списка «предложенных» заявок.
func (e *Engine) PendingOrders() []*PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*PendingOrder, 0, len(e.pending))
	for _, p := range e.pending {
		if p.Status == statusProposed {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out
}

// Confirm исполняет предложенную заявку (по id) и помечает её как исполненную.
func (e *Engine) Confirm(ctx context.Context, id string) error {
	e.mu.Lock()
	var po *PendingOrder
	for _, p := range e.pending {
		if p.ID == id {
			po = p
			break
		}
	}
	if po == nil {
		e.mu.Unlock()
		return fmt.Errorf("заявка %s не найдена", id)
	}
	if po.Status != statusProposed {
		e.mu.Unlock()
		return fmt.Errorf("заявка %s уже обработана (%s)", id, po.Status)
	}
	act := Action{Ticker: po.Ticker, IsBuy: po.IsBuy, Shares: po.Shares, Price: po.Price, Reason: po.Reason}
	e.mu.Unlock()

	// Выставляем заявку на брокерский счёт через API; po получит фактический
	// статус исполнения (в работе / исполнена / ошибка).
	return e.place(ctx, act, po)
}

// Cancel отменяет предложенную заявку.
func (e *Engine) Cancel(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if p.ID == id {
			if p.Status != statusProposed {
				return fmt.Errorf("заявка %s уже обработана (%s)", id, p.Status)
			}
			p.Status = statusCanceled
			p.Updated = time.Now()
			return nil
		}
	}
	return fmt.Errorf("заявка %s не найдена", id)
}

// CancelAllWorking отменяет и удаляет ВСЕ неисполненные заявки (кнопка «Очистить»):
// «в работе»/«частично исполнена» снимает через брокера, «предложена» и «ошибка»
// просто убирает из списка. Исполненные заявки остаются. Возвращает число удалённых
// заявок (или количество снятых через брокера при сбоях).
func (e *Engine) CancelAllWorking() (int, error) {
	// Кнопка «Очистить» снимает и удаляет ВСЕ неисполненные заявки: «в работе» и
	// «частично исполнена» снимаются через брокера (по OrderID), «предложена» и
	// «ошибка» (на счёт не ушли) просто удаляются из списка. Исполненные остаются.
	e.mu.Lock()
	var stale, kept []*PendingOrder
	for _, p := range e.pending {
		if p.Status == statusFilled {
			kept = append(kept, p)
		} else {
			stale = append(stale, p)
		}
	}
	e.pending = kept
	e.mu.Unlock()

	var firstErr error
	cancelled := 0
	for _, p := range stale {
		// Заявки, реально выставленные на счёт, снимаем через брокера.
		if (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			if err := e.br.CancelOrder(p.OrderID); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				log.Printf("[engine] ошибка отмены заявки %s (%s): %v", p.ID, p.Ticker, err)
				e.mu.Lock()
				e.pending = append(e.pending, p)
				e.mu.Unlock()
				continue
			}
		}
		cancelled++
		log.Printf("[engine] удалена заявка %s: %s %d шт (%s) — по запросу «очистить»",
			p.ID, arrow(p.IsBuy), p.Shares, p.Ticker)
		if e.jn != nil {
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: p.Shares, Price: p.Price,
				Status: statusCanceled, Message: "заявка удалена по запросу «очистить»"})
		}
	}
	return cancelled, firstErr
}

// CancelTicker отменяет и удаляет ВСЕ неисполненные заявки (покупки и продажи) по
// одной акции — нужно для «быстрой продажи»: перед выходом снимаем висящие заявки,
// чтобы они не мешали выставить продажу. «В работе»/«частично исполнена» снимаем
// через брокера, «предложена» и «ошибка» (на счёт не ушли) просто убираем из списка.
// Исполненные заявки данной акции остаются в истории. Возвращает число отменённых.
func (e *Engine) CancelTicker(ticker string) (int, error) {
	e.mu.Lock()
	var stale, kept []*PendingOrder
	for _, p := range e.pending {
		if p.Status == statusFilled || p.Ticker != ticker {
			kept = append(kept, p)
		} else {
			stale = append(stale, p)
		}
	}
	e.pending = kept
	e.mu.Unlock()

	var firstErr error
	cancelled := 0
	for _, p := range stale {
		// Заявки, реально выставленные на счёт, снимаем через брокера.
		if (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			if err := e.br.CancelOrder(p.OrderID); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				log.Printf("[engine] ошибка отмены заявки %s (%s): %v", p.ID, p.Ticker, err)
				e.mu.Lock()
				e.pending = append(e.pending, p)
				e.mu.Unlock()
				continue
			}
		}
		cancelled++
		log.Printf("[engine] снята заявка %s: %s %d шт (%s) — быстрая продажа", p.ID, arrow(p.IsBuy), p.Shares, p.Ticker)
		if e.jn != nil {
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: p.Shares, Price: p.Price,
				Status: statusCanceled, Message: "снята по запросу «быстрая продажа»"})
		}
	}
	return cancelled, firstErr
}

// SyncWorking подгружает активные неисполненные заявки брокера в список движка.
// Вызывается при инициализации: после перезапуска движок «видит» заявки, уже
// выставленные на счёт, и учитывает зарезервированные ими средства. Уже известные
// заявки (по OrderID) не дублируются.
func (e *Engine) SyncWorking(ctx context.Context) error {
	ords, err := e.br.WorkingOrders()
	if err != nil {
		return err
	}
	if len(ords) == 0 {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	existing := map[string]bool{}
	for _, p := range e.pending {
		if p.OrderID != "" {
			existing[p.OrderID] = true
		}
	}
	added := 0
	for _, o := range ords {
		if existing[o.ID] {
			continue
		}
		existing[o.ID] = true
		e.nextOrdID++
		e.pending = append(e.pending, &PendingOrder{
			ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
			Ticker: o.Ticker, IsBuy: o.IsBuy, Shares: o.Shares, Price: o.Price,
			Reason: "заявка в работе на счёте", Status: mapStatus(o.Status),
			OrderID: o.ID, Updated: time.Now(),
		})
		added++
		log.Printf("[engine] синхронизирована заявка %s: %s %d шт (%s)", o.ID, arrow(o.IsBuy), o.Shares, o.Ticker)
	}
	_ = ctx
	return nil
}

// Reserved возвращает сумму, зарезервированную активными заявками на покупку
// «в работе»/«частично исполнена» у брокера (с биржевым OrderID). Эти деньги уже
// заняты заявками и не могут быть потрачены на создание новых заявок.
func (e *Engine) Reserved() float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	var v float64
	for _, p := range e.pending {
		if p.IsBuy && (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			v += float64(p.Shares) * p.Price
		}
	}
	return v
}

// ManualOrder — ручная заявка из веб-интерфейса: выставляет на брокерский счёт через
// API и отслеживает её в списке заявок и в журнале (как заявку автоторговли). Только
// для живого брокера; qty должно быть кратно лоту (лотирование делает вызывающий код).
func (e *Engine) ManualOrder(ctx context.Context, isBuy bool, ticker string, qty int, price float64, reason string) error {
	if qty <= 0 {
		return fmt.Errorf("некорректное количество: %d", qty)
	}
	a := Action{Ticker: ticker, IsBuy: isBuy, Shares: qty, Price: price, Reason: reason}
	return e.place(ctx, a, nil) // ref=nil → создаётся новая отслеживаемая заявка
}

// place выставляет заявку на брокерский счёт через API и отслеживает её: создаёт
// livePriceLift дотаскивает лимитную цену заявки до живой биржевой котировки
// («lift to fill»): если расчётный прогноз из свечей не пересекает реальный спред,
// покупку поднимаем до лучшего ask, продажу опускаем до лучшего bid — так заявка
// реально исполнится. Улучшает вероятность исполнения при минимальной деградации
// цены (лучше цена не становится хуже гарантированного уровня). Рыночные заявки
// (Price<=0) и недоступность L1 (ErrNoLiveQuote) не трогаем.
func (e *Engine) livePriceLift(a Action) Action {
	if !e.cfg.LivePrice || a.Price <= 0 {
		return a
	}
	q, err := e.br.Quote(a.Ticker)
	if err != nil {
		return a // живой котировки нет (paper/moex) — используем расчётную цену
	}
	if a.IsBuy && q.Ask > a.Price {
		a.Price = q.Ask
	} else if !a.IsBuy && q.Bid > 0 && q.Bid < a.Price {
		a.Price = q.Bid
	}
	return a
}

// (или обновляет, если передан ref) запись в списке заявок с фактическим статусом
// исполнения, сообщённым брокером, и фиксирует событие в журнале. Возвращает ошибку
// брокера, если заявку не удалось выставить (запись в списке и журнале всё равно
// фиксируется со статусом ошибки).
func (e *Engine) place(ctx context.Context, a Action, ref *PendingOrder) error {
	// Живые bid/offer (L1): дотаскиваем лимитную цену до лучшей биржевой цены,
	// если расчётный прогноз не пересекает реальный спред (см. livePriceLift).
	a = e.livePriceLift(a)
	debugf("создаю заявку на %s %s %d шт по %.2f (причина: %s)", a.Ticker, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
	// Блок исполнения: цена исполнения с учётом спреда/скольжения и комиссия.
	fill, fung := e.cost.TotalCost(a.Price, a.Shares, a.IsBuy)
	ent := broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		FillPrice: fill, Commission: fung, Message: a.Reason}
	var o *broker.Order
	var err error
	if a.IsBuy {
		o, err = e.br.Buy(a.Ticker, a.Shares, a.Price)
	} else {
		o, err = e.br.Sell(a.Ticker, a.Shares, a.Price)
	}
	if err != nil {
		errText := friendlyOrderErr(a.Ticker, err).Error()
		ent.Status = statusError
		ent.Message = a.Reason + " — ошибка: " + errText
		e.record(a, ref, statusError, "", errText)
		log.Printf("[engine] ошибка %s %s: %v", arrow(a.IsBuy), a.Ticker, err)
		e.jn.Add(ent)
		e.noteOrderError(a)
		return err
	}
	// Успешное размещение — сбрасываем счётчик подряд идущих ошибок (восстановление).
	e.clearOrderErrors()
	brokerID := ""
	st := statusFilled
	if o != nil {
		brokerID = o.ID
		ent.OrderID = o.ID
		st = mapStatus(o.Status)
	}
	// Вход (покупка или открытие шорта), который сразу исполнился, запоминается
	// для cooldown между сделками.
	if st == statusFilled && (a.IsBuy || a.Short) {
		e.mu.Lock()
		e.lastTrade[a.Ticker] = time.Now()
		e.mu.Unlock()
	}
	// Фактическое исполнение — обновляем средневзвешенную позицию для расчёта P/L.
	// При закрытии позиции здесь формируется сделка и пишется в хранилище.
	if (st == statusFilled || st == statusPartial) && o != nil && o.Shares > 0 {
		fillPrice := o.Price
		if fillPrice <= 0 {
			fillPrice = a.Price
		}
		e.applyFill(a.Ticker, a.IsBuy, o.Shares, fillPrice, fung, a.Reason, time.Now())
	}
	e.record(a, ref, st, brokerID, "")
	log.Printf("[engine] %s %s %d шт → %s (заявка %s)", arrow(a.IsBuy), a.Ticker, a.Shares, st, brokerID)
	ent.Status = st
	e.jn.Add(ent)
	return nil
}

// record создаёт новую отслеживаемую заявку в списке движка либо обновляет
// статус уже существующей (ref), сохраняя расшифрованную ошибку (errMsg).
func (e *Engine) record(a Action, ref *PendingOrder, st, brokerID, errMsg string) *PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ref != nil {
		ref.Status = st
		if brokerID != "" {
			ref.OrderID = brokerID
		}
		ref.ErrMsg = errMsg
		ref.Updated = time.Now()
		return ref
	}
	e.nextOrdID++
	po := &PendingOrder{
		ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
		Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		Reason: a.Reason, Status: st, OrderID: brokerID, ErrMsg: errMsg, Updated: time.Now(),
	}
	e.pending = append(e.pending, po)
	return po
}

func arrow(buy bool) string {
	if buy {
		return "ПОКУПАЮ"
	}
	return "ПРОДАЮ"
}

// fetchAllQuotes — параллельно загружает свечи по всем бумагам и считает
// baseQuote (цену, сигнал, балл, стоп/цель, лимиты).
// fetchAllQuotes параллельно загружает свечи по всем бумагам и считает Quote.
// При htfBars>0 и рабочем интервале < 1440 дополнительно подтягивает ДНЕВНЫЕ свечи
// (старший таймфрейм, MTF): дневные закрытия передаются в baseQuote для фильтра
// направления новых входов. Дневные свечи меняются раз в день — выборка допустима.
func fetchAllQuotes(ctx context.Context, client *moex.Client, ind interface{},
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64, trendBars, htfBars int) []Quote {

	quotes := make([]Quote, len(stocks))
	from := time.Now().AddDate(0, 0, -daysBack)
	// Старший таймфрейм: дневные свечи за ~400 дней (достаточно для длинной SMA).
	useHTF := htfBars > 0 && interval < 1440
	htfFrom := time.Time{}
	if useHTF {
		htfFrom = time.Now().AddDate(0, 0, -400)
	}
	var wg sync.WaitGroup
	for i, s := range stocks {
		wg.Add(1)
		go func(i int, s Stock) {
			defer wg.Done()
			candles, err := client.Candles(ctx, s.Ticker, interval, from, time.Now())
			if err != nil {
				quotes[i] = Quote{Ticker: s.Ticker, Name: s.Name, Error: err.Error()}
				return
			}
			var htfCloses []float64
			if useHTF {
				if daily, derr := client.Candles(ctx, s.Ticker, 1440, htfFrom, time.Now()); derr == nil {
					htfCloses = make([]float64, len(daily))
					for j, d := range daily {
						htfCloses[j] = d.Close
					}
				}
			}
			quotes[i] = baseQuote(ind, s, candles, buyBuf, sellBuf, trendBars, htfBars, htfCloses)
		}(i, s)
	}
	wg.Wait()
	return quotes
}

// runTrade — автоторговый цикл: каждые refresh делает Cycle до отмены ctx.
func runTrade(ctx context.Context, client *moex.Client, ind interface{}, stocks []Stock, e *Engine,
	refresh time.Duration, interval, daysBack int, buyBuf, sellBuf float64) {

	log.Printf("[engine] автоторговля запущена: брокер %s, цикл %v", e.br.Name(), refresh)
	for {
		select {
		case <-ctx.Done():
			log.Printf("[engine] остановка")
			return
		default:
		}
		e.Cycle(ctx, client, ind, stocks, interval, daysBack, buyBuf, sellBuf)
		select {
		case <-ctx.Done():
			log.Printf("[engine] остановка")
			return
		case <-time.After(refresh):
		}
	}
}

// paperBroker — адаптер существующего локального портфеля к интерфейсу Broker.
// Позволяет прогонять автоторговлю на «бумаге» без API.
type paperBroker struct {
	pf *Portfolio
}

func (p *paperBroker) Name() string { return "paper" }

func (p *paperBroker) Accounts() ([]broker.Account, error) {
	return []broker.Account{{ID: "paper", Name: "бумажный портфель"}}, nil
}

func (p *paperBroker) Positions() ([]broker.Position, error) {
	ps := p.pf.Snapshot()
	out := make([]broker.Position, 0, len(ps))
	for _, po := range ps {
		out = append(out, broker.Position{Ticker: po.Ticker, Qty: po.Qty, AvgPrice: po.AvgPrice})
	}
	return out, nil
}

func (p *paperBroker) Balance() (float64, error) { return p.pf.GetDeposit(), nil }

func (p *paperBroker) Buy(ticker string, shares int, limit float64) (*broker.Order, error) {
	if err := p.pf.Buy(ticker, shares, limit); err != nil {
		return nil, err
	}
	return &broker.Order{Ticker: ticker, IsBuy: true, Shares: shares, Price: limit, Status: broker.StatusFilled}, nil
}

func (p *paperBroker) Sell(ticker string, shares int, limit float64) (*broker.Order, error) {
	// limit здесь — лимитная цена продажи; для paper служит ценой открытия (шорта).
	if err := p.pf.Sell(ticker, shares, limit); err != nil {
		return nil, err
	}
	return &broker.Order{Ticker: ticker, IsBuy: false, Shares: shares, Price: limit, Status: broker.StatusFilled}, nil
}

// OrderStatus — у «бумажного» портфеля исполнение происходит мгновенно.
func (p *paperBroker) OrderStatus(string) (string, error) { return broker.StatusFilled, nil }

// CancelOrder — «бумажные» заявки исполняются сразу и не «висят», отменять нечего.
func (p *paperBroker) CancelOrder(string) error { return nil }

// WorkingOrders — у «бумажного» брокера нет реальных брокерских заявок в работе.
func (p *paperBroker) WorkingOrders() ([]broker.Order, error) { return nil, nil }

func (p *paperBroker) Lot(string) int { return 1 }

// Quote — «бумажный» портфель живого L1 не даёт: считаем в движке по свечам MOEX.
func (p *paperBroker) Quote(string) (broker.Quote, error) {
	return broker.Quote{}, broker.ErrNoLiveQuote
}
