package main

import (
	"io"
	"log"
	"os"
	"sync"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/model"
	"tradertip/internal/news"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// debugEnabled — выводить подробный отладочный лог (флаг --debug): попытки создания
// автоматических и ручных заявок и детали расчётов. По умолчанию выключено
var debugEnabled bool

// debugLog — файл, в который при --debug дублируется ВЕСЬ консольный лог (строки
// [debug], [engine], [web], [tinkoff] и т.д.) из data/<аккаунт>/debug.log.
// nil — писать только в консоль. Доступ к переключению защищён мьютексом,
// т.к. вызывается при старте; сам вывод log пакета потокобезопасен.
var (
	debugLogMu sync.Mutex
	debugLog   *os.File
)

// InitDebugLog открывает (дописывает) файл отладочного лога и перенаправляет на него
// вывод пакета log так, что каждая строка (не только [debug], но и [engine]/[web]/…)
// дублируется: и в консоль, и в файл. path == "" — оставляет вывод только в консоли.
// Вызывается при старте один раз, до запуска циклов движка.
func InitDebugLog(path string) {
	debugLogMu.Lock()
	defer debugLogMu.Unlock()
	if debugLog != nil {
		debugLog.Close()
		debugLog = nil
	}
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Printf("debug: не удалось открыть файл лога %s: %v", path, err)
		return
	}
	debugLog = f
	// Весь лог (log.Printf/Print/Printf) дальше идёт параллельно и в консоль, и в файл.
	log.SetOutput(io.MultiWriter(os.Stderr, f))
}

// CloseDebugLog закрывает файл отладочного лога и возвращает вывод только в консоль.
func CloseDebugLog() {
	debugLogMu.Lock()
	defer debugLogMu.Unlock()
	if debugLog != nil {
		debugLog.Close()
		debugLog = nil
		log.SetOutput(os.Stderr)
	}
}

// debugf пишет отладочное сообщение в консоль только при --debug. При открытом файле
// лога строка (как и весь остальной log-вывод) дублируется в него через InitDebugLog.
func debugf(format string, args ...any) {
	if debugEnabled {
		log.Printf("[debug] "+format, args...)
	}
}

// Action — решение автоторгового движка по одной бумаге
type Action struct {
	Ticker string
	IsBuy  bool
	Shares int
	Price  float64 // лимитная цена (<=0 — рыночная)
	Reason string
	// Short — это ОТКРЫТИЕ короткой позиции (продажа без наличия). Выставляется
	// только на шорт-входе, чтобы гейтить его как вход и отмечать в журнале.
	Short bool
	// Cover — покупка-покрытие существующего шорта. Для предложенных заявок
	// сохраняется отдельно, чтобы подтверждение не превратилось в новый лонг.
	Cover bool
	// Priority — «голубая фишка»: при создании заявок таким бумагам отдаётся
	// приоритет (их заявки обрабатываются/выставляются в первую очередь).
	Priority bool
	// Protect — защитная лимитная продажа после покупки (см. EngineConfig.ProtectTake):
	// выставляется сразу после открытия длинной позиции и «лежит» в стакане, чтобы
	// поймать скачок в прибыль. Такие заявки движок НЕ снимает по времени и НЕ трогает
	// в dedupeWorking при поиске обычной продажи; отменяются при выходе из позиции.
	Protect  bool
	Strategy string
	Strats   []float64
	// StopDist — дистанция стопа (доля цены), использованная при риск-сайзинге.
	// Нужна, чтобы после live-лифтинга цены пересчитать и не превысить базовый
	// риск на сделку.
	StopDist float64
}

