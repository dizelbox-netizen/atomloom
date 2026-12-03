// Package openingrange evaluates the registered closed-session breakout rules.
package openingrange

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/moex"
)

var moscow = time.FixedZone("MSK", 3*60*60)

type Decision struct {
	At                        time.Time
	SessionDay                string
	Buy                       bool
	Reason                    string
	SourceBars                int
	OpeningHigh, OpeningLow   float64
	VWAPProxy, RelativeVolume float64
}

const (
	Immediate = "ORB_IMMEDIATE"
	Delayed   = "ORB_DELAY_ONE_BAR"
	Confirmed = "ORB_HOLD_ONE_BAR"

	ReviewedSignalMinutes = 5
	ReviewedMaxHoldBars   = 12
	ReviewedEntryMinutes  = 5
)

func Names() []string { return []string{Immediate, Delayed, Confirmed} }

func (c Config) ForVariant(name string) (Config, bool) {
	switch name {
	case Immediate:
		c.Confirmation = ""
	case Delayed:
		c.Confirmation = "delay_one_bar"
	case Confirmed:
		c.Confirmation = "hold_one_bar"
	default:
		return Config{}, false
	}
	return c, true
}

type Config struct {
	SessionStartMinute   int
	RangeMinutes         int
	EntryStartMinute     int
	LastEntryMinute      int
	VolumeLookbackBars   int
	MinRelativeVolume    float64
	MinRangeFraction     float64
	MaxRangeFraction     float64
	MaxSignalBarFraction float64
	// Confirmation defines which closed bar supplies the entry signal. Empty preserves the original
	// immediate cross. The two one-bar modes share the same delay and first
	// opportunity, allowing persistence selection to be compared with delay alone.
	Confirmation string `json:",omitempty"`
}

