package proactive

import (
	"bytes"
	"encoding/json"
	"fmt"
	"tradertip/internal/strictjson"
)

// BudgetState is execution accounting only. It deliberately contains no risk
// limits, authorized capital, strategy rules, plans or model configuration.
type BudgetState struct {
	Version        int     `json:"version"`
	Date           string  `json:"date"`
	Entries        int     `json:"entries"`
	PnL            float64 `json:"pnl"`
	PreviousDayPnL float64 `json:"previousDayPnl"`
	Unknown        bool    `json:"unknown"`
}

// A present but incomplete checkpoint must not silently turn a missing P/L or
// quota into zero. In particular JSON null is not monetary evidence.
func (s *BudgetState) UnmarshalJSON(raw []byte) error {
	if len(raw) > 4096 || strictjson.Check(raw) != nil {
		return fmt.Errorf("invalid proactive budget JSON")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 6 {
		return fmt.Errorf("incomplete proactive budget checkpoint")
	}
	for _, key := range []string{"version", "date", "entries", "pnl", "previousDayPnl", "unknown"} {
		value, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("missing proactive budget field %s", key)
		}
	}
	type plain BudgetState
	var decoded plain
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	if err := BudgetState(decoded).Validate(); err != nil {
		return err
	}
	*s = BudgetState(decoded)
	return nil
}

func (s BudgetState) Validate() error {
	if s.Version != 1 || !validRuntimeDate(s.Date) || s.Entries < 0 || !runtimeFinite(s.PnL) || !runtimeFinite(s.PreviousDayPnL) {
		return fmt.Errorf("invalid proactive execution budget checkpoint")
	}
	return nil
}

func (c *Controller) BudgetState() BudgetState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.budgetStateLocked()
}

func (c *Controller) budgetStateLocked() BudgetState {
	return BudgetState{1, c.curDate, c.dayTrades, c.dayPnL, c.prevDayPnL, c.budgetUnknown}
}

func (c *Controller) BudgetStatus() (BudgetState, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.budgetStateLocked(), c.budgetReasonLocked(true)
}

func (c *Controller) HasSessionValuation(date string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.curDate == date && runtimeFinite(c.dayEquity) && c.dayEquity > 0
}

// BeginSession advances execution accounting monotonically. Unlike the legacy
// RollDay/BeginDay pair it cannot erase cash already recorded for this session.
func (c *Controller) BeginSession(date string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.beginSessionLocked(date)
}

// SetSessionBudget binds the engine's capital observation to the same session
// as the execution counters. A delayed observation cannot replace today's base.
func (c *Controller) SetSessionBudget(date string, lossLimitFrac, equity float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.beginSessionLocked(date) {
		c.lossLimitFrac = lossLimitFrac
		c.dayEquity = equity
	}
}

func (c *Controller) beginSessionLocked(date string) bool {
	if !validRuntimeDate(date) || c.curDate != "" && date < c.curDate {
		c.budgetUnknown = true
		return false
	}
	if c.curDate != "" && date > c.curDate {
		c.prevDayPnL = c.dayPnL
		if c.budgetUnknown && c.prevDayPnL > 0 {
			c.prevDayPnL = 0 // uncertain profit cannot expand next-session risk
		}
		// The first fresh account valuation establishes the new day's basis.
		c.dayEquity = 0
	}
	c.beginDayLocked(date)
	return true
}

// ObserveCash records this execution's realized delta including its entire fee.
// The caller owns fill deduplication and commits this budget with its watermark.
func (c *Controller) ObserveCash(date string, delta float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.beginSessionLocked(date) {
		return
	}
	if !runtimeFinite(delta) || !runtimeFinite(c.dayPnL+delta) {
		c.budgetUnknown = true
		return
	}
	c.dayPnL += delta
}

// RecordAdmission counts a confirmed broker admission even before any fill.
// Manual entries share the budget; strategy statistics retain their attribution.
func (c *Controller) RecordAdmission(date, ticker string, br *Branch, attributed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.beginSessionLocked(date) {
		return
	}
	c.dayTrades++
	if attributed {
		c.onEntryStatsLocked(ticker, br)
	}
}

// RestoreBudget never imports authorization. Missing legacy evidence holds the
// current session; valid earlier sessions may roll forward. Invalid checkpoints
// return an error as well as withholding entries, for the engine's durable hold.
func (c *Controller) RestoreBudget(s *BudgetState, date string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !validRuntimeDate(date) {
		c.budgetUnknown = true
		return fmt.Errorf("invalid proactive restoration date")
	}
	if s == nil {
		c.beginSessionLocked(date)
		c.budgetUnknown = true
		return nil
	}
	if err := s.Validate(); err != nil {
		c.budgetUnknown = true
		return err
	}
	if c.curDate != "" && s.Date < c.curDate {
		c.budgetUnknown = true
		return fmt.Errorf("proactive budget restore would rewind active session")
	}
	c.beginDayLocked(s.Date)
	c.dayTrades, c.dayPnL, c.prevDayPnL, c.budgetUnknown = s.Entries, s.PnL, s.PreviousDayPnL, s.Unknown
	if date < s.Date {
		c.budgetUnknown = true
		return fmt.Errorf("proactive budget checkpoint is from future session")
	}
	c.beginSessionLocked(date)
	return nil
}