// EngineConfig — настройки принятия решений (без состояния)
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
	// OrderErrorCooldown — как долго после приостановки входов (из-за MaxOrderErrors)
	// блокировать НОВЫЕ входы, прежде чем автоматически попробовать снова. Нужно, чтобы
	// «липкая» пауза не висела до конца запуска, если ошибки были транзиторными и уже
	// исчезли (успешная заявка по-прежнему снимает паузу сразу). 0 — без автовозобновления
	// (пауза держится до первой успешной заявки).
	OrderErrorCooldown time.Duration

	// GuardExitProfit (из StockHero «Minimum Profit for Indicator Trigger»): выходить
	// по разворотному сигналу (Sell для лонга / Buy для шорта) только если сделка уже
	// в прибыли после издержек; убыточной позиции даём дожить до стопа. Стоп/тейк и
	// жёсткий выход до закрытия дня не затрагиваются.
	GuardExitProfit bool

	// MinExitProfit — минимальная нереализованная прибыль (доля цены), при которой
	// разрешён выход по разворотному сигналу. Ниже неё сигнал игнорируется: победителю
	// даём доехать до тейк-профита / контроля прибыли, а не режем на шуме (0.2–0.6%).
	// 0 — выключено (выходить по любому сигналу, как раньше).
	MinExitProfit float64
	// EarlyExitLoss — порог убытка (доля цены): при превышении выходим по разворотному
	// сигналу РАНО (вместо поездки до полного стопа) — ограничиваем убыток раньше.
	// 0 — выключено (дожидаться полного стопа).
	EarlyExitLoss float64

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

	// MTFBreakout — трёхшаговый «пробой и ретест» по трём таймфреймам (дневной → 15м →
	// 5м), см. internal/strategy/breakout.go. Выключение экономит запросы (не качаем
	// лишние таймфреймы), но стратегия «пробой-ретест» тогда работает на одном рабочем ТФ.
	MTFBreakout bool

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

	// PeakPct — страж «пика» (зеркало KnifePct для перегрева): минимальный свежий РОСТ
	// цены за последние ~10 свечей (имнульс, %), при котором НОВЫЙ длинный вход
	// блокируется — не покупать вершину разогретого имнульса (напр. вход на +0.8% c
	// RVOL 3.3 — «покупка вершины», далее откат). 0 — выключено.
	PeakPct float64

	// MaxVol — кап волатильности для НОВЫХ входов (доля: 0.2 = 20%): при волатильности
	// выше порога новый лонг/шорт не открывается (аномально «взвинченный» тикер — риск
	// разрыва стопа). 0 — выключено.
	MaxVol float64

	// AvoidSideways — не открывать НОВЫЕ лонг/шорт в режиме рынка «боковик» (q.Regime),
	// где направленности нет и входы сливаются шумом/спредом. Выходы и защитные стопы
	// не затрагиваются.
	AvoidSideways bool

	// RangeGuard — мягкий режим-фильтр «боковика» (работает, когда входы в боковике
	// всё же разрешены, т.е. AvoidSideways=false): в режиме «боковик» уменьшает размер
	// входа в RangeFactor раз (0 — не входить) и требует балл композита не ниже
	// RangeMinScore. По живым данным режим «боковик» убыточен (−6557 ₽ против +1202 ₽
	// в «волатильности»), поэтому снижаем туда и риск, и частоту входов.
	RangeGuard    bool
	RangeFactor   float64 // множитель размера входа в «боковике» (доля 0.4 = 40 %); 0 — не входить
	RangeMinScore float64 // повышенный порог балла для входа в «боковике» (0 — не повышать)

	// MinPositionValue — минимальная стоимость позиции (₽) для НОВЫХ входов. Если после
	// расчёта размера стоимость заявки ниже порога (её съедают спред/комиссия), вход
	// пропускается — защита от фрагментации портфеля на «мелочь». 0 — выключено.
	MinPositionValue float64

	// AfterLossCooldown — пауза повторного входа в тикер ПОСЛЕ убыточного закрытия
	// (стоп-лосс): пока не прошло это время, новые заявки по этой бумаге не создаются.
	// Защита от «покупки падающего ножа» (повторный вход в падающую бумагу). 0 — выключено.
	AfterLossCooldown time.Duration

	// MinEntryScore — минимальный балл композита для НОВЫХ входов (длинных и шортов),
	// |Score| слабее порога не открывается. 0 — выключено. По дневным данным средний
	// балл прибыльных и убыточных входов почти не различается, поэтому это не «отбор
	// сильных» — порог отсекает в основном мелкие стопы и снижает оборот/комиссии.
	MinEntryScore float64

	// ContradictThr — «конфликт-вето»: если число стратегий набора выше порога даёт
	// сигнал, ПРОТИВОПОЛОЖНЫЙ рекомендуемому (для лонга — стратегии с score<0, для шорта —
	// score>0) с |score| ≥ порога, новый вход не открываем. Лечит вход по «оспоренному»
	// композиту (Buy 0.57 при медвежьем отскок-уровне −0.46 = слабый лонг). 0 — выключено.
	ContradictThr float64

	// MaxPositions — лимит числа одновременных ДЛИННЫХ позиций (топ-N по силе, Trade Ideas
	// Money Machine). 0 — без ограничения. При достижении лимита новые лонги не открываются.
	MaxPositions int
	// ActiveLongOrders — runtime-счетчик unfilled заявок на лонг. Без него топ-N
	// мог отправить больше заявок, чем слотов, потому что позиции еще не открылись.
	ActiveLongOrders int
	// BlockedTickers — тикеры, по которым НЕЛЬЗЯ открывать новые входы (устойчиво
	// убыточные бумаги из контура адаптивной обратной связи). Runtime-поле, заполняется
	// в Cycle перед decide; в стабильный конфиг не входит.
	BlockedTickers map[string]bool
	// MaxShorts — то же для одновременных шортов.
	MaxShorts int
	// ActiveShortOrders — runtime-счетчик unfilled заявок на шорт.
	ActiveShortOrders int

	// Rebalance — тримминг перевесов к целевому весу (Composer): держать долю позиции в
	// депозите не выше целевой доли (maxBasketShare), умноженной на TrimThresh. При
	// превышении эмитируется частичная продажа/покрытие на избыток. 0 — выключено.
	Rebalance  bool
	TrimThresh float64 // множитель целевого веса, после которого начинаем урезать (по умолч. 1.5)

	// InverseVol — риск-парити: размер входа обратно пропорционален волатильности.
	// Раньше флаг работал только в бэктесте/аллокации дашборда, но не в risk-size
	// автоторговли. Теперь live и корзинный бэктест считают его одинаково.
	InverseVol bool

	// ProtectTake — после успешной покупки сразу выставлять защитную ЛИМИТНУЮ продажу
	// по цене входа + ProtectPct: при скачке цены бумага сразу уходит в прибыль. Заявка
	// «лежит» в стакане, НЕ снимается движком по времени и отменяется только при выходе
	// из позиции (например по стоп-лоссу). Работает на реальном счёте Т-Инвестиций, где
	// лимитная продажа реально «висит» в стакане (у бумажного портфеля ограничено).
	ProtectTake bool
	// ProtectPct — надбавка к цене входа для защитной лимитной продажи (доля: 0.015 = +1.5%).
	// 0 — выключено (даже при ProtectTake).
	ProtectPct float64
}

