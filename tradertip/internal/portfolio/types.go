// Package portfolio is a deterministic, long-only daily trading kernel shared
// by historical replay and incremental paper trading. It has no broker or clock
// dependency. Money is stored in millionths of a ruble, quantities in shares.
package portfolio

import (
	"fmt"
	"math"
	"time"
)

const Version = "portfolio-v1"

type Money int64

func RUB(x float64) Money       { return Money(math.Round(x * 1e6)) }
func (m Money) Rubles() float64 { return float64(m) / 1e6 }

type Bar struct {
	Day    string  `json:"d"`
	Open   float64 `json:"o"`
	High   float64 `json:"h"`
	Low    float64 `json:"l"`
	Close  float64 `json:"c"`
	Volume float64 `json:"v"` // shares, not lots
}

func (b Bar) Validate() error {
	if _, err := time.Parse("2006-01-02", b.Day); err != nil {
		return err
	}
	for _, x := range []float64{b.Open, b.High, b.Low, b.Close} {
		if math.IsNaN(x) || math.IsInf(x, 0) || x <= 0 || x > 1e8 {
			return fmt.Errorf("invalid price")
		}
	}
	if b.High < math.Max(b.Open, b.Close) || b.Low > math.Min(b.Open, b.Close) || b.High < b.Low || b.Volume < 0 || math.IsNaN(b.Volume) || math.IsInf(b.Volume, 0) {
		return fmt.Errorf("invalid OHLCV")
	}
	return nil
}

type Instrument struct {
	Lot    int    `json:"lot"`
	Sector string `json:"sector"`
	From   string `json:"from,omitempty"`
	Until  string `json:"until,omitempty"`
}

type Config struct {
	Strategy         string  `json:"strategy"`
	Start            string  `json:"start"`
	Capital          float64 `json:"capital"`
	Commission       float64 `json:"commission"`
	Slippage         float64 `json:"slippage"`
	RiskPerTrade     float64 `json:"risk_per_trade"`
	PortfolioRisk    float64 `json:"portfolio_risk"`
	MaxWeight        float64 `json:"max_weight"`
	MaxSector        float64 `json:"max_sector"`
	DailyLoss        float64 `json:"daily_loss"`
	MaxDrawdown      float64 `json:"max_drawdown"`
	MinTurnover      float64 `json:"min_turnover"`
	MaxParticipation float64 `json:"max_participation"`
	MaxPositions     int     `json:"max_positions"`
	RegimeFilter     bool    `json:"regime_filter"`
}

func DefaultConfig() Config {
	return Config{Strategy: "breakout", Capital: 1e6, Commission: .0005, Slippage: .001,
		RiskPerTrade: .0025, PortfolioRisk: .01, MaxWeight: .1, MaxSector: .25,
		DailyLoss: .01, MaxDrawdown: .05, MinTurnover: 1e8, MaxParticipation: .001, MaxPositions: 10, RegimeFilter: true}
}
func (c Config) Validate() error {
	if c.Strategy != "breakout" && c.Strategy != "momentum" && c.Strategy != "pullback" {
		return fmt.Errorf("unknown strategy %q", c.Strategy)
	}
	if c.Capital <= 0 || c.Capital > 1e10 || math.IsNaN(c.Capital) || math.IsInf(c.Capital, 0) {
		return fmt.Errorf("invalid capital")
	}
	if c.Start != "" {
		if _, err := time.Parse("2006-01-02", c.Start); err != nil {
			return err
		}
	}
	for _, x := range []float64{c.RiskPerTrade, c.PortfolioRisk, c.MaxWeight, c.MaxSector, c.DailyLoss, c.MaxDrawdown, c.MaxParticipation} {
		if !(x > 0 && x <= 1) {
			return fmt.Errorf("risk limit outside (0,1]")
		}
	}
	if c.RiskPerTrade > c.PortfolioRisk || c.MaxWeight > c.MaxSector || !(c.Commission >= 0 && c.Commission < .1) || !(c.Slippage >= 0 && c.Slippage < .1) || !(c.MinTurnover >= 0 && c.MinTurnover <= 1e15) || c.MaxPositions < 1 || c.MaxPositions > 100 {
		return fmt.Errorf("inconsistent limits/costs")
	}
	return nil
}

type Position struct {
	Shares int    `json:"shares"`
	Entry  Money  `json:"entry"`
	Fee    Money  `json:"fee"`
	Stop   Money  `json:"stop"`
	Mark   Money  `json:"mark"`
	Day    string `json:"day"`
}
type Intent struct {
	Ticker       string  `json:"ticker"`
	Buy          bool    `json:"buy"`
	SignalDay    string  `json:"signal_day"`
	StopDistance float64 `json:"stop_distance"`
	Score        float64 `json:"score"`
	Reason       string  `json:"reason"`
}
type Fill struct {
	ID     string `json:"id"`
	Ticker string `json:"ticker"`
	Day    string `json:"day"`
	Buy    bool   `json:"buy"`
	Shares int    `json:"shares"`
	Price  Money  `json:"price"`
	Fee    Money  `json:"fee"`
	Reason string `json:"reason"`
}
type Trade struct {
	Ticker   string `json:"ticker"`
	EntryDay string `json:"entry_day"`
	ExitDay  string `json:"exit_day"`
	Net      Money  `json:"net"`
	Fees     Money  `json:"fees"`
	Reason   string `json:"reason"`
}
type Point struct {
	Day      string  `json:"day"`
	Equity   float64 `json:"equity"`
	Exposure float64 `json:"exposure"`
	Halt     string  `json:"halt,omitempty"`
}
type Decision struct {
	Ticker string `json:"ticker"`
	AsOf   string `json:"as_of"`
	Action string `json:"action"` // BUY_CANDIDATE, HOLD, EXIT, NO_BUY
	Reason string `json:"reason"`
	// Valid for the next observed session only; never represents a known future price.
	ValidFor string `json:"valid_for"`
}
