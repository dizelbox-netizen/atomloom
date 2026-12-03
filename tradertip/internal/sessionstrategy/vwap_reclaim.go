package sessionstrategy

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type VWAPReclaimConfig struct {
	Reversion             VWAPReversionConfig
	SMABars, SetupMaxBars int
}

type ReclaimMetrics struct {
	SMA, PreviousSMA                    float64
	SMABars, SetupMaxBars, SetupAgeBars int
	SetupAt                             time.Time
	Active                              bool
	State                               string
}

func DefaultVWAPReclaimConfig() VWAPReclaimConfig {
	return VWAPReclaimConfig{Reversion: DefaultVWAPReversionConfig(), SMABars: 20, SetupMaxBars: 12}
}

func (c VWAPReclaimConfig) validate() error {
	if err := c.Reversion.validate(); err != nil {
		return err
	}
	if c.SMABars < 2 || c.SMABars > 240 || c.SetupMaxBars < 1 || c.SetupMaxBars > 120 {
		return fmt.Errorf("invalid VWAP reclaim SMA or setup horizon")
	}
	return nil
}

// VWAPReclaim is a separate immutable research version. It never updates the
// caller's candles, persists ticker state or changes the legacy VW1 rules.
type VWAPReclaim struct{ config VWAPReclaimConfig }

func NewVWAPReclaim(c VWAPReclaimConfig) (*VWAPReclaim, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &VWAPReclaim{config: c}, nil
}

func (s *VWAPReclaim) ResearchRequirements() ExecutionRequirements {
	req := ExecutionRequirements{CashLongOnly: true, ExitWithoutProfitFloor: true, RequireHoldingLimit: true}
	if s != nil {
		req.ObservedTurnoverCurrency = s.config.Reversion.ObservedTurnoverCurrency
	}
	return req
}

func (s *VWAPReclaim) ResearchAdmissionProfile() AdmissionProfile {
	n := 0
	if s != nil {
		n = s.config.SMABars
	}
	return AdmissionProfile{Schema: "session-admission-profile-v1", CountertrendLong: true, NonTrendingEntry: true,
		RelativeVolume: "signal_bar_volume_over_previous_configured_mean", LongSMAReclaimBars: n}
}

func (s *VWAPReclaim) ResearchDefinition() ([]byte, error) {
	if s == nil || s.config.validate() != nil {
		return nil, fmt.Errorf("VWAP reclaim strategy unavailable")
	}
	schema := "vwap-sma-reclaim-long-v3"
	evaluation := "closed-contiguous-main-session-prefix;MSK-UTC+03;weighted-Welford;exact-decimal-SMA-comparisons"
	if s.config.Reversion.ObservedTurnoverCurrency != "" {
		schema = "vwap-sma-reclaim-long-v4"
		evaluation += ";cumulative-ISS-value-over-shares;bar-mean-dispersion"
	}
	return json.Marshal(struct {
		Schema, Evaluation, Setup, Entry, Exit, CostScope string
		Parameters                                        VWAPReclaimConfig
		Requirements                                      ExecutionRequirements
	}{schema, evaluation,
		"first-postwarm-downcross-of-negative-entry-sigma;no-extension;expire-after-fixed-source-bars;cancel-on-target-anomaly-or-day-boundary",
		"later-upcross-SMA;confirmed-rising-negative-z;original-range-liquidity-anomaly-cost-gates;one-BUY-per-day",
		"closed-price-at-or-above-causal-VWAP;external-stops-maxhold-calendar;cash-long-only;no-profit-floor",
		"declared-round-trip-scenario;not-estimated-positive-expectancy", s.config, s.ResearchRequirements()})
}

