package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/risk"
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
	SavedAt     time.Time `json:"savedAt"`
	FreeCapital float64   `json:"freeCapital"`
	Quotes      []Quote   `json:"quotes"`
}

// SaveSnapshot атомарно пишет снапшот дашборда. При path == "" — no-op.
func SaveSnapshot(path string, quotes []Quote, free float64) error {
	if path == "" {
		return nil
	}
	return writeJSONAtomic(path, dashboardSnapshot{
		SavedAt:     time.Now(),
		FreeCapital: free,
		Quotes:      quotes,
	})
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
	Qty       int       `json:"qty"`
	Opened    int       `json:"opened"`
	Avg       float64   `json:"avg"`
	EntryTime time.Time `json:"entryTime,omitempty"`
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
}

// adaptiveStateJSON — сериализуемое состояние контура адаптивной обратной связи.
type adaptiveStateJSON struct {
	Day        time.Time                 `json:"day,omitempty"`
	LossStreak int                       `json:"lossStreak"`
	Wins       int                       `json:"wins"`
	Losses     int                       `json:"losses"`
	Tickers    map[string]tickerStatJSON `json:"tickers,omitempty"`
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
	ID       string    `json:"id"`
	Created  time.Time `json:"created"`
	Ticker   string    `json:"ticker"`
	IsBuy    bool      `json:"isBuy"`
	Short    bool      `json:"short,omitempty"`
	Cover    bool      `json:"cover,omitempty"`
	Shares   int       `json:"shares"`
	Price    float64   `json:"price"`
	Reason   string    `json:"reason,omitempty"`
	Filled   int       `json:"filled,omitempty"`
	Status   string    `json:"status"`
	Protect  bool      `json:"protect,omitempty"`
	Updated  time.Time `json:"updated,omitempty"`
	OrderID  string    `json:"orderId,omitempty"`
	ErrMsg   string    `json:"errMsg,omitempty"`
	Strategy string    `json:"strategy,omitempty"`
	Strats   []float64 `json:"strats,omitempty"`
}

// engineStateJSON — внутреннее состояние движка для восстановления после рестарта:
// открытые позиции (для realised P/L), скользящие стопы, статус каскадного тейка и
// контроля прибыли, cooldown по тикерам и статистика адаптации.
type engineStateJSON struct {
	SavedAt    time.Time                `json:"savedAt"`
	Ledger     map[string]ledgerPosJSON `json:"ledger,omitempty"`
	Stops      map[string]float64       `json:"stops,omitempty"`
	ShortStops map[string]float64       `json:"shortStops,omitempty"`
	EntryStops map[string]float64       `json:"entryStops,omitempty"`
	Scaled     []string                 `json:"scaled,omitempty"`
	WinPeak    map[string]float64       `json:"winPeak,omitempty"`
	LastTrade  map[string]time.Time     `json:"lastTrade,omitempty"`
	LastLoss   map[string]time.Time     `json:"lastLoss,omitempty"`
	Adaptive   *adaptiveStateJSON       `json:"adaptive,omitempty"`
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

// SaveEngineState атомарно пишет состояние движка. При path == "" — no-op.
func SaveEngineState(path string, s engineStateJSON) error {
	if path == "" {
		return nil
	}
	s.SavedAt = time.Now()
	return writeJSONAtomic(path, s)
}

// LoadEngineState читает ранее сохранённое состояние движка. Отсутствие файла не
// считается ошибкой (возвращает nil, nil).
func LoadEngineState(path string) (*engineStateJSON, error) {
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
	var s engineStateJSON
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// writeJSONAtomic пишет JSON-значение атомарно (временный файл + rename), создавая
// каталог при необходимости.
func writeJSONAtomic(path string, v interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
