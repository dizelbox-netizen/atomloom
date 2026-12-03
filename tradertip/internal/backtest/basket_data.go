package backtest

import (
	"math"
	"sort"
	"strings"
	"time"

	"tradertip/internal/moex"
)

// BasketInputAudit validates declared observations, not exchange provenance or
// executable liquidity. A structurally usable tape remains diagnostic only.
type BasketInputAudit struct {
	Status                   string
	Rows                     int
	FatalCount               int
	FailureCodes             map[string]int
	ObservationCodes         map[string]int
	Examples                 []BasketInputIssue
	ExamplesTruncated        bool
	MissingMinuteSlots       map[string]int
	Unverified               []string
	EconomicsValidated       bool
	SignalCache              *SignalCacheCheck           `json:",omitempty"`
	Metadata                 *BasketMetadataAudit        `json:",omitempty"`
	CorporateActions         *BasketCorporateActionAudit `json:",omitempty"`
	ObservedTurnoverCurrency string                      `json:",omitempty"`
	Execution                *BasketExecutionInputAudit  `json:",omitempty"`
	Research                 *BasketResearchInfo         `json:",omitempty"`
	ResearchIssue            string                      `json:",omitempty"`
}

type BasketInputIssue struct {
	Ticker string
	Row    int // source index, -1 for instrument/configuration-level issues
	Code   string
	Fatal  bool
}

