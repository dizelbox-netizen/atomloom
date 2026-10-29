// Пакет model — самообучаемый анализатор исторических сделок. Гибрид двух
// моделей: лёгкой статистики по тикерам (быстрая оценка ожидаемого профита) и
// небольшой нейросети (MLP), которая по признакам сделки, зафиксированным на момент
// входа (балл, волатильность, режим рынка, день недели, прошлый опыт), предсказывает
// нормализованный ОЖИДАЕМЫЙ ИСХОД сделки (величину прибыли, а не только её знак).
// Анализатор обучается в фоне на закрытых сделках и в моменте добавляет смещение к
// базовой рекомендации движка: положительный исторический опыт → сделки этой бумаги
// рекомендуются чуть увереннее, негативный → перестраховка.
package model

import (
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"tradertip/internal/trades"
)

// minNetTrades — минимальное число сделок, после которого MLP участвует в решении.
// На 1–3 сделках выход небольшой сети — в основном шум инициализации; статистика
// по тикеру в это время полезнее и безопаснее.
const minNetTrades = 8

// outcomeTau — масштаб нормализации исхода сделки (п.п.): сигмоида прибыли
// становится «крутой» в диапазоне ±tau, где сеть должна различать величину результата.
// tau≈4.5 п.п. покрывает типичный внутридневной разброс (±8 п.п. уже ≈0.98/0.02),
// не склеивая умеренные прибыли/убытки.
const outcomeTau = 4.5

// outcomeLabel — целевое значение сети (0..1) для сделки с доходностью pnlPct (п.п.):
// прибыль → ближе к 1, убыток → к 0; масштаб — outcomeTau. Сеть учится не только знаку,
// но и ВЕЛИЧИНЕ прибыли/убытка (0 → 0.5), а clamp защищает от насыщения сигмоиды.
func outcomeLabel(pnlPct float64) float64 {
	return clamp(0.5+0.5*math.Tanh(pnlPct/outcomeTau), 0.02, 0.98)
}

// Features — признаковая карточка сделки/сигнала для модели.
type Features struct {
	Ind     []float64 // значения каждого из индикаторов-компонентов (порядок compositeNames), ≈[-1,1]
	Vol     float64   // волатильность, %
	Regime  string    // режим рынка: "тренд"/"боковик"/"волатильность"…
	Weekday time.Weekday
	Ticker  string
	IsShort bool // сделка — короткая (шорт): прибыль при падении цены
	// Показатели-фильтры входа в позицию (зафиксированы на момент рекомендации):
	// сеть учится, при каких значениях этих фильтров сделка была прибыльной.
	Rvol    float64 // относительный объём (RVOL)
	DropPct float64 // имнульс цены за 10 свечей (нож), %
	TrendOK bool    // тренд-фильтр разрешал новый лонг
	HTFOK   bool    // старший ТФ восходящий (разрешал лонг)
	HTFDown bool    // старший ТФ нисходящий (разрешал шорт)
	// Контекст защитных отклонений перед входом (gateCounts, окно 10 минут):
	// «горячий» контекст = слабый сетап — сеть учится не верить ИИ-сигналу на
	// тикерах, которые гейты только что блокировали (IRKT 01.10: 3 отклонения
	// фильтра-пика подряд → вход → полный стоп за 11 минут).
	GatePeak  float64 // отклонения стража «пика»
	GateKnife float64 // отклонения стражей «ножа»
	GateWall  float64 // прочие защитные (боковик/широта/композит/RVOL/…)
	// Strats — сила каждой стратегии набора (порядок strategy.defaultOrder), ≈[-1,1].
	// Сеть учится, какие стратегии предсказывают прибыльный/убыточный исход сделки.
	Strats []float64
}

// Analyzer объединяет статистику и нейросеть; потокобезопасен.
type Analyzer struct {
	mu    sync.RWMutex
	stats *Stats
	net   *mlp
	path  string // файл сохранения (data/model.json); "" — не сохранять
	nTr   int    // сколько сделок «видела» модель
	on    bool
}

