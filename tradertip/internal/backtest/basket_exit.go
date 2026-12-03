package backtest

import (
	"math"
	"time"
)

// BasketPositionDeadline binds a predeclared full exit to the close time of
// the originating entry signal. Physical execution can start at ExitAt.
type BasketPositionDeadline struct {
	Ticker           string
	SignalAt, ExitAt time.Time
}

type basketDeadlineKey struct {
	ticker   string
	signalAt time.Time
}

const basketDeadlineExitReason = "position_deadline"

func basketPositionDeadlines(stocks []BasketStock, rows []BasketPositionDeadline, audit *BasketInputAudit) map[basketDeadlineKey]time.Time {
	if len(rows) == 0 {
		return nil
	}
	interval := make(map[string]int, len(stocks))
	for _, stock := range stocks {
		interval[stock.Ticker] = stock.IntervalMinutes
	}
	deadlines := make(map[basketDeadlineKey]time.Time, len(rows))
	for _, row := range rows {
		key := basketDeadlineKey{row.Ticker, row.SignalAt.UTC()}
		if interval[row.Ticker] <= 0 || row.SignalAt.IsZero() || !row.ExitAt.After(row.SignalAt) {
			audit.note(row.Ticker, -1, "invalid_position_deadline", true)
			continue
		}
		if _, exists := deadlines[key]; exists {
			audit.note(row.Ticker, -1, "duplicate_position_deadline", true)
			continue
		}
		deadlines[key] = row.ExitAt
	}
	return deadlines
}

// This audit describes observed-bar scheduling, not exchange calendars, order
// queue priority, feed latency or available execution volume.
type BasketExitAudit struct {
	Scope                                   string
	Queued, Filled, Superseded, Invalidated int
	Deferred                                map[string]int
	Pending                                 []BasketPendingExit
	OpenIntradayAtDataEnd                   []string
	OvernightCarryViolations                int
	DailyHaltedAtDataEnd                    bool
}

type BasketPendingExit struct {
	Ticker                string
	EntryBar, DecisionBar int
	Target                int // remaining absolute shares; zero closes this lifecycle
	Reason                string
	ReadyAt               time.Time
}

// Times are observed bar beginnings, not invented receipt timestamps.
type BasketExitEvent struct {
	Ticker                              string
	EntryBar                            int
	DecisionBar                         int // -1 for a standing order or predeclared clock action
	ExecutionBar                        int // -1 while queued
	DecisionBarBegin, ExecutionBarBegin time.Time
	Shares, Remaining                   int
	Price                               float64
	PriceEvidence                       *BasketPriceEvidence `json:",omitempty"`
	RequestAt, AvailableAt              time.Time
	Status, Reason, Phase               string
}

func newBasketExitAudit() BasketExitAudit {
	return BasketExitAudit{Scope: "observed_bar_causal_exits_diagnostic", Deferred: map[string]int{}}
}

func basketRangeUsable(open, high, low, close float64) bool {
	for _, value := range []float64{open, high, low, close} {
		if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
			return false
		}
	}
	return high >= math.Max(open, close) && low <= math.Min(open, close)
}