// PendingOrder — заявка, предложенная движком (в ручном режиме — на
// подтверждение) либо уже выставленная на брокерском счёте. Хранит актуальный
// статус исполнения, чтобы секция «Заявки и автоторговля» отражала реальное
// состояние заявки на бирже
type PendingOrder struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Ticker  string    `json:"ticker"`
	IsBuy   bool      `json:"isBuy"`
	Short   bool      `json:"short,omitempty"` // открытие шорта (продажа без позиции)
	// Cover — покупка-покрытие существующего шорта. Нужна предложенным заявкам:
	// после долгого ожидания подтверждения шорт мог закрыться, и такую заявку нельзя
	// превращать в новый лонг.
	Cover  bool    `json:"cover,omitempty"`
	Shares int     `json:"shares"`
	Price  float64 `json:"price"`
	Reason string  `json:"reason"`
	// Filled — сколько штук из этой заявки уже применено к леджеру. Он нужен,
	// чтобы частичный филл, а затем финальное исполнение, не учитывались дважды.
	Filled int    `json:"filled,omitempty"`
	Status string `json:"status"` // предложена | в работе | исполнена | отменена | ошибка | частично исполнена
	// Protect — защитная лимитная продажа после покупки (см. Action.Protect): её движок
	// не снимает по времени и не принимает за обычную продажу в dedupeWorking.
	Protect bool `json:"protect,omitempty"`
	// Updated — момент последнего изменения статуса (нужен, чтобы исполненные заявки
	// авто-скрывались из списка через минуту после исполнения).
	Updated time.Time `json:"updated"`
	// OrderID — биржевой идентификатор заявки, присвоенный брокерским API
	// (пустой, пока заявка ещё не выставлена на счёт).
	OrderID string `json:"orderId,omitempty"`
	// ErrMsg — расшифрованная ошибка Т-Инвестиций: код, что не так и что делать.
	// Заполняется при статусе «ошибка» и показывается в блоке «Заявки».
	ErrMsg string `json:"errMsg,omitempty"`
	// Strategy / Strats — сработавшая стратегия и вектор силы стратегий на момент
	// входа (из Action при размещении). Нужны, чтобы заявка, исполнившаяся позже
	// (рабочая/лимитная), сохранила стратегию в записи сделки.
	Strategy string    `json:"-"`
	Strats   []float64 `json:"-"`
}