func DefaultConfig() Config {
	return Config{SessionStartMinute: 600, RangeMinutes: 30, EntryStartMinute: 660,
		LastEntryMinute: 1000, VolumeLookbackBars: 6, MinRelativeVolume: 1.2,
		MinRangeFraction: .002, MaxRangeFraction: .03, MaxSignalBarFraction: .02}
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func (c Config) validate() error {
	if c.SessionStartMinute < 0 || c.RangeMinutes < 1 || c.RangeMinutes > 120 ||
		c.EntryStartMinute < c.SessionStartMinute+c.RangeMinutes || c.LastEntryMinute < c.EntryStartMinute || c.LastEntryMinute >= 24*60 ||
		c.VolumeLookbackBars < 1 || c.VolumeLookbackBars > 120 ||
		!finite(c.MinRelativeVolume) || c.MinRelativeVolume < 1 || c.MinRelativeVolume > 20 ||
		!finite(c.MinRangeFraction) || !finite(c.MaxRangeFraction) || c.MinRangeFraction <= 0 || c.MaxRangeFraction < c.MinRangeFraction || c.MaxRangeFraction > .2 ||
		!finite(c.MaxSignalBarFraction) || c.MaxSignalBarFraction <= 0 || c.MaxSignalBarFraction > .2 {
		return fmt.Errorf("invalid opening range research configuration")
	}
	if c.Confirmation != "" && c.Confirmation != "delay_one_bar" && c.Confirmation != "hold_one_bar" {
		return fmt.Errorf("unsupported opening range confirmation")
	}
	return nil
}

// OpeningRange deliberately has no mutable daily state. Re-evaluating a prefix,
// using one instance for several tickers or changing evaluation order is safe.
type Rule struct{ config Config }

func New(c Config) (*Rule, error) {
	if e := c.validate(); e != nil {
		return nil, e
	}
	return &Rule{config: c}, nil
}

func (s *Rule) ResearchDefinition() ([]byte, error) {
	if s == nil {
		return nil, fmt.Errorf("opening range unavailable")
	}
	if e := s.config.validate(); e != nil {
		return nil, e
	}
	schema, entry := "opening-range-long-v1", "first-eligible-close-cross;bullish;relative-volume;above-vwap;one-signal-per-day"
	if s.config.Confirmation != "" {
		schema = "opening-range-long-v2"
		entry += ";consume-first-qualified-cross;one-contiguous-closed-bar-delay;original-entry-cutoff"
		if s.config.Confirmation == "hold_one_bar" {
			entry += ";next-close-at-least-breakout-close-and-above-range;no-second-opportunity"
		} else {
			entry += ";no-persistence-filter;no-second-opportunity"
		}
	}
	return json.Marshal(struct {
		Schema, Evaluation, VWAP, Entry, Exit string
		Parameters                            Config
	}{schema, "closed-prefix;contiguous-main-session;MSK-UTC+03", "typical-price-volume-proxy;current-closed-bar-included",
		entry,
		"external-existing-basket-risk-profit-time-exits", s.config})
}

func validPrices(c moex.Candle) bool {
	return finite(c.Open) && finite(c.High) && finite(c.Low) && finite(c.Close) && c.Low > 0 &&
		c.Low <= c.Open && c.Open <= c.High && c.Low <= c.Close && c.Close <= c.High
}

func validBar(c moex.Candle) bool {
	return !c.Begin.IsZero() && c.Begin.Second() == 0 && c.Begin.Nanosecond() == 0 && validPrices(c) && c.Volume > 0
}

// EvaluateClosedMinutes uses the same M5 input as the registered evaluation.
// The last M1 remains the source of the live decision's freshness deadline.
func (s *Rule) EvaluateClosedMinutes(minutes []moex.Candle) Decision {
	if s == nil || s.config.validate() != nil {
		return Decision{Reason: "orb_configuration_invalid"}
	}
	if len(minutes) == 0 {
		return Decision{Reason: "orb_history_missing"}
	}
	last := minutes[len(minutes)-1].Begin.In(moscow)
	openMinute := s.config.SessionStartMinute
	open := time.Date(last.Year(), last.Month(), last.Day(), openMinute/60, openMinute%60, 0, 0, moscow)
	closeAt := last.Add(time.Minute)
	decision := Decision{At: closeAt.UTC(), SessionDay: last.Format(time.DateOnly)}
	if last.Before(open) {
		decision.Reason = "orb_before_main_session"
		return decision
	}
	if closeAt.Sub(open)%(ReviewedSignalMinutes*time.Minute) != 0 {
		decision.Reason = "orb_waiting_signal_candle"
		return decision
	}
	first := len(minutes) - 1
	for first > 0 && !minutes[first-1].Begin.Before(open) {
		first--
	}
	if !minutes[first].Begin.Equal(open) {
		decision.Reason = "orb_opening_history_missing"
		return decision
	}
	bars := make([]moex.Candle, 0, (len(minutes)-first)/ReviewedSignalMinutes)
	var aggregate moex.Candle
	for i, candle := range minutes[first:] {
		if !candle.Begin.Equal(open.Add(time.Duration(i) * time.Minute)) {
			decision.Reason = "orb_session_gap_or_disorder"
			return decision
		}
		if !validPrices(candle) || candle.VolumeUnit != moex.VolumeShares || !moex.ValidShareVolume(candle.Volume) {
			decision.Reason = "orb_invalid_or_illiquid_bar"
			return decision
		}
		switch i % ReviewedSignalMinutes {
		case 0:
			aggregate = candle
		default:
			aggregate.High = max(aggregate.High, candle.High)
			aggregate.Low = min(aggregate.Low, candle.Low)
			aggregate.Close = candle.Close
			aggregate.AddVolume(candle)
		}
		if i%ReviewedSignalMinutes == ReviewedSignalMinutes-1 {
			if aggregate.VolumeUnit != moex.VolumeShares || !moex.ValidShareVolume(aggregate.Volume) {
				decision.Reason = "orb_arithmetic_invalid"
				return decision
			}
			bars = append(bars, aggregate)
		}
	}
	return s.EvaluateClosed(bars, ReviewedSignalMinutes)
}

func (s *Rule) EvaluateClosed(cs []moex.Candle, interval int) Decision {
	d := Decision{Reason: "orb_history_missing"}
	if len(cs) == 0 {
		return d
	}
	last := cs[len(cs)-1]
	if interval > 0 && interval <= 60 {
		d.At = last.Begin.Add(time.Duration(interval) * time.Minute).UTC()
		d.SessionDay = last.Begin.In(moscow).Format("2006-01-02")
	}
	if s == nil || s.config.validate() != nil {
		d.Reason = "orb_configuration_invalid"
		return d
	}
	cfg := s.config
	if interval <= 0 || interval > 15 || 60%interval != 0 || cfg.RangeMinutes%interval != 0 ||
		cfg.SessionStartMinute%interval != 0 || cfg.EntryStartMinute%interval != 0 || cfg.LastEntryMinute%interval != 0 {
		d.Reason = "orb_interval_unsupported"
		return d
	}
	local := last.Begin.In(moscow)
	open := time.Date(local.Year(), local.Month(), local.Day(), cfg.SessionStartMinute/60, cfg.SessionStartMinute%60, 0, 0, moscow)
	if last.Begin.Before(open) {
		d.Reason = "orb_before_main_session"
		return d
	}
	// Only today's main session is relevant. Reject a truncated opening range;
	// a rolling EvalWindow may not impersonate the actual session opening.
	first := len(cs) - 1
	for first > 0 && !cs[first-1].Begin.Before(open) {
		first--
	}
	bars := cs[first:]
	d.SourceBars = len(bars)
	if !bars[0].Begin.Equal(open) {
		d.Reason = "orb_opening_history_missing"
		return d
	}
	step := time.Duration(interval) * time.Minute
	for i, bar := range bars {
		if !validBar(bar) {
			d.Reason = "orb_invalid_or_illiquid_bar"
			return d
		}
		if !bar.Begin.Equal(open.Add(time.Duration(i) * step)) {
			d.Reason = "orb_session_gap_or_disorder"
			return d
		}
	}
	nRange := cfg.RangeMinutes / interval
	d.OpeningLow = bars[0].Low
	for i, bar := range bars {
		if i >= nRange {
			break
		}
		d.OpeningHigh = math.Max(d.OpeningHigh, bar.High)
		d.OpeningLow = math.Min(d.OpeningLow, bar.Low)
	}
	if len(bars) < nRange {
		d.Reason = "orb_range_forming"
		return d
	}
	if len(bars) == nRange {
		d.Reason = "orb_range_ready"
		return d
	}
	rangeFraction := (d.OpeningHigh - d.OpeningLow) / bars[0].Open
	if rangeFraction < cfg.MinRangeFraction || rangeFraction > cfg.MaxRangeFraction {
		d.Reason = "orb_range_outside_bounds"
		return d
	}
	pv, volume := 0., 0.
	seen := false
	pending, breakoutClose, breakoutRelativeVolume := -1, 0., 0.
	for i, bar := range bars {
		v := float64(bar.Volume)
		pv += ((bar.High + bar.Low + bar.Close) / 3) * v
		volume += v
		vwap := pv / volume
		if !finite(pv) || !finite(volume) || !finite(vwap) {
			d.Reason = "orb_arithmetic_invalid"
			return d
		}
		if i < nRange {
			continue
		}
		reason := "orb_no_fresh_breakout"
		buy := false
		rvol := 0.
		at := bar.Begin.Add(step).In(moscow)
		minute := at.Hour()*60 + at.Minute()
		if minute < cfg.EntryStartMinute || minute > cfg.LastEntryMinute || at.Format("2006-01-02") != d.SessionDay {
			reason = "orb_outside_entry_window"
		} else if pending >= 0 && i == pending+1 {
			rvol = breakoutRelativeVolume
			if cfg.Confirmation == "delay_one_bar" {
				reason, buy = "orb_delayed_entry", true
			} else if bar.Close >= breakoutClose && bar.Close > d.OpeningHigh {
				reason, buy = "orb_persistence_confirmed", true
			} else {
				reason = "orb_persistence_failed"
			}
		} else if seen {
			reason = "orb_already_signalled"
		} else if i < cfg.VolumeLookbackBars {
			reason = "orb_volume_history_missing"
		} else if bar.Close > d.OpeningHigh && bars[i-1].Close <= d.OpeningHigh {
			priorVolume := 0.
			for _, previous := range bars[i-cfg.VolumeLookbackBars : i] {
				priorVolume += float64(previous.Volume)
			}
			rvol = v / (priorVolume / float64(cfg.VolumeLookbackBars))
			switch {
			case (math.Max(bar.High, bars[i-1].Close)-math.Min(bar.Low, bars[i-1].Close))/bars[i-1].Close > cfg.MaxSignalBarFraction:
				reason = "orb_anomalous_signal_bar"
			case bar.Close <= bar.Open:
				reason = "orb_nonbullish_breakout"
			case !finite(rvol) || rvol < cfg.MinRelativeVolume:
				reason = "orb_volume_unconfirmed"
			case bar.Close <= vwap:
				reason = "orb_vwap_unconfirmed"
			default:
				reason = "orb_breakout_confirmed"
				seen = true
				if cfg.Confirmation == "" {
					buy = true
				} else {
					pending, breakoutClose, breakoutRelativeVolume = i, bar.Close, rvol
					reason = "orb_waiting_confirmation"
				}
			}
		}
		if i == len(bars)-1 {
			d.Reason, d.VWAPProxy, d.RelativeVolume = reason, vwap, rvol
			if buy {
				d.Buy = true
			}
		}
	}
	return d
}