func (a BasketInputAudit) RejectionReason() string {
	if a.FatalCount == 0 {
		return ""
	}
	codes := make([]string, 0, len(a.FailureCodes))
	for code := range a.FailureCodes {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	reason := "basket input rejected: " + strings.Join(codes, ", ")
	if a.ResearchIssue != "" {
		reason += ": " + a.ResearchIssue
	}
	return reason
}

func finiteBasketValue(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (a *BasketInputAudit) note(ticker string, row int, code string, fatal bool) {
	if fatal {
		a.FatalCount++
		a.FailureCodes[code]++
		a.Status = "REJECTED"
	} else {
		a.ObservationCodes[code]++
	}
	if len(a.Examples) < 64 {
		a.Examples = append(a.Examples, BasketInputIssue{Ticker: ticker, Row: row, Code: code, Fatal: fatal})
	} else {
		a.ExamplesTruncated = true
	}
}

// ValidateBasketInputs never sorts, repairs, infers a lot, or substitutes an
// interval from future timestamp differences. The legacy unknown interval is
// retained as an explicitly unverified diagnostic, not economic validation.
func ValidateBasketInputs(stocks []BasketStock, p BasketParams) BasketInputAudit {
	a := BasketInputAudit{Status: "OBSERVED_BAR_DIAGNOSTIC", FailureCodes: map[string]int{},
		ObservationCodes: map[string]int{}, MissingMinuteSlots: map[string]int{},
		Unverified: []string{"historical_instrument_metadata_and_ticks", "historical_corporate_actions_and_price_scale", "exchange_calendar_and_halts",
			"liquidity_partial_fills_and_latency", "strategy_cache_identity", "exact_money"}}
	note := a.note
	validateBasketEvaluation(&a, stocks, p)
	if reason := basketReversalConfigurationFailure(p); reason != "" {
		note("", -1, reason, true)
	}
	if p.EvalWindow < 0 {
		note("", -1, "negative_evaluation_window", true)
	}
	if p.MaxEntriesPerTickerDay < 0 {
		note("", -1, "negative_ticker_day_entry_limit", true)
	}
	if p.MaxAcceptedEntriesDay < 0 {
		note("", -1, "negative_daily_accepted_entry_limit", true)
	}
	if p.MaxDailyLosingCloses < 0 {
		note("", -1, "negative_daily_losing_closes_limit", true)
	}
	if !finiteBasketValue(p.MaxLongOrderCapitalShare) || p.MaxLongOrderCapitalShare < 0 || p.MaxLongOrderCapitalShare > 1 {
		note("", -1, "invalid_long_order_capital_share", true)
	}
	if !finiteBasketValue(p.AIConfirmationMin) || p.AIConfirmationMin < 0 || p.AIConfirmationMin > 1 ||
		p.AIConfirmationMin > 0 && (p.Short || p.AIScoreMin != 0) {
		note("", -1, "invalid_ai_confirmation", true)
	}
	if p.MinForecastNetReturn != nil && (!finiteBasketValue(*p.MinForecastNetReturn) || *p.MinForecastNetReturn < 0 || p.Short) {
		note("", -1, "invalid_net_return_forecast_gate", true)
	}
	if !finiteBasketValue(p.Initial) || p.Initial < 0 {
		note("", -1, "invalid_initial_capital", true)
	}
	if !finiteBasketValue(p.FixedEntryScale) || p.FixedEntryScale < 0 || p.FixedEntryScale > 1 || p.FixedEntryScale > 0 && p.AdvStreak > 0 {
		note("", -1, "invalid_fixed_entry_scale", true)
	}
	if p.EntryCooldownTime < 0 || p.LossCooldownTime < 0 || !finiteBasketValue(p.LossRecoverPct) {
		note("", -1, "invalid_elapsed_cooldown", true)
	}
	for _, v := range []float64{p.Cost.CommissionPct, p.Cost.SpreadPct, p.Cost.SlippagePct} {
		if !finiteBasketValue(v) || v < 0 || v >= 1 {
			note("", -1, "invalid_cost_model", true)
		}
	}
	if p.Cost.SpreadPct+p.Cost.SlippagePct >= 1 {
		note("", -1, "invalid_cost_model", true)
	}
	for _, v := range []float64{p.BuyBias, p.SellBias} {
		if !finiteBasketValue(v) || v < 0 || v >= 1 {
			note("", -1, "invalid_price_bias", true)
		}
	}
	if p.Signals != nil && p.Signals.InputError != "" {
		note("", -1, "rejected_signal_cache", true)
	}
	seen := map[string]bool{}
	clockMinutes, clockPhase := 0, int64(0)
	for _, s := range stocks {
		if p.ReversalExitMode != "" && s.IntervalMinutes <= 0 {
			note(s.Ticker, -1, "reversal_exit_requires_source_clock", true)
		}
		if p.BlockEntriesOnPendingExit && s.IntervalMinutes <= 0 {
			note(s.Ticker, -1, "pending_exit_guard_requires_source_clock", true)
		}
		if s.Ticker == "" || strings.TrimSpace(s.Ticker) != s.Ticker {
			note(s.Ticker, -1, "invalid_ticker", true)
		}
		if seen[s.Ticker] {
			note(s.Ticker, -1, "duplicate_ticker", true)
		}
		seen[s.Ticker] = true
		if s.Lot <= 0 {
			note(s.Ticker, -1, "missing_or_invalid_lot", true)
		}
		if s.WarmupBars < 0 {
			note(s.Ticker, -1, "negative_warmup", true)
		}
		if len(s.AI) != 0 && len(s.AI) != len(s.Candles) {
			note(s.Ticker, -1, "ai_length_mismatch", true)
		}
		if len(s.NetForecasts) != 0 && len(s.NetForecasts) != len(s.Candles) {
			note(s.Ticker, -1, "net_return_forecast_length_mismatch", true)
		}
		if p.MinForecastNetReturn != nil && s.IntervalMinutes <= 0 {
			note(s.Ticker, -1, "net_return_forecast_requires_source_clock", true)
		}
		if p.MinTechnicalBuyVotes > 0 && s.IntervalMinutes <= 0 {
			note(s.Ticker, -1, "technical_buy_votes_require_source_clock", true)
		}
		for i, forecast := range s.NetForecasts {
			if !finiteBasketValue(forecast.Return) || !forecast.Available && forecast.Return != 0 {
				note(s.Ticker, i, "invalid_net_return_forecast", true)
			}
		}
		if p.Signals != nil {
			if len(p.Signals.ByTk[s.Ticker]) != len(s.Candles) {
				note(s.Ticker, -1, "cache_length_mismatch", true)
			}
		}
		if s.IntervalMinutes < 0 || s.IntervalMinutes > 1440 {
			note(s.Ticker, -1, "unsupported_interval", true)
		} else if s.IntervalMinutes == 0 {
			note(s.Ticker, -1, "unknown_interval", false)
		}
		if len(s.Candles) == 0 {
			note(s.Ticker, -1, "empty_history", false)
		}
		knownInterval := s.IntervalMinutes > 0 && s.IntervalMinutes <= 1440
		var previous time.Time
		for i, c := range s.Candles {
			a.Rows++
			if c.VolumeUnit != "" {
				note(s.Ticker, i, "volume_unit_not_shares", true)
			}
			if c.Begin.IsZero() {
				note(s.Ticker, i, "zero_timestamp", true)
			}
			if i > 0 {
				switch {
				case c.Begin.Equal(previous):
					note(s.Ticker, i, "duplicate_timestamp", true)
				case c.Begin.Before(previous):
					note(s.Ticker, i, "unordered_rows", true)
				case knownInterval:
					step := time.Duration(s.IntervalMinutes) * time.Minute
					if c.Begin.Before(previous.Add(step)) {
						note(s.Ticker, i, "overlapping_bars", true)
					} else if c.Begin.After(previous.Add(step)) {
						note(s.Ticker, i, "observed_time_gap", false)
						// These are absent clock slots, not proof of missing exchange
						// trades: overnight/session/halts require a real calendar.
						a.MissingMinuteSlots[s.Ticker] += int(c.Begin.Sub(previous)/time.Minute) - s.IntervalMinutes
					}
				}
			}
			previous = c.Begin
			if knownInterval && !c.Begin.IsZero() {
				if c.Begin.Second() != 0 || c.Begin.Nanosecond() != 0 {
					note(s.Ticker, i, "unaligned_minute_timestamp", true)
				}
				phase := c.Begin.Unix() % int64(s.IntervalMinutes*60)
				if clockMinutes == 0 {
					clockMinutes, clockPhase = s.IntervalMinutes, phase
				} else if s.IntervalMinutes != clockMinutes || phase != clockPhase {
					// The legacy loop opens a timestamp group and then observes
					// its closes. Mixed clocks need a genuine close-event queue.
					note(s.Ticker, i, "incompatible_candle_clocks", true)
				}
			}
			validRange := finiteBasketValue(c.High) && finiteBasketValue(c.Low) && finiteBasketValue(c.Close) &&
				c.High > 0 && c.Low > 0 && c.Close > 0 && c.High >= c.Low && c.Close >= c.Low && c.Close <= c.High
			if !validRange {
				note(s.Ticker, i, "invalid_hlc", true)
			}
			switch {
			case c.Open == 0:
				note(s.Ticker, i, "missing_open", false)
			case !finiteBasketValue(c.Open) || c.Open < 0 || validRange && (c.Open < c.Low || c.Open > c.High):
				note(s.Ticker, i, "invalid_open", true)
			}
			if c.Volume < 0 {
				note(s.Ticker, i, "negative_volume", true)
			} else if !moex.ValidShareVolume(c.Volume) {
				note(s.Ticker, i, "volume_share_count_not_float_exact", true)
			} else if c.Volume == 0 {
				// Final candle volume is not known at its Open and must not
				// become a retrospective opening fill/liquidity filter.
				note(s.Ticker, i, "zero_observed_volume", false)
			}
		}
	}
	validateBasketLiquidity(&a, stocks, p)
	validateBasketDrawdown(&a, p)
	validateBasketCalendar(&a, stocks, p)
	validateBasketMetadata(&a, stocks, p.RequireMetadataCoverage)
	validateBasketCorporateActions(&a, stocks, p.CorporateActions)
	validateBasketObservedTurnover(&a, stocks, p)
	validateBasketEntryPolicy(&a, stocks, p)
	validateBasketQuality(&a, stocks, p)
	validateBasketExecutionClock(&a, stocks, p)
	if a.FatalCount == 0 && p.Signals != nil {
		if reason := signalCacheInputFailure(stocks, p); reason != "" {
			note("", -1, reason, true)
		}
	}
	return a
}

func rejectedBasketInputs(initial float64, audit BasketInputAudit) *BasketResult {
	if !finiteBasketValue(initial) || initial < 0 {
		initial = 0
	} else if initial == 0 {
		initial = 100_000
	}
	return &BasketResult{Full: Report{Label: "basket", Capital: initial, TotalRetPct: math.Inf(-1),
		InputError: audit.RejectionReason(), ProfitFactorState: "input_rejected"}, Cash: initial, InputAudit: audit,
		EntryExecution: newBasketEntryAudit(), ExitExecution: newBasketExitAudit(), LiquidityExecution: newBasketLiquidityAudit(nil)}
}
