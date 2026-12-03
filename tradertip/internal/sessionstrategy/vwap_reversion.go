package sessionstrategy

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type VWAPReversionConfig struct {
	SessionStartMinute, EntryStartMinute, LastEntryMinute int
	WarmupMinutes, TrendLookbackBars, VolumeLookbackBars  int
	EntrySigma, MaxDeviationSigma, MinSigmaFraction       float64
	MaxEfficiencyRatio, MinPriorMeanTurnover              float64
	MinRelativeVolume, MaxRelativeVolume                  float64
	MaxSignalBarFraction, MaxSessionMoveFraction          float64
	EstimatedRoundTripCostPct, CostMargin, MinNetRoomPct  float64
	ObservedTurnoverCurrency                              string `json:",omitempty"`
}

// ReversionMetrics describe closed observations and declared costs. They are
// neither calibrated probabilities nor an estimate of positive expectancy.
type ReversionMetrics struct {
	Sigma, DeviationSigma, EfficiencyRatio float64
	PriorMeanTurnover, RoomToVWAPPct       float64
	EstimatedRoundTripCostPct              float64
	ObservedVWAP                           float64 `json:",omitempty"`
}

func DefaultVWAPReversionConfig() VWAPReversionConfig {
	return VWAPReversionConfig{SessionStartMinute: 600, EntryStartMinute: 660, LastEntryMinute: 1000,
		WarmupMinutes: 60, TrendLookbackBars: 12, VolumeLookbackBars: 6,
		EntrySigma: 1.5, MaxDeviationSigma: 4, MinSigmaFraction: .001,
		MaxEfficiencyRatio: .35, MinPriorMeanTurnover: 1e6,
		MinRelativeVolume: .5, MaxRelativeVolume: 3,
		MaxSignalBarFraction: .02, MaxSessionMoveFraction: .05,
		EstimatedRoundTripCostPct: .003, CostMargin: 1.5, MinNetRoomPct: .0005}
}

func (c VWAPReversionConfig) validate() error {
	if c.ObservedTurnoverCurrency != "" && c.ObservedTurnoverCurrency != "RUB" {
		return fmt.Errorf("observed VWAP requires declared RUB turnover")
	}
	if c.SessionStartMinute < 0 || c.SessionStartMinute >= 1440 || c.EntryStartMinute < c.SessionStartMinute+c.WarmupMinutes || c.LastEntryMinute < c.EntryStartMinute || c.LastEntryMinute >= 1440 ||
		c.WarmupMinutes < 1 || c.WarmupMinutes > 240 || c.TrendLookbackBars < 2 || c.TrendLookbackBars > 120 || c.VolumeLookbackBars < 1 || c.VolumeLookbackBars > 120 {
		return fmt.Errorf("invalid VWAP research clock or lookback")
	}
	for _, x := range []float64{c.EntrySigma, c.MaxDeviationSigma, c.MinSigmaFraction, c.MaxEfficiencyRatio,
		c.MinPriorMeanTurnover, c.MinRelativeVolume, c.MaxRelativeVolume, c.MaxSignalBarFraction,
		c.MaxSessionMoveFraction, c.EstimatedRoundTripCostPct, c.CostMargin, c.MinNetRoomPct} {
		if !finite(x) || x <= 0 {
			return fmt.Errorf("invalid VWAP research numeric configuration")
		}
	}
	if c.EntrySigma > c.MaxDeviationSigma || c.MaxDeviationSigma > 20 || c.MinSigmaFraction > .1 || c.MaxEfficiencyRatio > 1 ||
		c.MaxRelativeVolume < c.MinRelativeVolume || c.MaxRelativeVolume > 20 || c.MaxSignalBarFraction > .2 || c.MaxSessionMoveFraction > .5 ||
		c.EstimatedRoundTripCostPct > .1 || c.CostMargin < 1 || c.CostMargin > 10 || c.MinNetRoomPct > .1 {
		return fmt.Errorf("invalid VWAP research bounds")
	}
	return nil
}

