// Package sessionstrategy contains explicit research strategies that require
// exchange-local time. They are not added to the running trader's strategy set.
package sessionstrategy

import (
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

const DecisionSchema = "closed-session-decision-v1"

// Decision records the knowledge available at the close of the last input bar.
// Score is a deterministic signal flag, not a probability or expected return.
// VWAPProxy is a typical-price/volume approximation, not a trade-tape VWAP.
type Decision struct {
	Schema         string
	At             time.Time
	SessionDay     string
	Signal         strategy.Signal
	Score          float64
	Reason         string
	SourceBars     int
	OpeningHigh    float64
	OpeningLow     float64
	VWAPProxy      float64
	RelativeVolume float64
	Reversion      *ReversionMetrics `json:",omitempty"`
	Reclaim        *ReclaimMetrics   `json:",omitempty"`
	Market         *MarketContext    `json:",omitempty"`
}

// MarketContext is a bounded research witness for one common closed-clock
// event. Nil preserves existing per-instrument decisions and their identities.
type MarketContext struct {
	Schema           string
	At               time.Time
	PreviousKnown    bool
	Control          string
	Seed             int
	Universe         []string
	Eligible         []string
	PreviousEligible []string
	Selected         []string
	Peers            []MarketPeer
}

type MarketPeer struct {
	Ticker     string
	At         time.Time
	Momentum   float64
	ATR        float64
	VWAP       float64
	Normalized float64
	Eligible   bool
}

// Evaluator consumes only the provided closed prefix. Callers must not pass
// future/forming candles. Implementations own an immutable config snapshot and
// must not mutate caller data or carry state between tickers or experiments.
type Evaluator interface {
	ResearchDefinition() ([]byte, error)
	EvaluateClosed([]moex.Candle, int) Decision
}

// ExecutionRequirements can only restrict an experiment. Basket still owns
// risk limits, positions, execution and admission independently of a strategy.
type ExecutionRequirements struct {
	CashLongOnly, ExitWithoutProfitFloor, RequireHoldingLimit bool
	ObservedTurnoverCurrency                                  string `json:",omitempty"`
}

// AdmissionProfile describes signal semantics for static preset review. It
// cannot change admission, execution or financial limits. Differently defined
// regime/VWAP/RVOL measures imply review, not a proven universal contradiction.
type AdmissionProfile struct {
	Schema, RelativeVolume             string
	CountertrendLong, NonTrendingEntry bool
	LongSMAReclaimBars                 int `json:",omitempty"`
}

var moscow = time.FixedZone("MSK", 3*60*60)
