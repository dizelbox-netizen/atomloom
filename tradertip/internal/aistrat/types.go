package aistrat

import (
	"fmt"
	"time"
)

// Bar — один 5-минутный бар (OHLCV + время открытия). High/Low/Close/Volume
// API-совместимы со strategy.Candle (см. internal/strategy/candles.go).
type Bar struct {
	DurationMinutes int `json:"durationMinutes,omitempty"`
	Time            time.Time
	Open            float64
	High            float64
	Low             float64
	Close           float64
	Volume          float64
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

// BarRecord stores a source OHLCV observation or a feature-ready observation.
// Observation.Schema distinguishes raw-only rows from dense model features and
// readable legacy records. Raw capture never invents unavailable indicators.
type BarRecord struct {
	Observation ObservationContext `json:"observation"`
	Ticker      string             `json:"ticker"`
	Bar         Bar                `json:"bar"`
	Ind         []float64          `json:"ind"`    // 14 индикаторов, порядок см. indicatorOrder()
	IndN        []string           `json:"indN"`   // имена индикаторов (для отчётов/UI)
	Strats      []StrategyOut      `json:"strats"` // выходы всех стратегий
	// KnifeLows — число нисходящих минимумов (падений «падающего ножа») в окне бара:
	// новый признак модели, чтобы она НЕ обучалась ловить первое падение, а входила
	// только после набора минимумов (см. descendingMinima). Считается из того же окна,
	// что и индикаторы — единообразно и при обучении, и при live-прогнозе.
	KnifeLows int `json:"knife_lows"`
	// Признаки «где сейчас цена» относительно недавнего минимума/максимума окна
	// (MinGate.WindowBars последних баров анализа; 12.10.2026, инцидент CHMF —
	// покупка 12:26 вдали от минимума 11:56):
	//   - RangePos — положение закрытия в диапазоне окна [minLow..maxHigh]:
	//     0 = на минимуме окна, 1 = на максимуме, 0.5 = середина;
	//   - MinDistPct — насколько закрытие выше минимума окна, % (0 = у самого дна);
	//   - MaxDistPct — насколько закрытие ниже максимума окна, % (0 = у самой вершины);
	//   - BarsFromMin — сколько баров анализа назад был минимум окна.
	// Модель учится рекомендовать покупку только у минимума (и продажу только у
	// максимума), а гейт applyMinGate жёстко гасит BUY/SELL вдали от экстремума.
	RangePos    float64 `json:"range_pos"`
	MinDistPct  float64 `json:"min_dist_pct"`
	MaxDistPct  float64 `json:"max_dist_pct"`
	BarsFromMin int     `json:"bars_from_min"`
	// CtxRets — «вектор развития» цены: возвраты закрытия на горизонтах {1, 2, 6, 12,
	// 24, 48} анализ-баров (5м/10м/30м/1ч/2ч/4ч) в %, относительно предыдущих баров
	// (в т.ч. предыдущей сессии — ряд признаков строится по много-сессионному сырью).
	// Ситуация не только «в моменте», но и 5-10-60-240 минут назад (12.10.2026).
	CtxRets [6]float64 `json:"ctx_rets,omitempty"`
	// Междневной контекст сессии бара: GapPct — гэп открытия сессии к закрытию
	// предыдущей, %; RetDayPct — ход закрытия от закрытия предыдущей сессии («день
	// назад»), %; RetWeekPct — ход от закрытия 5-й сессии назад («неделю назад»), %;
	// PosDay — положение закрытия в диапазоне текущей сессии на данный момент [0..1].
	GapPct     float64 `json:"gap_pct,omitempty"`
	RetDayPct  float64 `json:"ret_day_pct,omitempty"`
	RetWeekPct float64 `json:"ret_week_pct,omitempty"`
	PosDay     float64 `json:"pos_day,omitempty"`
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
	if r.Observation.Schema == RawOHLCVSchema {
		return r.validateRawObservation()
	}
	if r.Ticker == "" {
		return fmt.Errorf("пустой тикер")
	}
	if r.Bar.Close <= 0 || r.Bar.Time.IsZero() {
		return fmt.Errorf("битые OHLC/время %s", r.Ticker)
	}
	return nil
}