type VWAPReversion struct{ config VWAPReversionConfig }

func (s *VWAPReversion) ResearchRequirements() ExecutionRequirements {
	req := ExecutionRequirements{CashLongOnly: true, ExitWithoutProfitFloor: true, RequireHoldingLimit: true}
	if s != nil {
		req.ObservedTurnoverCurrency = s.config.ObservedTurnoverCurrency
	}
	return req
}

func (*VWAPReversion) ResearchAdmissionProfile() AdmissionProfile {
	return AdmissionProfile{Schema: "session-admission-profile-v1", CountertrendLong: true, NonTrendingEntry: true,
		RelativeVolume: "signal_bar_volume_over_previous_configured_mean"}
}

func NewVWAPReversion(c VWAPReversionConfig) (*VWAPReversion, error) {
	if e := c.validate(); e != nil {
		return nil, e
	}
	return &VWAPReversion{config: c}, nil
}

func (s *VWAPReversion) ResearchDefinition() ([]byte, error) {
	if s == nil || s.config.validate() != nil {
		return nil, fmt.Errorf("VWAP research strategy unavailable")
	}
	schema := "vwap-reversion-long-v1"
	normalization := "volume-weighted-typical-price-population-sigma;relative-floor;weighted-Welford"
	if s.config.ObservedTurnoverCurrency != "" {
		schema = "vwap-reversion-long-v2"
		normalization = "cumulative-ISS-value-over-shares;volume-weighted-bar-mean-population-sigma;relative-floor;weighted-Welford"
	}
	return json.Marshal(struct {
		Schema, Evaluation, Normalization, Entry, Exit, CostScope string
		Parameters                                                VWAPReversionConfig
		Requirements                                              ExecutionRequirements
	}{schema, "closed-contiguous-main-session-prefix;MSK-UTC+03", normalization,
		"first-qualified-confirmed-rebound;causal-efficiency-liquidity-cost-gates;one-BUY-per-day",
		"closed-price-at-or-above-causal-VWAP;external-stops-maxhold-calendar;no-short;MinExitProfit-must-be-zero",
		"declared-round-trip-scenario;not-observed-spread-or-positive-expectancy", s.config, s.ResearchRequirements()})
}