// NewAnalyzer создаёт пустой анализатор. path — файл для сохранения ("" — без
// персистенции). При наличии файла модель загружается; если файл модели
// несовместим (например, старая размерность весов после изменения набора
// индикаторов), модель не блокирует запуск — веса сбрасываются к новым
// и обучение продолжится со свежей сети.
func NewAnalyzer(path string) (*Analyzer, error) {
	a := &Analyzer{stats: NewStats(), net: newMLP(), path: path, on: true}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if lerr := a.load(data); lerr != nil {
				// Несовместимая/повреждённая модель: сбрасываем к чистому состоянию.
				log.Print("model: сброс модели (несовместимый файл): ", lerr)
				a.net = newMLP()
				a.nTr = 0
				a.stats = NewStats()
			}
		}
	}
	return a, nil
}

// Enabled — включён ли анализатор.
func (a *Analyzer) Enabled() bool { return a != nil && a.on }

// индексы признаков во входном векторе сети.
const (
	nInd        = 14        // сколько индикаторов-компонентов подаётся на вход
	idxInd      = 0         // x[0..13] — значения каждого индикатора
	idxVol      = nInd      // x[14] — волатильность
	idxRegime   = nInd + 1  // x[15..17] — режим рынка (one-hot)
	idxWeekday  = nInd + 4  // x[18..22] — день недели (one-hot)
	idxGlobalEV = nInd + 9  // x[23] — глобальный EV тикера
	idxWinRate  = nInd + 10 // x[24] — win rate тикера
	idxIsShort  = nInd + 11 // x[25] — направление: 1 = шорт, 0 = лонг
	// Показатели-фильтры входа.
	idxRvol    = nInd + 12 // x[26] — относительный объём (RVOL)
	idxDrop    = nInd + 13 // x[27] — имнульс цены (нож), %
	idxTrendOK = nInd + 14 // x[28] — тренд-фильтр разрешал лонг
	idxHTFOK   = nInd + 15 // x[29] — старший ТФ восходящий
	idxHTFDown = nInd + 16 // x[30] — старший ТФ нисходящий
	// Контекст защитных отклонений перед входом (счётчики окна 10 минут).
	idxGatePeak  = nInd + 17 // x[31] — контекст: страж «пика»
	idxGateKnife = nInd + 18 // x[32] — контекст: стражи «ножа»
	idxGateWall  = nInd + 19 // x[33] — контекст: прочие защиты
	// Сила каждой стратегии набора (11 свечных + ИИ-модуль + ИИ-прогноз)
	idxStrats = idxGateWall + 1 // сила стратегий (strategy.NStrategies)
	nStrats   = 15              // сколько стратегий в наборе (см. strategy.NStrategies; +ИИ2-модуль/+ИИ2-прогноз)
)

