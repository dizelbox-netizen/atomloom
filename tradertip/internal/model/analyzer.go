// Пакет model — самообучаемый анализатор исторических сделок. Гибрид двух
// моделей: лёгкой статистики по тикерам (быстрая оценка ожидаемого профита) и
// небольшой нейросети (MLP), которая по признакам сделки, зафиксированным на момент
// входа (балл, волатильность, режим рынка, день недели), предсказывает
// нормализованный ОЖИДАЕМЫЙ ИСХОД сделки (величину прибыли, а не только её знак).
// Анализатор обучается в исследовательском контуре. Исполнитель получает отдельный
// неизменяемый снимок; обучение само по себе не является выпуском торговой версии.
package model

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"reflect"
	"sort"
	"sync"
	"time"

	"tradertip/internal/durablefile"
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
	mu               sync.RWMutex
	stats            *Stats
	net              *mlp
	path             string // файл сохранения (data/model.json); "" — не сохранять
	nTr              int    // сколько сделок «видела» модель
	on               bool
	history          []trades.Trade // accepted source records; also restore regime statistics
	training         TrainingReport
	needsRebuild     bool
	stateReason      string
	persistenceError string
	rebuildRequests  chan struct{} // coalesced notifications; records remain in the financial store
}

// NewAnalyzer создаёт пустой анализатор. path — файл для сохранения ("" — без
// персистенции). При наличии файла модель загружается; если файл модели
// несовместим (например, старая размерность весов после изменения набора
// индикаторов), рекомендации нейтральны до полного Rebuild. Загрузка не
// перезаписывает несовместимый файл и не принимает его старые веса.
func NewAnalyzer(path string) (*Analyzer, error) {
	a := &Analyzer{stats: NewStats(), net: newMLP(), path: path, on: true, training: TrainingReport{Excluded: map[string]int{}}, rebuildRequests: make(chan struct{}, 1)}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if lerr := a.load(data); lerr != nil {
				// Несовместимая/повреждённая модель: сбрасываем к чистому состоянию.
				log.Print("model: сброс модели (несовместимый файл): ", lerr)
				a.net = newMLP()
				a.nTr = 0
				a.stats = NewStats()
				a.needsRebuild = true
				a.stateReason = "incompatible_checkpoint"
			}
		} else if !os.IsNotExist(err) {
			a.needsRebuild = true
			a.stateReason = "checkpoint_read_error"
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
	idxGlobalEV = nInd + 9  // x[23] — reserved, always 0 in schema 2
	idxWinRate  = nInd + 10 // x[24] — reserved, always 0 in schema 2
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

// vec encodes only the saved entry snapshot. No mutable outcome statistics
// participate, so inference, online learning and rebuild use the same mapping.
func (a *Analyzer) vec(f Features) [NIn]float64 {
	return featureVector(f)
}

func featureVector(f Features) [NIn]float64 {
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
	// Former EV / win-rate slots stay zero; legacy weights require a rebuild.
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
	return a.BiasAt(f, time.Now())
}

// BiasAt makes the observation time explicit for reproducible research. It is
// still a mutable research view; execution must use InferenceSnapshot instead.
func (a *Analyzer) BiasAt(f Features, now time.Time) float64 {
	if !a.Enabled() || !finiteFeatures(f) {
		return 0
	}
	a.mu.RLock()
	// Модель ничего ещё не видела — случайные веса сети не должны влиять.
	if a.nTr == 0 || a.needsRebuild {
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
	statBias := stats.RegimeBias(f.Ticker, f.Regime, now)
	// статистика — «быстрый» сигнал, сеть — «медленный»; в сумме не выходим за ±1.
	return 0.7*statBias + 0.3*netBias
}

// RequestRebuild never waits for training, the analyzer mutex or checkpoint I/O.
// It carries no trade data: the worker rereads the persisted account journal.
// Coalescing notifications therefore cannot discard a financial observation.
func (a *Analyzer) RequestRebuild() {
	if a == nil {
		return
	}
	select {
	case a.rebuildRequests <- struct{}{}:
	default:
	}
}

// RebuildRequests is consumed only by the account-scoped research worker.
func (a *Analyzer) RebuildRequests() <-chan struct{} {
	if a == nil {
		return nil
	}
	return a.rebuildRequests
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
	if !a.Enabled() || !finiteFeatures(f) {
		return 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.nTr < minNetTrades || a.needsRebuild {
		return 0
	}
	out := a.net.predict(a.vec(f))
	return (out - 0.5) * 2
}

// Learn accepts only persisted entry features. The feature argument remains for
// interface compatibility; a mismatched caller snapshot is rejected explicitly.
func (a *Analyzer) Learn(t trades.Trade, f Features) {
	if !a.Enabled() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.training.InputRecords++
	now := time.Now()
	reason := "outcome_not_available"
	if exit, err := time.Parse(time.RFC3339Nano, t.ExitTime); err != nil || !exit.After(now) {
		reason = trainingExclusion(t, now)
	}
	if a.needsRebuild && reason != "outcome_not_available" {
		reason = "rebuild_required"
	}
	if reason == "" && (!finiteFeatures(f) || f.Ticker != t.Ticker || a.vec(f) != a.vec(FeaturesFromTrade(t))) {
		reason = "entry_features_mismatch"
	}
	for _, old := range a.history {
		if reason == "outcome_not_available" {
			break
		}
		if old.ID != t.ID {
			if old.CashFlow != nil && t.CashFlow != nil && old.CashFlow.Digest == t.CashFlow.Digest {
				reason = "conflicting_execution_source"
				a.needsRebuild, a.stateReason = true, reason
				break
			}
			continue
		}
		if reflect.DeepEqual(old, t) {
			reason = "duplicate"
		} else {
			reason = "conflicting_identity"
			a.needsRebuild = true
			a.stateReason = reason
		}
		break
	}
	if reason != "" {
		a.training.Excluded[reason]++
		if (reason == "conflicting_identity" || reason == "conflicting_execution_source") && a.path != "" {
			a.persistLocked() // keep the hold across restart
		}
		return
	}
	x := a.vec(FeaturesFromTrade(t))
	a.stats.Learn(t)
	a.net.trainOne(x, outcomeLabel(t.PnLPct), learnRate)
	a.history = append(a.history, copyTrade(t))
	a.nTr++
	a.training.Accepted = a.nTr
	canonical, _ := prepareDataset(a.history, time.Now())
	a.training.DatasetSHA256 = datasetDigest(canonical)
	if a.path != "" && a.nTr%saveEvery == 0 {
		a.persistLocked()
	}
}

// Rebuild starts from fixed weights and a validated, deterministically ordered
// dataset. It trains on entry snapshots and closed labels; this is fitting, not
// an out-of-sample performance evaluation or permission to deploy the model.
func (a *Analyzer) Rebuild(tradesList []trades.Trade) {
	if !a.Enabled() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ordered, report := prepareDataset(tradesList, time.Now())
	a.net = newMLP()
	for epoch := 0; epoch < rebuildEpochs; epoch++ {
		for _, t := range ordered {
			x := a.vec(FeaturesFromTrade(t))
			a.net.trainOne(x, outcomeLabel(t.PnLPct), learnRate)
		}
	}
	a.stats = NewStats()
	for _, t := range ordered {
		a.stats.Learn(t)
	}
	a.history, a.training = ordered, report
	a.nTr = len(ordered)
	a.needsRebuild, a.stateReason = false, ""
	if a.path != "" {
		a.persistLocked()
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
	TrainingPolicyVersion int            `json:"trainingPolicyVersion"`
	FeatureSchemaVersion  int            `json:"featureSchemaVersion"`
	Training              TrainingReport `json:"training"`
	NeedsRebuild          bool           `json:"needsRebuild"`
	StateReason           string         `json:"stateReason,omitempty"`
	PersistenceError      string         `json:"persistenceError,omitempty"`
	AccuracyKind          string         `json:"accuracyKind"` // retrospective statistic, not forecast validation
	AccuracySampleCount   int            `json:"accuracySampleCount"`
	Enabled               bool           `json:"enabled"`  // включён ли анализатор
	Trades                int            `json:"trades"`   // сколько сделок модель «видела» суммарно
	Accuracy              float64        `json:"accuracy"` // доля сделок, исход совпал с ожиданием модели (0..1)
	Global                StatLine       `json:"global"`   // сводная статистика по всем сделкам
	ByTicker              []StatLine     `json:"byTicker"` // по тикерам, по убыванию числа сделок
	Updated               time.Time      `json:"updated"`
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
	report := a.training.clone()
	needsRebuild, stateReason, persistenceError := a.needsRebuild, a.stateReason, a.persistenceError
	stats := a.stats
	global, byTick := stats.snapshot()
	a.mu.RUnlock()

	el := StatLine{Count: global.N, Wins: global.Wins, WinRate: global.winRate(), EV: global.evPct()}
	accuracy, sampleCount := a.retrospectiveAccuracy(tradesList)
	info := Info{FeatureSchemaVersion: featureSchemaVersion, TrainingPolicyVersion: trainingPolicyVersion, Training: report, NeedsRebuild: needsRebuild, StateReason: stateReason, PersistenceError: persistenceError, AccuracyKind: "retrospective_leave_one_out_statistics", AccuracySampleCount: sampleCount, Enabled: on, Trades: n, Global: el, Updated: time.Now(), Accuracy: accuracy}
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

// Accuracy is a retrospective leave-one-out statistic. Other records may be
// later than the evaluated trade; this is not out-of-sample forecast accuracy.
func (a *Analyzer) Accuracy(tradesList []trades.Trade) float64 {
	value, _ := a.retrospectiveAccuracy(tradesList)
	return value
}

func (a *Analyzer) retrospectiveAccuracy(tradesList []trades.Trade) (float64, int) {
	if a == nil || len(tradesList) == 0 {
		return 0, 0
	}
	eligible, _ := prepareDataset(tradesList, time.Now())
	stats := NewStats()
	for _, tr := range eligible {
		stats.Learn(tr)
	}
	match, tot := 0, 0
	for _, t := range eligible {
		s := stats.ByTickerUnlocked(t.Ticker)
		tickEV := s.evWithout(t)
		if tickEV == 0 || t.PnL == 0 {
			continue
		}
		tot++
		if (tickEV > 0) == (t.PnL > 0) {
			match++
		}
	}
	if tot == 0 {
		return 0, 0
	}
	return float64(match) / float64(tot), tot
}

// vecUnlocked shares the exact same pure mapping as inference.
func (a *Analyzer) vecUnlocked(f Features) [NIn]float64 { return a.vec(f) }

// ------------------------- сохранение -------------------------

const (
	learnRate     = 0.05
	rebuildEpochs = 6    // эпох дообучения на всей истории (фоновое «вспоминание»)
	saveEvery     = 8    // сохраняться каждые N онлайн-сделок
	wd            = 1e-4 // L2-затухание весов (регуляризация против переобучения)
)

type persisted struct {
	TrainingPolicyVersion int             `json:"trainingPolicyVersion"`
	FeatureSchemaVersion  int             `json:"featureSchemaVersion"`
	Net                   json.RawMessage `json:"net"`
	NTr                   int             `json:"nTr"`
	History               []trades.Trade  `json:"history"`
	Training              TrainingReport  `json:"training"`
	NeedsRebuild          bool            `json:"needsRebuild,omitempty"`
	StateReason           string          `json:"stateReason,omitempty"`
}

func (a *Analyzer) persistLocked() {
	if err := a.saveLocked(); err != nil {
		a.persistenceError = "checkpoint_write_failed"
		log.Print("model: checkpoint write failed")
	} else {
		a.persistenceError = ""
	}
}

func (a *Analyzer) saveLocked() error {
	if a.path == "" {
		return nil
	}
	netData, err := a.net.marshal()
	if err != nil {
		return err
	}
	p := persisted{FeatureSchemaVersion: featureSchemaVersion, TrainingPolicyVersion: trainingPolicyVersion, NTr: a.nTr,
		Net: netData, History: a.history, Training: a.training,
		NeedsRebuild: a.needsRebuild, StateReason: a.stateReason}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return durablefile.Write(a.path, data, 0600)
}

func (a *Analyzer) load(data []byte) error {
	return a.loadAt(data, time.Now())
}

func (a *Analyzer) loadAt(data []byte, at time.Time) error {
	var p persisted
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if p.FeatureSchemaVersion != featureSchemaVersion {
		return fmt.Errorf("feature schema %d requires a rebuild from entry snapshots", p.FeatureSchemaVersion)
	}
	if p.TrainingPolicyVersion != trainingPolicyVersion {
		return fmt.Errorf("training policy %d requires a rebuild from original decisions and broker-reported costs", p.TrainingPolicyVersion)
	}
	ordered, report := prepareDataset(p.History, at)
	if report.Accepted != p.NTr || len(p.History) != p.NTr || report.DatasetSHA256 != p.Training.DatasetSHA256 || p.Training.Accepted != p.NTr {
		return fmt.Errorf("checkpoint training dataset mismatch")
	}
	remaining := p.Training.InputRecords - p.Training.Accepted
	if remaining < 0 {
		return fmt.Errorf("invalid training counters")
	}
	for _, n := range p.Training.Excluded {
		if n < 0 || n > remaining {
			return fmt.Errorf("invalid exclusion counters")
		}
		remaining -= n
	}
	if remaining != 0 {
		return fmt.Errorf("inconsistent training counters")
	}
	if len(p.Net) == 0 {
		return fmt.Errorf("missing network weights")
	}
	net := newMLP()
	if err := net.unmarshal(p.Net); err != nil {
		return err
	}
	st := NewStats()
	for _, tr := range ordered {
		st.Learn(tr)
	}
	a.net, a.stats, a.nTr = net, st, p.NTr
	a.history, a.training = ordered, p.Training.clone()
	a.needsRebuild, a.stateReason = p.NeedsRebuild, p.StateReason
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