func (s *VWAPReclaim) EvaluateClosed(cs []moex.Candle, interval int) Decision {
	d := Decision{Schema: DecisionSchema, Signal: strategy.Hold, Reason: "reclaim_history_missing"}
	if len(cs) == 0 {
		return d
	}
	last := cs[len(cs)-1]
	if interval > 0 && interval <= 60 {
		d.At = last.Begin.Add(time.Duration(interval) * time.Minute).UTC()
		d.SessionDay = last.Begin.In(moscow).Format("2006-01-02")
	}
	if s == nil || s.config.validate() != nil {
		d.Reason = "reclaim_configuration_invalid"
		return d
	}
	c, k := s.config.Reversion, s.config
	observed := c.ObservedTurnoverCurrency != ""
	if interval <= 0 || interval > 15 || 60%interval != 0 || c.SessionStartMinute%interval != 0 || c.EntryStartMinute%interval != 0 || c.WarmupMinutes%interval != 0 {
		d.Reason = "reclaim_interval_unsupported"
		return d
	}
	local := last.Begin.In(moscow)
	open := time.Date(local.Year(), local.Month(), local.Day(), c.SessionStartMinute/60, c.SessionStartMinute%60, 0, 0, moscow)
	if last.Begin.Before(open) {
		d.Reason = "reclaim_before_main_session"
		return d
	}
	first := len(cs) - 1
	for first > 0 && !cs[first-1].Begin.Before(open) {
		first--
	}
	bars, step := cs[first:], time.Duration(interval)*time.Minute
	d.SourceBars = len(bars)
	if !bars[0].Begin.Equal(open) {
		d.Reason = "reclaim_opening_history_missing"
		return d
	}
	for i, b := range bars {
		if !validBar(b) {
			d.Reason = "reclaim_invalid_or_illiquid_bar"
			return d
		}
		if !b.Begin.Equal(open.Add(time.Duration(i) * step)) {
			d.Reason = "reclaim_session_gap_or_disorder"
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
	active, lastSetup := -1, -1
	state, seen := "idle", false
	prices := make([]float64, 0, len(bars))
	var metrics ReversionMetrics
	var meta ReclaimMetrics
	for i, b := range bars {
		prices = append(prices, b.Close)
		mean, sigma, z, ok := moments.observe(b, observed, c.MinSigmaFraction)
		if !ok {
			d.Reason = "reclaim_arithmetic_invalid"
			return d
		}
		metrics = ReversionMetrics{Sigma: sigma, DeviationSigma: z, RoomToVWAPPct: mean/b.Close - 1, EstimatedRoundTripCostPct: c.EstimatedRoundTripCostPct}
		meta = ReclaimMetrics{SMABars: k.SMABars, SetupMaxBars: k.SetupMaxBars}
		if i >= k.SMABars {
			meta.SMA = strategy.SMA(prices, k.SMABars)
			meta.PreviousSMA = strategy.SMA(prices[:i], k.SMABars)
		}
		reason, signal, score, rvol := "reclaim_history_warming", strategy.Hold, 0., 0.
		clock := b.Begin.Add(step).In(moscow)
		minute := clock.Hour()*60 + clock.Minute()
		warm := i >= c.TrendLookbackBars && i >= c.VolumeLookbackBars && clock.Sub(open) >= time.Duration(c.WarmupMinutes)*time.Minute
		if warm {
			path := 0.
			for j := i - c.TrendLookbackBars + 1; j <= i; j++ {
				path += math.Abs(bars[j].Close - bars[j-1].Close)
			}
			if path > 0 {
				metrics.EfficiencyRatio = math.Abs(b.Close-bars[i-c.TrendLookbackBars].Close) / path
			}
			pv, turnover := vwapPriorLiquidity(bars[i-c.VolumeLookbackBars:i], observed)
			rvol = float64(b.Volume) / pv
			metrics.PriorMeanTurnover = turnover
			if !finite(path) || !finite(turnover) || !finite(rvol) || !finite(metrics.RoomToVWAPPct) {
				d.Reason = "reclaim_arithmetic_invalid"
				return d
			}
			previous := bars[i-1]
			tr := (math.Max(b.High, previous.Close) - math.Min(b.Low, previous.Close)) / previous.Close
			anomaly := tr > c.MaxSignalBarFraction || math.Abs(b.Close/bars[0].Open-1) > c.MaxSessionMoveFraction || z < -c.MaxDeviationSigma
			if active >= 0 && i-active > k.SetupMaxBars {
				active = -1
				state = "expired"
			}
			sameDay := clock.Format("2006-01-02") == d.SessionDay
			if !sameDay && active >= 0 {
				active = -1
				state = "cancelled_session"
			}
			switch {
			case b.Close >= mean:
				if active >= 0 {
					active = -1
					state = "cancelled_target"
				}
				reason, signal, score = "reclaim_target_reached", strategy.Sell, -1
			case anomaly:
				if active >= 0 {
					active = -1
					state = "cancelled_anomaly"
				}
				reason = "reclaim_anomalous_move"
			default:
				if !seen && sameDay && active < 0 && previousZ > -c.EntrySigma && z <= -c.EntrySigma {
					active = i
					lastSetup = i
					state = "active"
				}
				currentSide, previousSide := 0, 0
				if active >= 0 && i > active && i >= k.SMABars && !seen {
					var currentOK, previousOK bool
					currentSide, currentOK = reclaimPriceToMean(prices, k.SMABars)
					previousSide, previousOK = reclaimPriceToMean(prices[:i], k.SMABars)
					if !currentOK || !previousOK {
						d.Reason = "reclaim_arithmetic_invalid"
						return d
					}
				}
				switch {
				case !sameDay || minute < c.EntryStartMinute || minute > c.LastEntryMinute:
					reason = "reclaim_outside_entry_window"
				case seen:
					reason = "reclaim_already_signalled"
				case active < 0:
					reason = "reclaim_setup_missing"
					if state == "expired" {
						reason = "reclaim_setup_expired"
					}
				case i == active:
					reason = "reclaim_setup_armed"
				case i < k.SMABars:
					reason = "reclaim_sma_history_warming"
				case currentSide <= 0 || previousSide > 0 || b.Close <= previous.Close || b.Close <= b.Open || z <= previousZ:
					reason = "reclaim_cross_unconfirmed"
				case metrics.PriorMeanTurnover < c.MinPriorMeanTurnover || rvol < c.MinRelativeVolume || rvol > c.MaxRelativeVolume:
					reason = "reclaim_liquidity_unconfirmed"
				case metrics.EfficiencyRatio > c.MaxEfficiencyRatio:
					reason = "reclaim_trending_regime"
				case metrics.RoomToVWAPPct < c.CostMargin*c.EstimatedRoundTripCostPct+c.MinNetRoomPct:
					reason = "reclaim_cost_room_insufficient"
				default:
					reason, signal, score, seen = "reclaim_sma_rebound_confirmed", strategy.Buy, 1, true
					active = -1
					state = "consumed"
				}
			}
		}
		meta.Active, meta.State = active >= 0, state
		if lastSetup >= 0 {
			meta.SetupAt = bars[lastSetup].Begin.Add(step).UTC()
			meta.SetupAgeBars = i - lastSetup
		}
		if i == len(bars)-1 {
			if observed {
				metrics.ObservedVWAP = mean
			} else {
				d.VWAPProxy = mean
			}
			d.Reason, d.Signal, d.Score, d.RelativeVolume = reason, signal, score, rvol
		}
		previousZ = z
	}
	d.Reversion, d.Reclaim = &metrics, &meta
	return d
}
