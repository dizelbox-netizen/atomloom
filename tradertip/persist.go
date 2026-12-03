package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// ── Персистентность промежуточных расчётов ─────────────────────────────────────
// Программа сохраняет на диск промежуточные значения (снапшот дашборда и внутреннее
// состояние движка), чтобы переживать рестарт без потери информации: котировки,
// баллы, индикаторы и рекомендации восстанавливаются мгновенно, а расчёт realised
// P/L, скользящие стопы и статистика адаптации продолжаются с того же места.

// dashboardSnapshot — снапшот последнего пересчёта дашборда: по каждой бумаге цена,
// балл, сигнал, индикаторы, стоп/тейк, режим и т.д. (полный набор полей Quote) плюс
// свободный капитал. Позволяет сразу показать карту рынка после рестарта, пока MOEX
// ещё не вернул свечи заново.
type dashboardSnapshot struct {
	SavedAt            time.Time                    `json:"savedAt"`
	FreeCapital        float64                      `json:"freeCapital"`
	Quotes             []Quote                      `json:"quotes"`
	MapPrices          map[string]marketMapPrice    `json:"mapPrices,omitempty"`
	MarketCalculations map[string]marketCalculation `json:"marketCalculations,omitempty"`
}

// SaveSnapshot атомарно пишет снапшот дашборда. При path == "" — no-op.
func SaveSnapshot(path string, quotes []Quote, free float64) error {
	return SaveSnapshotIfChanged(path, quotes, free, nil)
}

// SaveSnapshotIfChanged — то же, но запись выполняется ТОЛЬКО если содержимое
// снапшота изменилось с прошлой записи (last — кэш последних байт вызывающего; nil —
// писать всегда). Цикл пересчёта зовёт сохранение каждые --refresh секунд, а снапшот
// меняется только с ценами/индикаторами: ночью и в затишье это убирает десятки тысяч
// лишних записей в сутки. Штамп времени ставится в момент РЕАЛЬНОЙ записи (stamp-колбэк).
func SaveSnapshotIfChanged(path string, quotes []Quote, free float64, last *[]byte) error {
	return saveDashboardSnapshot(path, dashboardSnapshot{FreeCapital: free, Quotes: quotes}, last)
}

func saveDashboardSnapshot(path string, snapshot dashboardSnapshot, last *[]byte) error {
	if path == "" {
		return nil
	}
	build := func(stamp bool) interface{} {
		s := snapshot
		if stamp {
			s.SavedAt = time.Now()
		}
		return s
	}
	_, err := writeJSONIfChanged(path, build, last)
	return err
}

// SaveEngineState атомарно пишет состояние движка. При path == "" — no-op.
func SaveEngineState(path string, s engineStateJSON) error {
	return SaveEngineStateIfChanged(path, s, nil)
}

// SaveEngineStateIfChanged — запись только при изменении состояния (см.
// SaveSnapshotIfChanged): состояние движка меняется редко (заявки/позиции/стопы),
// а saveState зовётся каждый цикл. Штамп времени ставится в момент реальной записи.
func SaveEngineStateIfChanged(path string, s engineStateJSON, last *[]byte) error {
	return saveEngineStateIfChanged(path, s, last, false)
}