// vec строит признаковый вектор из карточки (для MLP). Статистика читается через
// собственные блокировки Stats — рекурсивных блокировок Analyzer не требуется.
// В отличие от старой схемы (один итоговый балл Score), здесь на вход подаётся
// КОМБИНАЦИЯ значений каждого индикатора-компонента: сеть учится, какое сочетание
// индикаторов предсказывает прибыльный/убыточный исход сделки.
func (a *Analyzer) vec(f Features) [NIn]float64 {
	var x [NIn]float64
	for i := 0; i < nInd && i < len(f.Ind); i++ {
		x[idxInd+i] = clamp(f.Ind[i], -1, 1)
	}
	x[idxVol] = clamp(f.Vol/10, 0, 3) // волатильность ~% → компактный диапазон
	// режим рынка (one-hot): тренд/боковик/волатильность/прочее
	switch f.Regime {
	case "тренд":
		x[idxRegime] = 1
	case "боковик":
		x[idxRegime+1] = 1
	case "волатильность":
		x[idxRegime+2] = 1
	}
	// день недели (пн..пт)
	if wd := int(f.Weekday); wd >= 1 && wd <= 5 {
		x[idxWeekday+wd-1] = 1 // пн(1)→18 … пт(5)→22
	}
	// прошлый опыт: глобальный EV (в п.п.) и win rate тикера
	_, globalEV := a.stats.EV(f.Ticker)
	wr := a.stats.WinRate(f.Ticker)
	x[idxGlobalEV] = clamp(globalEV/2, -1, 1) // ±2 п.п. → ±1
	x[idxWinRate] = wr
	if f.IsShort {
		x[idxIsShort] = 1
	}
	// Показатели-фильтры входа: RVOL и имнульс (нож) масштабируем, булевы → 0/1.
	x[idxRvol] = clamp(f.Rvol/3, 0, 1)      // RVOL ~норма 1, акцент 2..3+ → 0..1
	x[idxDrop] = clamp(f.DropPct/20, -1, 1) // имнульс ±20% → ±1
	x[idxTrendOK] = b2f(f.TrendOK)
	x[idxHTFOK] = b2f(f.HTFOK)
	x[idxHTFDown] = b2f(f.HTFDown)
	// Контекст защитных отклонений перед входом: счётчик окна → 0..1 (насыщение 5).
	x[idxGatePeak] = clamp(f.GatePeak/5, 0, 1)
	x[idxGateKnife] = clamp(f.GateKnife/5, 0, 1)
	x[idxGateWall] = clamp(f.GateWall/5, 0, 1)
	// Сила стратегий набора (порядок strategy.defaultOrder).
	for i := 0; i < nStrats && i < len(f.Strats); i++ {
		x[idxStrats+i] = clamp(f.Strats[i], -1, 1)
	}
	return x
}

// Bias возвращает итоговое смещение рекомендации в [-1, 1]: взвешенная сумма
// статистического смещения (опыт по бумаге) и предсказания нейросети.
func (a *Analyzer) Bias(f Features) float64 {
	if !a.Enabled() {
		return 0
	}
	a.mu.RLock()
	// Модель ничего ещё не видела — случайные веса сети не должны влиять.
	if a.nTr == 0 {
		a.mu.RUnlock()
		return 0
	}
	stats := a.stats
	var netBias float64
	if a.nTr >= minNetTrades {
		out := a.net.predict(a.vec(f))
		// ожидаемый исход 0.5 → 0 (нейтрально), 1 → +1 (уверенная прибыль).
		netBias = (out - 0.5) * 2
	}
	a.mu.RUnlock()
	// stats фиксируем под блокировкой Analyzer: Rebuild может подменить указатель.
	// RegimeBias (24.10.2026) — затухающий по времени опыт (полураспад ~4 торговых
	// дня) с раздельным учётом по режиму рынка: убытки боковика не тащатся в
	// трендовый день, свежие сделки весят больше недельных.
	statBias := stats.RegimeBias(f.Ticker, f.Regime, time.Now())
	// статистика — «быстрый» сигнал, сеть — «медленный»; в сумме не выходим за ±1.
	return 0.7*statBias + 0.3*netBias
}

