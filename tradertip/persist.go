package main

import (
	"bytes"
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
	return SaveSnapshotIfChanged(path, quotes, free, nil)
}

// SaveSnapshotIfChanged — то же, но запись выполняется ТОЛЬКО если содержимое
// снапшота изменилось с прошлой записи (last — кэш последних байт вызывающего; nil —
// писать всегда). Цикл пересчёта зовёт сохранение каждые --refresh секунд, а снапшот
// меняется только с ценами/индикаторами: ночью и в затишье это убирает десятки тысяч
// лишних записей в сутки. Штамп времени ставится в момент РЕАЛЬНОЙ записи (stamp-колбэк).
func SaveSnapshotIfChanged(path string, quotes []Quote, free float64, last *[]byte) error {
	if path == "" {
		return nil
	}
	build := func(stamp bool) interface{} {
		s := dashboardSnapshot{FreeCapital: free, Quotes: quotes}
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
	if path == "" {
		return nil
	}
	build := func(stamp bool) interface{} {
		st := s
		if stamp {
			st.SavedAt = time.Now()
		}
		return st
	}
	_, err := writeJSONIfChanged(path, build, last)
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
	// ProtectScaled — scale-out защиты поставлен (ProtectScale<1), остаток позиции
	// ведёт обычная механика. Переживает рестарт, как Scaled.
	ProtectScaled []string `json:"protectScaled,omitempty"`
	// ProactScaled — частичный выход по проактивному правилу S2 поставлен
	// (этап 3 ТЗ 13.10.2026); снимается при закрытии позиции.
	ProactScaled []string `json:"proactScaled,omitempty"`
	// ProactPeak — пик цены с момента входа для правила S2 (лонг max/шорт min).
	ProactPeak map[string]float64 `json:"proactPeak,omitempty"`
	// AgentOwned — тикеры, позиции по которым открыл ИИ-агент через /api/agent/*.
	// ВЛАДЕЛЕЦ обязан переживать рестарт: карта была только в памяти, после
	// рестарта движка агентские позиции становились «engine» — движок начинал
	// вести их сам и снимать агентские защиты («замена защитной продажи»
	// 22.10: тейк MTLR отменён без замены, позиция осталась без защиты).
	AgentOwned []string `json:"agentOwned,omitempty"`
	// ProactBranches — тикер → ID ветки плана, через которую открыта позиция
	// (живая интеграция контура «план сессии»): exit-правила ветки переживают рестарт.
	ProactBranches map[string]string    `json:"proactBranches,omitempty"`
	WinPeak        map[string]float64   `json:"winPeak,omitempty"`
	LastTrade      map[string]time.Time `json:"lastTrade,omitempty"`
	LastLoss       map[string]time.Time `json:"lastLoss,omitempty"`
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
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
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
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
