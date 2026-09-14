// Package ai — Торговый ИИ-Модуль: сбор мгновенных рыночных снимков,
// hindsight-разметка, обучение последовательной нейросети и выдача
// рекомендаций BUY/SELL/HOLD в реальном времени.
package ai

import (
	"encoding/json"
	"os"
	"time"
)

// Config — конфигурация модуля. JSON-файл задаётся флагом --ai-config.
type Config struct {
	Tickers              []string `json:"tickers"`
	CandleInterval       int      `json:"candle_interval"`
	FeatureWindow        int      `json:"feature_window"`
	FutureWindow         int      `json:"future_window"`
	ProfitThreshold      float64  `json:"profit_threshold"`
	ConfidenceThreshold  float64  `json:"confidence_threshold"`
	TrainingLookbackDays int      `json:"training_lookback_days"`
	ModelType            string   `json:"model_type"`
	RetrainSchedule      string   `json:"retrain_schedule"`
	CommissionPerTrade   float64  `json:"commission_per_trade"`

	// Параметры компактной BiLSTM-сети (чистая Go-реализация).
	HiddenSize      int     `json:"hidden_size"`
	DenseSize       int     `json:"dense_size"`
	LearningRate    float64 `json:"learning_rate"`
	Epochs          int     `json:"epochs"`
	EarlyStopping   int     `json:"early_stopping"`
	MaxTrainSamples int     `json:"max_train_samples"`
}

// DefaultConfig — безопасные значения по умолчанию.
func DefaultConfig() Config {
	return Config{
		CandleInterval:       1,
		FeatureWindow:        60,
		FutureWindow:         30,
		ProfitThreshold:      0.003,
		ConfidenceThreshold:  0.65,
		TrainingLookbackDays: 60,
		ModelType:            "BiLSTM",
		RetrainSchedule:      "daily",
		CommissionPerTrade:   0.0005,
		HiddenSize:           24,
		DenseSize:            48,
		LearningRate:         0.012,
		Epochs:               12,
		EarlyStopping:        5,
		MaxTrainSamples:      20000,
	}
}

// LoadConfig читает конфиг и заполняет отсутствующие поля значениями по умолчанию.
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	cfg.normalize()
	return cfg, nil
}

// SaveConfig сохраняет нормализованный конфиг атомарно.
func SaveConfig(path string, cfg Config) error {
	cfg.normalize()
	return writeFileAtomic(path, mustJSON(cfg))
}

func (c *Config) normalize() {
	if c.Tickers == nil {
		c.Tickers = []string{}
	}
	if c.CandleInterval <= 0 {
		c.CandleInterval = 1
	}
	if c.FeatureWindow <= 1 {
		c.FeatureWindow = 60
	}
	if c.FutureWindow <= 0 {
		c.FutureWindow = 30
	}
	if c.ProfitThreshold < 0 {
		c.ProfitThreshold = 0.003
	}
	if c.ConfidenceThreshold <= 0.5 {
		c.ConfidenceThreshold = 0.65
	}
	if c.TrainingLookbackDays <= 0 {
		c.TrainingLookbackDays = 60
	}
	if c.ModelType == "" {
		c.ModelType = "BiLSTM"
	}
	if c.RetrainSchedule == "" {
		c.RetrainSchedule = "daily"
	}
	if c.CommissionPerTrade < 0 {
		c.CommissionPerTrade = 0.0005
	}
	if c.HiddenSize <= 0 {
		c.HiddenSize = 24
	}
	if c.DenseSize <= 0 {
		c.DenseSize = 48
	}
	if c.LearningRate <= 0 {
		c.LearningRate = 0.012
	}
	if c.Epochs <= 0 {
		c.Epochs = 12
	}
	if c.EarlyStopping <= 0 {
		c.EarlyStopping = 5
	}
	if c.MaxTrainSamples <= 0 {
		c.MaxTrainSamples = 20000
	}
}

// Snapshot — одна сохранённая точка состояния рынка.
// Поля label_* и profit_potential остаются nil до завершения hindsight-разметки.
type Snapshot struct {
	Ticker     string    `json:"ticker"`
	Timestamp  time.Time `json:"timestamp"`
	Price      float64   `json:"price"`
	Open       float64   `json:"open,omitempty"`
	High       float64   `json:"high,omitempty"`
	Low        float64   `json:"low,omitempty"`
	Close      float64   `json:"close,omitempty"`
	Volume     float64   `json:"volume"`
	Bid        float64   `json:"bid,omitempty"`
	Ask        float64   `json:"ask,omitempty"`
	Spread     float64   `json:"spread,omitempty"`
	Features   []float64 `json:"features"`
	Indicators []float64 `json:"indicators,omitempty"`
	Derived    []float64 `json:"derived,omitempty"`

	PositionSignal   string   `json:"position_signal,omitempty"`
	LabelBuy         *float64 `json:"label_buy"`
	LabelSell        *float64 `json:"label_sell"`
	LabelHold        *float64 `json:"label_hold"`
	ProfitPotential  *float64 `json:"profit_potential"`
	ProfitBuy        *float64 `json:"profit_buy,omitempty"`
	ProfitSell       *float64 `json:"profit_sell,omitempty"`
	MaxFuture        *float64 `json:"max_future,omitempty"`
	MinFuture        *float64 `json:"min_future,omitempty"`
	Labeled          bool     `json:"labeled"`
	LabeledAt        string   `json:"labeled_at,omitempty"`
	PriceAtLabelTime float64  `json:"price_at_label_time,omitempty"`
}