// NetEdge — «чистая» оценка нейросети для КОНКРЕТНОГО набора признаков входа
// (какие индикаторы, фильтры и какие из 10 стратегий сработали прямо сейчас), без
// подмешивания пер-тикерной статистики: (прогноз − 0.5)·2 ∈ [−1, 1], где
//
//	+1 — модель уверена, что подобные входы были прибыльны, −1 — убыточны,
//	0  — нейтрально (или модель ещё ничего не видела, nTr==0).
//
// Используется движком для риск-ориентированной аллокации: уверенные сетапы
// получают больше капитала, сомнительные — меньше (см. ModelFactor в Cycle).
func (a *Analyzer) NetEdge(f Features) float64 {
	if !a.Enabled() {
		return 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.nTr < minNetTrades {
		return 0
	}
	out := a.net.predict(a.vec(f))
	return (out - 0.5) * 2
}

// Learn добавляет одну закрытую сделку: обновляет статистику и делает один
// онлайн-шаг обучения сети.
func (a *Analyzer) Learn(t trades.Trade, f Features) {
	if !a.Enabled() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// Сначала строим вектор на момент ВХОДА: он не должен уже содержать результат
	// текущей сделки (иначе признаки «утекают» в обучение).
	x := a.vecUnlocked(f)
	a.stats.Learn(t)
	// Метка — нормализованная ВЕЛИЧИНА прибыли сделки (не только знак): сеть учится,
	// насколько «правильной» была рекомендация при данных индикаторах.
	a.net.trainOne(x, outcomeLabel(t.PnLPct), learnRate)
	a.nTr++
	if a.path != "" && a.nTr%saveEvery == 0 {
		_ = a.saveLocked()
	}
}

// Rebuild переучивает модель на полном списке сделок (фоновое «вспоминание»
// всей истории): пересчитывает статистику и прогоняет несколько эпох SGD.
func (a *Analyzer) Rebuild(tradesList []trades.Trade) {
	if !a.Enabled() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	// Сортируем сделки по времени входа и учим сеть только на прошлом: вектор
	// признака для сделки не должен включать ни её собственный исход, ни более
	// поздние сделки. Иначе Rebuild использует утечку данных и переоценивает
	// пригодность модели.
	// Старые файлы могли содержать дубли (например после повторного импорта):
	// одна и та же сделка не должна попадать в обучение несколько раз.
	seen := map[string]bool{}
	ordered := make([]trades.Trade, 0, len(tradesList))
	for _, t := range tradesList {
		if t.ID != "" {
			if seen[t.ID] {
				continue
			}
			seen[t.ID] = true
		}
		ordered = append(ordered, t)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		te, _ := time.Parse(time.RFC3339, ordered[i].EntryTime)
		je, _ := time.Parse(time.RFC3339, ordered[j].EntryTime)
		return te.Before(je)
	})
	// Дообучаем сеть на истории (эпохи), без сброса весов к нулю.
	for epoch := 0; epoch < rebuildEpochs; epoch++ {
		past := NewStats()
		for _, t := range ordered {
			// Признаки — индикаторы на момент входа (вектор Ind/Vol из сделки, день входа),
			// метка — нормализованная ВЕЛИЧИНА прибыли сделки. Прошлый опыт для этой
			// сделки не содержит ни её саму, ни будущие сделки.
			f := Features{Ticker: t.Ticker, Regime: t.Regime, Ind: t.Ind, Vol: t.Vol, IsShort: t.IsShort,
				Rvol: t.EntryRvol, DropPct: t.EntryDrop,
				TrendOK: t.EntryTrendOK, HTFOK: t.EntryHTFOK, HTFDown: t.EntryHTFDown,
				GatePeak: float64(t.EntryGatePeak), GateKnife: float64(t.EntryGateKnife), GateWall: float64(t.EntryGateWall),
				Strats: t.EntryStrats}
			if entry, err := time.Parse(time.RFC3339, t.EntryTime); err == nil {
				f.Weekday = entry.Weekday()
			}
			a.stats = past
			x := a.vecUnlocked(f)
			a.net.trainOne(x, outcomeLabel(t.PnLPct), learnRate)
			past.Learn(t)
		}
	}
	st := NewStats()
	for _, t := range ordered {
		st.Learn(t)
	}
	a.stats = st
	// Модель заново обучилась на полном списке tradesList, поэтому число
	// «просмотренных» сделок — ровно len(tradesList), а НЕ накопление: иначе при
	// каждом фоновом переобучении (каждые 5 мин) счётчик раздувался бы до сотен
	// тысяч, не отражая реального количества сделок.
	a.nTr = len(tradesList)
	if a.path != "" {
		_ = a.saveLocked()
	}
}

// ------------------------- самоанализ (для панели UI) -------------------------