func saveEngineStateIfChanged(path string, s engineStateJSON, last *[]byte, ownerModeRelease bool) error {
	if path == "" {
		return nil
	}
	if err := checkEngineStateVersion(s.AccountingVersion); err != nil {
		return err
	}
	if err := validateAccountingSafetyState(s.AccountingSafety); err != nil {
		return err
	}
	if err := validateExecutionControlState(s.ExecutionControl); err != nil {
		return err
	}
	if err := validatePilotQuota(s.PilotQuota); err != nil {
		return err
	}
	if !validSubmissionReceipts(&s) {
		return fmt.Errorf("invalid checkpointed submission receipts")
	}
	// An older writer cannot safely interpret newer financial semantics.
	// Preserve that file even when its own in-memory state/cache is valid.
	previous, err := LoadEngineState(path)
	if err != nil {
		return err
	}
	if previous != nil {
		if err := checkPilotQuotaTransition(previous.PilotQuota, s.PilotQuota); err != nil {
			return err
		}
		if previous.AccountingVersion >= 3 && s.AccountingVersion < 3 {
			return fmt.Errorf("cannot downgrade native accounting checkpoint origin contract")
		}
		if err := checkExecutionControlChange(previous.ExecutionControl, s.ExecutionControl, ownerModeRelease); err != nil {
			return err
		}
		if err := checkAccountingSafetyNotWeakened(previous.AccountingSafety, s.AccountingSafety); err != nil {
			// The general writer still cannot remove restrictions. Only a typed,
			// durable resolution in both exact source boundaries permits this
			// narrow transition.
			if resolutionErr := checkAccountingResolutionCheckpoint(path, previous, &s); resolutionErr != nil {
				return fmt.Errorf("%w: %v", err, resolutionErr)
			}
		}
		if err := checkAccountingOriginNotWeakened(previous.AccountingOrigin, s.AccountingOrigin); err != nil {
			return err
		}
	}
	if s.ExecutionControl != nil && s.AccountingVersion != 3 {
		return fmt.Errorf("execution control requires a native accounting checkpoint")
	}
	if err := validateAccountingCheckpointOrigin(&s); err != nil {
		return err
	}
	build := func(stamp bool) interface{} {
		st := s
		if stamp {
			st.SavedAt = time.Now()
		}
		return st
	}
	_, err = writeJSONIfChanged(path, build, last)
	return err
}

