package aistrat

import (
	"fmt"
	"time"
)

// Bar — один 5-минутный бар (OHLCV + время открытия). High/Low/Close/Volume
// API-совместимы со strategy.Candle (см. internal/strategy/candles.go).
type Bar struct {
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

// ToStrategy перегоняет бар в свечу набора стратегий (чтобы вызвать те же функции
// индикаторов, что использует система, — без дублирования вычислений).
func (b Bar) ToStrategy() struct{ High, Low, Close, Volume float64 } {
	return struct{ High, Low, Close, Volume float64 }{
		High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume,
	}
}

// StrategyOut — выход одной существующей стратегии на текущем баре.
type StrategyOut struct {
	Name   string  `json:"name"`
	Signal string  `json:"signal"` // Buy / Sell / Hold / none
	Score  float64 `json:"score"`  // сила сигнала [-1,1]
	Fired  bool    `json:"fired"`
}

// BarRecord — полная запись одного бара одного тикера (Блок 1): OHLCV + 14
// индикаторов + выходы всех стратегий. Собирается DataRecorder'ом и является
// основой как для хранения, так и для признаков модели.
type BarRecord struct {
	Ticker string        `json:"ticker"`
	Bar    Bar           `json:"bar"`
	Ind    []float64     `json:"ind"`    // 14 индикаторов, порядок см. indicatorOrder()
	IndN   []string      `json:"indN"`   // имена индикаторов (для отчётов/UI)
	Strats []StrategyOut `json:"strats"` // выходы всех стратегий
	// KnifeLows — число нисходящих минимумов (падений «падающего ножа») в окне бара:
	// новый признак модели, чтобы она НЕ обучалась ловить первое падение, а входила
	// только после набора минимумов (см. descendingMinima). Считается из того же окна,
	// что и индикаторы — единообразно и при обучении, и при live-прогнозе.
	KnifeLows int `json:"knife_lows"`
}

// target записи: 1 = оптимальная точка покупки, -1 = продажи, 0 = hold.
// Хранится в размеченном датасете (label_probe), а сырая запись его не несёт.
const (
	TargetBuy  = 1
	TargetSell = -1
	TargetHold = 0
)

// Validate проверяет целостность записи (неполные бары → warning в логрекодере).
func (r BarRecord) Validate() error {
	if r.Ticker == "" {
		return fmt.Errorf("пустой тикер")
	}
	if r.Bar.Close <= 0 || r.Bar.Time.IsZero() {
		return fmt.Errorf("битые OHLC/время %s", r.Ticker)
	}
	return nil
}