// Engine — автоторговый движок: получает сигналы стратегии по всему списку,
// сводит с реальными позициями и свободными деньгами брокера и исполняет
// решения (в ручном режиме — после подтверждения в веб-интерфейсе). Движок
// опирается на блоки: риски (стоп/тейк, лимит позиции, дневной стоп), исполнение
// (комиссии/спред) и адаптацию (режим рынка)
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
	lastLoss  map[string]time.Time // тикер -> время последнего убыточного закрытия (для AfterLossCooldown)
	lastBuyAt time.Time            // момент последней заявки на покупку (глобальный лимит 1/с)
	pending   []*PendingOrder      // предложенные/обработанные заявки текущей сессии
	nextOrdID int
	// Защита от «тихой» автопоражения: счётчик подряд идущих ошибок размещения
	// заявок брокером. При превышении MaxOrderErrors новые входы паузируются
	// (самовосстанавливается после успешной заявки либо через OrderErrorCooldown).
	errStreak     int
	errHalted     bool
	errHaltReason string
	errHaltAt     time.Time // момент включения паузы — для автовосстановления по времени
	// Backoff защитных продаж: момент последней ОШИБОЧНОЙ попытки выставить защиту
	// по тикеру. После отклонения (напр. 30034 — недостаточно средств/бумаг) не долбим
	// брокера каждый цикл: повторяем не чаще protectRetryWait, иначе блок «Заявки»
	// забивается повторными ошибками, а новая защита штампуется поверх неснятой старой.
	protectErr map[string]time.Time

	// ledgerSanitized — санитизация битой комиссии в reconcile уже выполнена (один раз
	// после старта чистит перевёрнутые/ошибочные позиции с нереальным счётчиком комиссии).
	ledgerSanitized bool

	// Учёт реализованной прибыли/убытка по сделкам (avg-cost) и самообучаемый анализатор.
	trades        *trades.Store         // хранилище закрытых сделок аккаунта (nil → не вести P/L)
	allTrades     *trades.Store         // хранилище закрытых сделок ВСЕХ аккаунтов (для адаптивных рекомендаций по общей истории), nil → нет
	adStoreLoaded bool                  // адаптивный контур загружен из хранилища сделок — не перезаписывать его persisted-состоянием при RestoreState
	model         *model.Analyzer       // самообучаемый анализатор (nil → выключен)
	news          *news.Analyzer        // анализатор новостного фона (nil → выключен)
	ledger        map[string]*ledgerPos // средневзвешенные позиции движка для расчёта P/L
	stops         map[string]float64    // тикер → текущий эффективный стоп (ратчет вверх)
	shortStops    map[string]float64    // тикер → текущий эффективный стоп шорта (ратчет вниз)
	entryStops    map[string]float64    // тикер → стоп-дистанция, зафиксированная при входе
	prevRegime    map[string]string     // тикер → режим рынка последнего цикла
	prevInd       map[string][]float64  // тикер → значения 14 индикаторов последнего цикла (для входных признаков сделки)
	prevStrats    map[string][]float64  // тикер → сила каждой стратегии последнего цикла (входной признак сделки)
	prevStrat     map[string]string     // тикер → имя сильнейшей сработавшей стратегии последнего цикла (аналитика)
	prevVol       map[string]float64    // тикер → волатильность последнего цикла (для метки сделки на входе)
	prevScore     map[string]float64    // тикер → балл композита последнего цикла (для метки сигнала на входе)
	// Показатели-фильтры входа последнего цикла — фиксируются в сделке при открытии
	// позиции и идут в самообучаемую модель (см. trades.Trade).
	prevRvol    map[string]float64 // тикер → относительный объём (RVOL)
	prevDrop    map[string]float64 // тикер → имнульс цены за 10 свечей (нож), %
	prevTrendOK map[string]bool    // тикер → тренд-фильтр разрешал новый лонг
	prevHTFOK   map[string]bool    // тикер → старший ТФ восходящий
	prevHTFDown map[string]bool    // тикер → старший ТФ нисходящий
	prevPrice   map[string]float64 // тикер → последняя известная рыночная цена (fallback при оценке позиций)
	deposit     float64            // базовый депозит для кривой equity

	sigTr   *SignalTracker     // forward-метрики качества сигналов (nil → выключен)
	scaled  map[string]bool    // тикер → уже брали «первую фиксацию» каскадного тейка (текущая жизнь позиции)
	winPeak map[string]float64 // тикер → пик цены после взятия «на контроль» (>0 = позиция ведётся)

	ad       *adaptive          // адаптивная обратная связь (рефлексия), nil → выключена
	onClosed func(trades.Trade) // колбэк при закрытии сделки (SSE/метрики), nil → нет

	statePath string // файл персистентности состояния движка ("", если выключено)
}