func (s *VWAPReversion) EvaluateClosed(cs []moex.Candle, interval int) Decision {
	d := Decision{Schema: DecisionSchema, Signal: strategy.Hold, Reason: "vwap_history_missing"}
	if len(cs) == 0 {
		return d
	}
	last := cs[len(cs)-1]
	if interval > 0 && interval <= 60 {
		d.At = last.Begin.Add(time.Duration(interval) * time.Minute).UTC()
		d.SessionDay = last.Begin.In(moscow).Format("2006-01-02")
	}
	if s == nil || s.config.validate() != nil {
		d.Reason = "vwap_configuration_invalid"
		return d
	}
	c := s.config
	observed := c.ObservedTurnoverCurrency != ""
	if interval <= 0 || interval > 15 || 60%interval != 0 || c.SessionStartMinute%interval != 0 || c.EntryStartMinute%interval != 0 || c.WarmupMinutes%interval != 0 {
		d.Reason = "vwap_interval_unsupported"
		return d
	}
	local := last.Begin.In(moscow)
	open := time.Date(local.Year(), local.Month(), local.Day(), c.SessionStartMinute/60, c.SessionStartMinute%60, 0, 0, moscow)
	if last.Begin.Before(open) {
		d.Reason = "vwap_before_main_session"
		return d
	}
	first := len(cs) - 1
	for first > 0 && !cs[first-1].Begin.Before(open) {
		first--
	}
	bars := cs[first:]
	d.SourceBars = len(bars)
	if !bars[0].Begin.Equal(open) {
		d.Reason = "vwap_opening_history_missing"
		return d
	}
	step := time.Duration(interval) * time.Minute
	for i, b := range bars {
		if !validBar(b) {
			d.Reason = "vwap_invalid_or_illiquid_bar"
			return d
		}
		if !b.Begin.Equal(open.Add(time.Duration(i) * step)) {
			d.Reason = "vwap_session_gap_or_disorder"
			return d
		}
		if observed {
			if issue := moex.TradedValueIssue(b); issue != "" {
				d.Reason = issue
				return d
			}
		}
	}
	var moments vwapMoments
	previousZ := 0.
	seen := false
	for i, b := range bars {
		mean, sigma, z, ok := moments.observe(b, observed, c.MinSigmaFraction)
		if !ok {
			d.Reason = "vwap_arithmetic_invalid"
			return d
		}
		m := ReversionMetrics{Sigma: sigma, DeviationSigma: z, RoomToVWAPPct: mean/b.Close - 1,
			EstimatedRoundTripCostPct: c.EstimatedRoundTripCostPct}
		at := b.Begin.Add(step).In(moscow)
		minute := at.Hour()*60 + at.Minute()
		reason, signal, score, rvol := "vwap_history_warming", strategy.Hold, 0., 0.
		if i >= c.TrendLookbackBars && i >= c.VolumeLookbackBars && at.Sub(open) >= time.Duration(c.WarmupMinutes)*time.Minute {
			path := 0.
			for j := i - c.TrendLookbackBars + 1; j <= i; j++ {
				path += math.Abs(bars[j].Close - bars[j-1].Close)
			}
			if path > 0 {
				m.EfficiencyRatio = math.Abs(b.Close-bars[i-c.TrendLookbackBars].Close) / path
			}
			priorVolume, priorTurnover := vwapPriorLiquidity(bars[i-c.VolumeLookbackBars:i], observed)
			rvol = float64(b.Volume) / priorVolume
			m.PriorMeanTurnover = priorTurnover
			if !finite(path) || !finite(priorTurnover) || !finite(rvol) || !finite(m.RoomToVWAPPct) {
				d.Reason = "vwap_arithmetic_invalid"
				return d
			}
			previous := bars[i-1]
			tr := (math.Max(b.High, previous.Close) - math.Min(b.Low, previous.Close)) / previous.Close
			switch {
			case b.Close >= mean:
				reason, signal, score = "vwap_target_reached", strategy.Sell, -1
			case minute < c.EntryStartMinute || minute > c.LastEntryMinute || at.Format("2006-01-02") != d.SessionDay:
				reason = "vwap_outside_entry_window"
			case seen:
				reason = "vwap_already_signalled"
			case m.PriorMeanTurnover < c.MinPriorMeanTurnover || rvol < c.MinRelativeVolume || rvol > c.MaxRelativeVolume:
				reason = "vwap_liquidity_unconfirmed"
			case tr > c.MaxSignalBarFraction || math.Abs(b.Close/bars[0].Open-1) > c.MaxSessionMoveFraction || z < -c.MaxDeviationSigma:
				reason = "vwap_anomalous_move"
			case m.EfficiencyRatio > c.MaxEfficiencyRatio:
				reason = "vwap_trending_regime"
			case previousZ > -c.EntrySigma || b.Close <= previous.Close || b.Close <= b.Open || z <= previousZ:
				reason = "vwap_rebound_unconfirmed"
			case m.RoomToVWAPPct < c.CostMargin*c.EstimatedRoundTripCostPct+c.MinNetRoomPct:
				reason = "vwap_cost_room_insufficient"
			default:
				reason, signal, score, seen = "vwap_rebound_confirmed", strategy.Buy, 1, true
			}
		}
		if i == len(bars)-1 {
			if observed {
				m.ObservedVWAP = mean
			} else {
				d.VWAPProxy = mean
			}
			d.Reason, d.Signal, d.Score, d.RelativeVolume, d.Reversion = reason, signal, score, rvol, &m
		}
		previousZ = z
	}
	return d
}