// StatLine — строка статистики модели для панели «Машинное обучение и рекомендации»
// (глобально или по одному тикеру): что «выучила» нейросеть по этой бумаге.
type StatLine struct {
	Ticker  string  `json:"ticker,omitempty"`
	Count   int     `json:"count"`   // проанализировано сделок
	Wins    int     `json:"wins"`    // из них прибыльных
	WinRate float64 `json:"winRate"` // 0..1
	EV      float64 `json:"ev"`      // ожидаемая доходность сделки, процентных пунктов
	Bias    float64 `json:"bias"`    // смещение рекомендации в [-1,1] (положит. — усиливать)
}

// Info — снимок состояния модели для панели.
type Info struct {
	Enabled  bool       `json:"enabled"`  // включён ли анализатор
	Trades   int        `json:"trades"`   // сколько сделок модель «видела» суммарно
	Accuracy float64    `json:"accuracy"` // доля сделок, исход совпал с ожиданием модели (0..1)
	Global   StatLine   `json:"global"`   // сводная статистика по всем сделкам
	ByTicker []StatLine `json:"byTicker"` // по тикерам, по убыванию числа сделок
	Updated  time.Time  `json:"updated"`
}

// Info собирает снимок состояния модели. tradesList — полный список известных сделок
// (из хранилища); используется для оценки accuracy (самообучения) и панели.
func (a *Analyzer) Info(tradesList []trades.Trade) Info {
	if a == nil {
		return Info{}
	}
	a.mu.RLock()
	on := a.on
	n := a.nTr
	stats := a.stats
	global, byTick := stats.snapshot()
	a.mu.RUnlock()

	el := StatLine{Count: global.N, Wins: global.Wins, WinRate: global.winRate(), EV: global.evPct()}
	info := Info{Enabled: on, Trades: n, Global: el, Updated: time.Now(), Accuracy: a.Accuracy(tradesList)}
	rows := make([]StatLine, 0, len(byTick))
	for ticker, s := range byTick {
		if s.N == 0 {
			continue
		}
		rows = append(rows, StatLine{
			Ticker: ticker, Count: s.N, Wins: s.Wins, WinRate: s.winRate(), EV: s.evPct(),
			Bias: stats.Bias(ticker),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Count > rows[j].Count })
	info.ByTicker = rows
	return info
}

// Accuracy — доля закрытых сделок, чей фактический исход (прибыль/убыток) совпал
// с ожиданием модели (знаком EV по тикеру). Это мера того, верные ли рекомендации
// даёт нейросеть на практике, т.е. эффективность самообучения.
func (a *Analyzer) Accuracy(tradesList []trades.Trade) float64 {
	if a == nil || len(tradesList) == 0 {
		return 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	match, tot := 0, 0
	for _, t := range tradesList {
		s := a.stats.ByTickerUnlocked(t.Ticker)
		if s == nil {
			continue
		}
		// Leave-one-out: исключаем исход самой сделки из EV. Иначе Accuracy
		// проверяет подпись агрегата, в который этот результат уже добавлен.
		tickEV := s.evWithout(t)
		if tickEV == 0 {
			continue // недостаточно данных для честной оценки
		}
		tot++
		if (tickEV > 0) == t.Win {
			match++
		}
	}
	if tot == 0 {
		return 0
	}
	return float64(match) / float64(tot)
}

// vecUnlocked — построение вектора без захвата a.mu (вызывается под блокировкой);
// использует a.stats напрямую (без внутренней блокировки — уже удержана).
func (a *Analyzer) vecUnlocked(f Features) [NIn]float64 {
	var x [NIn]float64
	for i := 0; i < nInd && i < len(f.Ind); i++ {
		x[idxInd+i] = clamp(f.Ind[i], -1, 1)
	}
	x[idxVol] = clamp(f.Vol/10, 0, 3)
	switch f.Regime {
	case "тренд":
		x[idxRegime] = 1
	case "боковик":
		x[idxRegime+1] = 1
	case "волатильность":
		x[idxRegime+2] = 1
	}
	if wd := int(f.Weekday); wd >= 1 && wd <= 5 {
		x[idxWeekday+wd-1] = 1
	}
	_, g := a.stats.EVUnlocked(f.Ticker)
	x[idxGlobalEV] = clamp(g/2, -1, 1)
	x[idxWinRate] = a.stats.WinRateUnlocked(f.Ticker)
	if f.IsShort {
		x[idxIsShort] = 1
	}
	// Показатели-фильтры входа: RVOL и имнульс (нож) масштабируем, булевы → 0/1.
	x[idxRvol] = clamp(f.Rvol/3, 0, 1)      // RVOL ~норма 1, акцент 2..3+ → 0..1
	x[idxDrop] = clamp(f.DropPct/20, -1, 1) // имнульс ±20% → ±1
	x[idxTrendOK] = b2f(f.TrendOK)
	x[idxHTFOK] = b2f(f.HTFOK)
	x[idxHTFDown] = b2f(f.HTFDown)
	// Контекст защитных отклонений: счётчик окна → 0..1 (насыщение на 5).
	x[idxGatePeak] = clamp(f.GatePeak/5, 0, 1)
	x[idxGateKnife] = clamp(f.GateKnife/5, 0, 1)
	x[idxGateWall] = clamp(f.GateWall/5, 0, 1)
	for i := 0; i < nStrats && i < len(f.Strats); i++ {
		x[idxStrats+i] = clamp(f.Strats[i], -1, 1)
	}
	return x
}

// ------------------------- сохранение -------------------------

const (
	learnRate     = 0.05
	rebuildEpochs = 6    // эпох дообучения на всей истории (фоновое «вспоминание»)
	saveEvery     = 8    // сохраняться каждые N онлайн-сделок
	wd            = 1e-4 // L2-затухание весов (регуляризация против переобучения)
)

type persisted struct {
	Stats map[string]persistedStat `json:"stats"`
	Net   json.RawMessage          `json:"net"`
	NTr   int                      `json:"nTr"`
}

type persistedStat struct {
	N, Wins               int
	WinSum, LossSum       float64
	WinSumPct, LossSumPct float64
}

func (a *Analyzer) saveLocked() error {
	if a.path == "" {
		return nil
	}
	global, byTick := a.stats.snapshot()
	p := persisted{NTr: a.nTr, Stats: map[string]persistedStat{}}
	// элемент под ключом "" — глобальная статистика.
	ps := persistedStat{global.N, global.Wins, global.WinSum, global.LossSum, global.WinSumPct, global.LossSumPct}
	p.Stats[""] = ps
	for k, s := range byTick {
		p.Stats[k] = persistedStat{s.N, s.Wins, s.WinSum, s.LossSum, s.WinSumPct, s.LossSumPct}
	}
	netData, err := a.net.marshal()
	if err != nil {
		return err
	}
	p.Net = netData
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.path), 0o755); err != nil {
		return err
	}
	tmp := a.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.path)
}

func (a *Analyzer) load(data []byte) error {
	var p persisted
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if len(p.Net) > 0 {
		if err := a.net.unmarshal(p.Net); err != nil {
			return err
		}
	}
	a.nTr = p.NTr
	st := NewStats()
	for k, ps := range p.Stats {
		s := &stat{N: ps.N, Wins: ps.Wins, WinSum: ps.WinSum, LossSum: ps.LossSum,
			WinSumPct: ps.WinSumPct, LossSumPct: ps.LossSumPct}
		if k == "" {
			st.global = *s
		} else {
			cc := *s
			st.byTick[k] = &cc
		}
	}
	a.stats = st
	return nil
}

// b2f переводит булев признак в 0/1 для входа сети.
func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ------------------------- методы Stats без блокировки -------------------------

func (st *Stats) EVUnlocked(ticker string) (tickEV, globalEV float64) {
	if s := st.byTick[ticker]; s != nil {
		tickEV = s.evPct()
	}
	globalEV = st.global.evPct()
	return
}

func (st *Stats) WinRateUnlocked(ticker string) float64 {
	if s := st.byTick[ticker]; s != nil {
		return s.winRate()
	}
	return 0.5
}