// NewEngine создаёт движок. Стартовый режим исполнения берётся из cfg.Manual.
// rk — рисковый движок (nil → конфиг по умолчанию), cost — модель издержек
func NewEngine(cfg EngineConfig, br broker.Broker, jn *broker.Journal, rk *risk.Engine, cost execution.CostModel, regimeOn bool) *Engine {
	if rk == nil {
		rk = risk.New(risk.DefaultConfig())
	}
	// Плечо шорта должно быть одинаковым в EngineConfig и в риск-движке. Иначе
	// ShortSize посчитает один объем, а контроль свободных средств — другую маржу.
	if cfg.Leverage > 0 {
		rc := rk.Config()
		rc.ShortLeverage = cfg.Leverage
		rk = risk.New(rc)
	}
	return &Engine{cfg: cfg, br: br, jn: jn, manual: cfg.Manual, short: cfg.Short,
		rk: rk, cost: cost, regimeOn: regimeOn,
		lastTrade:   map[string]time.Time{},
		lastLoss:    map[string]time.Time{},
		protectErr:  map[string]time.Time{},
		ledger:      map[string]*ledgerPos{},
		stops:       map[string]float64{},
		shortStops:  map[string]float64{}, // тикер → текущий эффективный стоп шорта (ратчет вниз)
		entryStops:  map[string]float64{},
		prevRegime:  map[string]string{},
		prevInd:     map[string][]float64{},
		prevStrats:  map[string][]float64{},
		prevStrat:   map[string]string{},
		prevVol:     map[string]float64{},
		prevScore:   map[string]float64{},
		prevRvol:    map[string]float64{},
		prevDrop:    map[string]float64{},
		prevTrendOK: map[string]bool{},
		prevHTFOK:   map[string]bool{},
		prevHTFDown: map[string]bool{},
		prevPrice:   map[string]float64{},
		scaled:      map[string]bool{},
		winPeak:     map[string]float64{},
	}
}

// SetSignalTracker подключает накопитель forward-метрик сигналов (nil — выключен)
// и переносит в него параметры точности/горизонта из конфигурации движка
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

// SignalTracker возвращает накопитель forward-метрик (nil — выключен)
func (e *Engine) SignalTracker() *SignalTracker { return e.sigTr }

// recordEntrySignal фиксирует открытый вход как «сигнал» для forward-метрик.
// Вызывается из applyFill, где уже захвачен e.mu (prevScore читается под ним же)
func (e *Engine) recordEntrySignal(ticker, dir string, price float64, t time.Time) {
	if e.sigTr == nil || price <= 0 {
		return
	}
	e.sigTr.Open(dir, ticker, price, e.prevScore[ticker], t)
}