// LoadSnapshot читает ранее сохранённый снапшот дашборда. Отсутствие файла не
// считается ошибкой (возвращает nil, nil).
func LoadSnapshot(path string) (*dashboardSnapshot, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var s dashboardSnapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ledgerPosJSON — сериализуемая копия средневзвешенной позиции движка.
type ledgerPosJSON struct {
	CashFlow             *trades.LifecycleCash    `json:"cashFlow,omitempty"`
	InitialRisk          *trades.InitialRiskBasis `json:"initialRisk,omitempty"`
	ProactExit           *proactive.EntryExit     `json:"proactExit,omitempty"`
	EntryDecision        *trades.EntryDecision    `json:"entryDecision,omitempty"`
	EntryDecisionIssue   string                   `json:"entryDecisionIssue,omitempty"`
	EntryPolicyID        string                   `json:"entryPolicyId,omitempty"`
	EntryPolicyContextID string                   `json:"entryPolicyContextId,omitempty"`
	EntryVwap            float64                  `json:"entryVwap,omitempty"`
	EntryVwapPct         float64                  `json:"entryVwapPct,omitempty"`
	EntryBreadthOK       bool                     `json:"entryBreadthOK,omitempty"`
	CommissionEstimated  bool                     `json:"commissionEstimated,omitempty"`
	EntryCaptured        bool                     `json:"entryCaptured,omitempty"`
	EntryTurnover        float64                  `json:"entryTurnover,omitempty"`
	EntryBreadth         float64                  `json:"entryBreadth,omitempty"`
	EntryTuneVer         string                   `json:"entryTuneVer,omitempty"`
	Qty                  int                      `json:"qty"`
	Opened               int                      `json:"opened"`
	Avg                  float64                  `json:"avg"`
	SizingStop           float64                  `json:"sizingStop,omitempty"`
	EntryTime            time.Time                `json:"entryTime,omitempty"`
	// Время последней догруппы: time-stop отсчитывает срок от неё (переживает рестарт;
	// в старых файлах отсутствует — нулевое, значит действует entryTime).
	LastAdd  time.Time `json:"lastAdd,omitempty"`
	Realized float64   `json:"realized"`
	// Комиссии уже понесенных филлов обязательны для корректного P/L после рестарта.
	Commission  float64   `json:"commission,omitempty"`
	EntryInd    []float64 `json:"entryInd,omitempty"`
	EntryVol    float64   `json:"entryVol,omitempty"`
	EntryRegime string    `json:"entryRegime,omitempty"`
	// Показатели-фильтры на момент входа (см. trades.Trade) — переживают рестарт.
	EntryRvol    float64 `json:"entryRvol,omitempty"`
	EntryDrop    float64 `json:"entryDrop,omitempty"`
	EntryTrendOK bool    `json:"entryTrendOK,omitempty"`
	EntryHTFOK   bool    `json:"entryHTFOK,omitempty"`
	EntryHTFDown bool    `json:"entryHTFDown,omitempty"`
	// Контекст защитных отклонений на входе (признаки модели; переживают рестарт).
	EntryGatePeak  int `json:"entryGatePeak,omitempty"`
	EntryGateKnife int `json:"entryGateKnife,omitempty"`
	EntryGateWall  int `json:"entryGateWall,omitempty"`
	// Сработавшая стратегия и вектор сил нужны модели после позднего закрытия.
	EntryStrats []float64 `json:"entryStrats,omitempty"`
	EntryStrat  string    `json:"entryStrat,omitempty"`
	// Ветка проактивного контура «план сессии», через которую открыта позиция,
	// и множитель размера контура (живая интеграция 14.10.2026): exit-правила
	// ветки применяются и после рестарта.
	ProactBranch string  `json:"proactBranch,omitempty"`
	ProactMul    float64 `json:"proactMul,omitempty"`
	// Атрибуция входов (кто и по какой стратегии наращивал позицию): после рестарта
	// портфель продолжает показывать «Купили: …» (30.10.2026).
	Buyers []entryStampJSON `json:"buyers,omitempty"`
}

// entryStampJSON — сериализуемая копия атрибуции входа (engine_ledger.entryStamp).
type entryStampJSON struct {
	Who   string    `json:"who"`             // ИИ-агент | владелец | движок
	Strat string    `json:"strat,omitempty"` // имя стратегии входа (пусто — агент/ручной вход)
	Qty   int       `json:"qty"`
	At    time.Time `json:"at"`
}

// adaptiveStateJSON — сериализуемое состояние контура адаптивной обратной связи.
type adaptiveStateJSON struct {
	FeedbackVersion  int                       `json:"feedbackVersion,omitempty"`
	TickerResets     map[string]time.Time      `json:"tickerResets,omitempty"`
	AdmissionVersion int                       `json:"admissionVersion,omitempty"`
	History          []trades.Trade            `json:"history,omitempty"`
	NeedsRebuild     bool                      `json:"needsRebuild,omitempty"`
	Day              time.Time                 `json:"day,omitempty"`
	LossStreak       int                       `json:"lossStreak"`
	Wins             int                       `json:"wins"`
	Losses           int                       `json:"losses"`
	Tickers          map[string]tickerStatJSON `json:"tickers,omitempty"`
}

// tickerStatJSON — сериализуемая статистика по тикеру в контуре адаптации.
type tickerStatJSON struct {
	N    int     `json:"n"`
	Wins int     `json:"wins"`
	Pnl  float64 `json:"pnl"`
}

// pendingOrderJSON — сериализуемая копия рабочей заявки движка (PendingOrder).
// Поля Strategy/Strats у PendingOrder имеют json:"-" (исключены из веб-API), здесь
// они нужны: заявка, исполнившаяся после рестарта, должна сохранить в записи сделки
// сработавшую стратегию — это признак модели.
type pendingOrderJSON struct {
	PilotFlags           pilotEntryFlags       `json:"pilotFlags,omitempty"`
	StatusReadPending    bool                  `json:"statusReadPending,omitempty"`
	CycleID              string                `json:"cycleId,omitempty"`
	DecisionActionID     string                `json:"decisionActionId,omitempty"`
	ProactMCID           string                `json:"proactMcId,omitempty"`
	ProactExit           *proactive.EntryExit  `json:"proactExit,omitempty"`
	Trial                bool                  `json:"trial,omitempty"`
	EntryDecision        *trades.EntryDecision `json:"entryDecision,omitempty"`
	PolicyID             string                `json:"policyId,omitempty"`
	PolicyContextID      string                `json:"policyContextId,omitempty"`
	PortfolioSelectionID string                `json:"portfolioSelectionId,omitempty"`
	ExitIntentID         string                `json:"exitIntentId,omitempty"`
	PositionLifeID       string                `json:"positionLifeId,omitempty"`
	ExecutionType        string                `json:"executionType,omitempty"`
	ID                   string                `json:"id"`
	Created              time.Time             `json:"created"`
	Ticker               string                `json:"ticker"`
	IsBuy                bool                  `json:"isBuy"`
	Short                bool                  `json:"short,omitempty"`
	Cover                bool                  `json:"cover,omitempty"`
	Shares               int                   `json:"shares"`
	Price                float64               `json:"price"`
	StopDist             float64               `json:"stopDist,omitempty"`
	Reason               string                `json:"reason,omitempty"`
	Filled               int                   `json:"filled,omitempty"`
	FilledNotional       float64               `json:"filledNotional,omitempty"`
	FilledCommission     float64               `json:"filledCommission,omitempty"`
	FeeSource            string                `json:"feeSource,omitempty"`
	Status               string                `json:"status"`
	Protect              bool                  `json:"protect,omitempty"`
	Updated              time.Time             `json:"updated,omitempty"`
	OrderID              string                `json:"orderId,omitempty"`
	ErrMsg               string                `json:"errMsg,omitempty"`
	Strategy             string                `json:"strategy,omitempty"`
	Strats               []float64             `json:"strats,omitempty"`
	ProactBranch         string                `json:"proactBranch,omitempty"`
	ProactMul            float64               `json:"proactMul,omitempty"`
}

// engineStateJSON — внутреннее состояние движка для восстановления после рестарта:
// открытые позиции (для realised P/L), скользящие стопы, статус каскадного тейка и
// контроля прибыли, cooldown по тикерам и статистика адаптации.
type engineStateJSON struct {
	PilotQuota         *pilotQuotaState                  `json:"pilotQuota,omitempty"`
	ExecutionControl   *executionControlState            `json:"executionControl,omitempty"`
	AccountingOrigin   *accountingCheckpointOrigin       `json:"accountingOrigin,omitempty"`
	AccountingSafety   *accountingSafetyState            `json:"accountingSafety,omitempty"`
	ProactiveBudget    *proactive.BudgetState            `json:"proactiveBudget,omitempty"`
	AdaptiveRequired   bool                              `json:"adaptiveRequired,omitempty"`
	ExitContinuations  map[string]exitContinuation       `json:"exitContinuations,omitempty"`
	EntryQuota         *entryQuotaState                  `json:"entryQuota,omitempty"`
	FillJournal        *fillJournalCursor                `json:"fillJournal,omitempty"`
	SubmissionReceipts map[string]checkpointedSubmission `json:"submissionReceipts,omitempty"`

	AccountingVersion int                      `json:"accountingVersion,omitempty"`
	ClosedOutbox      []trades.Trade           `json:"closedOutbox,omitempty"`
	SavedAt           time.Time                `json:"savedAt"`
	Ledger            map[string]ledgerPosJSON `json:"ledger,omitempty"`
	Stops             map[string]float64       `json:"stops,omitempty"`
	ShortStops        map[string]float64       `json:"shortStops,omitempty"`
	EntryStops        map[string]float64       `json:"entryStops,omitempty"`
	Scaled            []string                 `json:"scaled,omitempty"`
	// ProtectScaled — scale-out защиты поставлен (ProtectScale<1), остаток позиции
	// ведёт обычная механика. Переживает рестарт, как Scaled.
	ProtectScaled []string `json:"protectScaled,omitempty"`
	// ProactScaled — частичный выход по проактивному правилу S2 поставлен
	// (этап 3 ТЗ 13.10.2026); снимается при закрытии позиции.
	ProactScaled []string `json:"proactScaled,omitempty"`
	// ProactPeak — пик цены с момента входа для правила S2 (лонг max/шорт min).
	ProactPeak map[string]float64 `json:"proactPeak,omitempty"`
	// AgentOwned preserves entry attribution, never a risk exemption.
	AgentOwned []string `json:"agentOwned,omitempty"`
	// Optional agent conditions supplement independent protections, bound to an entry.
	AgentProtects map[string]agentProtect `json:"agentProtects,omitempty"`
	// ProactBranches — тикер → ID ветки плана, через которую открыта позиция
	// (живая интеграция контура «план сессии»): exit-правила ветки переживают рестарт.
	ProactBranches map[string]string    `json:"proactBranches,omitempty"`
	WinPeak        map[string]float64   `json:"winPeak,omitempty"`
	LastTrade      map[string]time.Time `json:"lastTrade,omitempty"`
	LastLoss       map[string]time.Time `json:"lastLoss,omitempty"`
	LastLossPrice  map[string]float64   `json:"lastLossPrice,omitempty"`
	DayLosers      int                  `json:"dayLosers,omitempty"`
	DayLosersDay   string               `json:"dayLosersDay,omitempty"`
	Adaptive       *adaptiveStateJSON   `json:"adaptive,omitempty"`
	// Рабочие заявки («в работе»/«частично исполнена») переживают рестарт вместе
	// с признаком Protect: иначе защитная продажа после рестарта подбиралась
	// синхронизацией с брокера как ОБЫЧНАЯ продажа, числилась «покрывающей
	// позицию» и глотала реальные выходы (AKRN 30.09: стоп-лосс блокировался
	// весь день → сделка закрылась на гэпе открытия с −3% вместо −1…−2%).
	Pending []pendingOrderJSON `json:"pending,omitempty"`
	// Дневное состояние рискового движка переживает рестарт: иначе просадка до
	// рестарта «забывалась», и робот мог продолжить входы в тот же день.
	RiskState *risk.State `json:"riskState,omitempty"`
}

// SaveEngineState атомарно пишет состояние движка (см. SaveEngineStateIfChanged).
// При path == "" — no-op.

// LoadEngineState читает ранее сохранённое состояние движка. Отсутствие файла не
// считается ошибкой (возвращает nil, nil).
func LoadEngineState(path string) (*engineStateJSON, error) {
	if path == "" {
		return nil, nil
	}
	data, err := readEngineCheckpoint(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return decodeEngineCheckpoint(data)
}

// writeJSONAtomic пишет JSON-значение атомарно (временный файл + rename), создавая
// каталог при необходимости. Формат с отступами — для файлов, пишущихся редко
// (портфель, дневные сделки, отчёты): их удобно править глазами.
func writeJSONAtomic(path string, v interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return durablefile.Write(path, data, 0600)
}

// writeJSONIfChanged — атомарная запись КОМПАКТНОГО JSON только при изменении
// содержимого относительно прошлой записи (*last). Компактный формат — для горячих
// файлов (пишутся каждый цикл): ~2× меньше байт и заметно дешевле MarshalIndent.
// build(stamp) собирает payload; сравнение идёт по сборке со stamp=false (все штампы
// времени нулевые, иначе байты всегда разные), запись — со stamp=true. Возвращает
// changed (false — содержимое не изменилось, запись не выполнялась).
func writeJSONIfChanged(path string, build func(stamp bool) interface{}, last *[]byte) (bool, error) {
	data, err := json.Marshal(build(false))
	if err != nil {
		return false, err
	}
	if last != nil && *last != nil && bytes.Equal(*last, data) {
		return false, nil
	}
	out, err := json.Marshal(build(true))
	if err != nil {
		return false, err
	}
	if err := writeJSONBytes(path, out); err != nil {
		return false, err
	}
	if last != nil {
		cp := make([]byte, len(data))
		copy(cp, data)
		*last = cp
	}
	return true, nil
}

// writeJSONBytes — атомарная запись готовых байтов (временный файл + rename).
func writeJSONBytes(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return durablefile.Write(path, data, 0600)
}