// FeatureNames возвращает человекочитаемые имена вектора Snapshot.Features.
// Массив фиксирован и должен совпадать с SnapshotFromCandles.
func FeatureNames() []string {
	return []string{
		"sma20_dist", "volume_log", "body", "upper_wick", "lower_wick",
		"return_1", "return_5", "return_20", "rsi14", "macd_norm",
		"ema12_dist", "ema26_dist", "bollinger_z", "atr_pct", "vwap_dist",
		"volume_ratio", "hl_range", "range_pos", "trend20_slope", "trend50_dist",
		"volatility20", "high20_dist", "low20_dist", "spread", "minute_sin", "minute_cos",
	}
}

// NumFeatures — размер входного вектора признаков.
func NumFeatures() int { return len(FeatureNames()) }

// Label — класс модели.
type Label int

const (
	LabelBuy Label = iota
	LabelSell
	LabelHold
)

// String возвращает устойчивое имя класса.
func (l Label) String() string {
	switch l {
	case LabelBuy:
		return "BUY"
	case LabelSell:
		return "SELL"
	default:
		return "HOLD"
	}
}

// ParseLabel переводит строку рекомендации в класс.
func ParseLabel(s string) Label {
	switch s {
	case "BUY", "ПОКУПАТЬ":
		return LabelBuy
	case "SELL", "ПРОДАВАТЬ":
		return LabelSell
	default:
		return LabelHold
	}
}

// Recommendation — рекомендация ИИ и её фактический результат.
type Recommendation struct {
	ID              string     `json:"id"`
	Ticker          string     `json:"ticker"`
	Timestamp       time.Time  `json:"timestamp"`
	WindowStart     time.Time  `json:"window_start"`
	WindowEnd       time.Time  `json:"window_end"`
	Action          string     `json:"action"`
	Confidence      float64    `json:"confidence"`
	Probabilities   []float64  `json:"probabilities"`
	ExpectedProfit  float64    `json:"expected_profit"`
	SignalPrice     float64    `json:"signal_price"`
	EvaluateAt      time.Time  `json:"evaluate_at"`
	RealizedPnL     *float64   `json:"realized_pnl"`
	OutcomeAt       *time.Time `json:"outcome_at,omitempty"`
	OutcomePrice    *float64   `json:"outcome_price,omitempty"`
	Evaluated       bool       `json:"evaluated"`
	FeedbackAddedAt string     `json:"feedback_added_at,omitempty"`
}

// Metrics — метрики обратной связи по рекомендациям.
type Metrics struct {
	Samples    int      `json:"samples"`
	Wins       int      `json:"wins"`
	Losses     int      `json:"losses"`
	WinRate    float64  `json:"win_rate"`
	AvgProfit  float64  `json:"avg_profit"`
	AvgLoss    float64  `json:"avg_loss"`
	PnL        float64  `json:"pnl"`
	SharpeLike float64  `json:"sharpe_like"`
	Train      *Metrics `json:"train,omitempty"`
}

// Status — состояние модуля для UI и /api/ai.
type Status struct {
	Enabled      bool                    `json:"enabled"`
	Config       Config                  `json:"config"`
	ModelExists  bool                    `json:"model_exists"`
	TrainedAt    string                  `json:"trained_at,omitempty"`
	Snapshots    int64                   `json:"snapshots"`
	Labeled      int64                   `json:"labeled"`
	Recommend    []Recommendation        `json:"recommendations"`
	Feedback     Metrics                 `json:"feedback"`
	FeatureNames []string                `json:"feature_names"`
	ByTicker     map[string]TickerStatus `json:"by_ticker,omitempty"`
	LastError    string                  `json:"last_error,omitempty"`
	Training     bool                    `json:"training,omitempty"`
	LastTrain    TrainMetrics            `json:"last_train,omitempty"`
	// History — последние прогоны обучения из training_log.csv (переживает рестарт).
	History []TrainMetrics `json:"training_history,omitempty"`
	// LastSnapshotAt — время самого свежего снимка в хранилище (макс. по by_ticker).
	LastSnapshotAt string `json:"last_snapshot_at,omitempty"`
}

// TickerStatus — короткий статус по бумаге.
type TickerStatus struct {
	Snapshots int64  `json:"snapshots"`
	Labeled   int64  `json:"labeled"`
	Last      string `json:"last,omitempty"`
}