// SetTrades подключает хранилище закрытых сделок (nil — не вести P/L)
func (e *Engine) SetTrades(s *trades.Store) { e.trades = s }

// SetAdaptive подключает контур адаптивной обратной связи (nil — выключен) и
// инициализирует его статистику из уже закрытых сделок хранилища
// SetAllTradesStore подключает хранилище закрытых сделок ВСЕХ аккаунтов (общая история)
// — используется адаптивным контуром для рекомендаций на общей статистике, а не только
// на сделках текущего счёта.
func (e *Engine) SetAllTradesStore(s *trades.Store) { e.allTrades = s }

func (e *Engine) SetAdaptive(a *adaptive) {
	e.ad = a
	e.adStoreLoaded = false
	if a != nil {
		// Адаптивные рекомендации строятся на сделках за последние 2 недели. Отдаём
		// предпочтение общему хранилищу всех аккаунтов (отражает всю историю торговли),
		// при его отсутствии — сделкам текущего счёта.
		src := e.allTrades
		if src == nil {
			src = e.trades
		}
		if src != nil {
			// Контур уже заполнен из хранилища сделок — при RestoreState его не перезаписывать
			// (сохранённое per-account состояние аккаунта могло быть пустым/устаревшим).
			e.adStoreLoaded = true
			a.loadRecent(src, time.Now().AddDate(0, 0, -14))
		}
	}
}

// SetOnClosed задаёт колбэк, вызываемый при каждой закрытой сделке (после записи
// в хранилище и обучения модели). Используется дашбордом для SSE-потока и метрик
func (e *Engine) SetOnClosed(fn func(trades.Trade)) { e.onClosed = fn }

// SetStatePath включает персистентность состояния движка: состояние сохраняется
// в конец каждого цикла и восстанавливается при RestoreState. Пустой путь — выключено
func (e *Engine) SetStatePath(path string) { e.statePath = path }

// RestoreState восстанавливает сохранённое при прошлом запуске состояние движка:
// открытые позиции (для realised P/L), скользящие стопы, статус каскадного тейка,
// cooldown и статистику адаптации. Вызывается до начала торговли.

func (e *Engine) SetModel(m *model.Analyzer) { e.model = m }

// SetDepositBase задаёт базовый депозит (для кривой equity на странице «Аналитика»)
func (e *Engine) SetDepositBase(d float64) { e.deposit = d }

// Model возвращает самообучаемый анализатор (nil — выключен)
func (e *Engine) Model() *model.Analyzer { return e.model }

// SetNewsAnalyzer подключает анализатор новостного фона (nil — выключен)
func (e *Engine) SetNewsAnalyzer(n *news.Analyzer) { e.news = n }

// NewsAnalyzer возвращает анализатор новостного фона (nil — выключен)
func (e *Engine) NewsAnalyzer() *news.Analyzer { return e.news }

// ledgerPos — средневзвешенная позиция движка для расчёта реализованного P/L.

func (e *Engine) RiskState() risk.State { return e.rk.State() }

// RiskConfig возвращает копию конфигурации рискового движка
func (e *Engine) RiskConfig() risk.Config { return e.rk.Config() }

// SetIntraday подключает блок внутридневной торговли (nil — выключить)
func (e *Engine) SetIntraday(s *intraday.Session) { e.iday = s }

// Intraday возвращает подключённый блок внутридневной торговли (nil — выключен)
func (e *Engine) Intraday() *intraday.Session { return e.iday }

// decide — чистая функция принятия решения. По котировкам (quotes, уже после
// baseQuote: Price/Score/Signal/StopLoss/TakeProfit), текущим позициям pos и
// свободным деньгам free возвращает список действий. lastTrade/lot используется
// для cooldown и лотности.
// avgp — средняя цена входа по тикеру (для защиты выхода по развороту сигнала
// только в прибыли), scaled — состояние каскадного тейка (мутируется), hurdle —
// порог «прибыли после издержек» (как в eodExit). winPeak — состояние «контроля
// прибыли» (тикер → пик цены, мутируется); вызывает движок передаёт его копией.
