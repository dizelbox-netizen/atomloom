package proactive

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/trades"
)

const MCInputPolicy = "observed-closed-contiguous-intraday-iid-close-proxy-v1"
const MCMaxSourceBars = 100000
const MCWindowBars = 500
const MCMinimumIncrements = 50
const MCHorizonMinutes = 390 // the previous 78 five-minute simulation steps

type MCObservation struct {
	Ticker          string    `json:"ticker"`
	AsOf            time.Time `json:"asOf"`
	ObservedAt      time.Time `json:"observedAt"`
	IntervalMinutes int       `json:"intervalMinutes"`
}

// DataID identifies the consumed closed tail, not a provider attestation or
// proof of exchange phases/corporate-action adjustment. Unavailable bars are
// never inspected for prices and never affect the deterministic simulation seed.
type MCInput struct {
	Policy             string        `json:"policy"`
	Observation        MCObservation `json:"observation"`
	DataID             string        `json:"dataId"`
	Bars               []moex.Candle `json:"bars"`
	Increments         []float64     `json:"increments"`
	Through            time.Time     `json:"through"`
	IgnoredUnavailable int           `json:"ignoredUnavailable"`
	Duplicates         int           `json:"duplicates"`
	SkippedTransitions int           `json:"skippedTransitions"`
	Issue              string        `json:"issue,omitempty"`
}

func PrepareMC(cs []moex.Candle, obs MCObservation) (out MCInput) {
	obs.AsOf = obs.AsOf.UTC().Round(0)
	obs.ObservedAt = obs.ObservedAt.UTC().Round(0)
	out.Policy, out.Observation = MCInputPolicy, obs
	fail := func(issue string) MCInput { out.Issue = issue; out.Increments = nil; return out }
	if obs.Ticker == "" || obs.AsOf.IsZero() || obs.ObservedAt.IsZero() || obs.ObservedAt.After(obs.AsOf) || obs.AsOf.Sub(obs.ObservedAt) > trades.EntrySignalTTL {
		return fail("mc_observation_unavailable_or_expired")
	}
	if obs.IntervalMinutes <= 0 || obs.IntervalMinutes > 60 || 60%obs.IntervalMinutes != 0 {
		return fail("mc_intraday_interval_unavailable")
	}
	if len(cs) == 0 || len(cs) > MCMaxSourceBars {
		return fail("mc_source_missing_or_over_budget")
	}
	step := time.Duration(obs.IntervalMinutes) * time.Minute
	for _, c := range cs {
		if c.Begin.IsZero() {
			return fail("mc_bar_time_invalid")
		}
		// Receipt time matters even when the decision is made after bar end:
		// a partial close received earlier cannot become a final close later.
		if c.Begin.Add(step).After(obs.ObservedAt) {
			out.IgnoredUnavailable++
			continue
		}
		c.Begin = c.Begin.UTC().Round(0)
		for _, v := range []float64{c.Open, c.High, c.Low, c.Close} {
			if !runtimeFinite(v) || v <= 0 {
				return fail("mc_closed_bar_invalid")
			}
		}
		if c.Volume < 0 || c.Low > c.High || c.Open < c.Low || c.Open > c.High || c.Close < c.Low || c.Close > c.High {
			return fail("mc_closed_bar_invalid")
		}
		if n := len(out.Bars); n > 0 {
			last := out.Bars[n-1]
			if c.Begin.Equal(last.Begin) {
				if c != last {
					return fail("mc_closed_bar_conflict")
				}
				out.Duplicates++
				continue
			}
			if c.Begin.Before(last.Begin) {
				return fail("mc_closed_bars_unordered")
			}
		}
		out.Bars = append(out.Bars, c)
	}
	if len(out.Bars) == 0 {
		return fail("mc_closed_history_missing")
	}
	if len(out.Bars) > MCWindowBars {
		out.Bars = append([]moex.Candle(nil), out.Bars[len(out.Bars)-MCWindowBars:]...)
	}
	last := out.Bars[len(out.Bars)-1]
	out.Through = last.Begin.Add(step)
	if obs.ObservedAt.Sub(out.Through) > step+trades.EntrySignalTTL || last.Volume == 0 {
		return fail("mc_closed_tail_stale_or_illiquid")
	}
	for i := 1; i < len(out.Bars); i++ {
		a, b := out.Bars[i-1], out.Bars[i]
		if b.Begin.Sub(a.Begin) != step || a.Begin.In(msk).Format("2006-01-02") != b.Begin.In(msk).Format("2006-01-02") || a.Volume == 0 || b.Volume == 0 {
			out.SkippedTransitions++
			continue
		}
		ratio := b.Close / a.Close
		if !runtimeFinite(ratio) || ratio <= 0 {
			return fail("mc_increment_invalid")
		}
		out.Increments = append(out.Increments, ratio)
	}
	raw, err := json.Marshal(struct {
		Policy   string
		Interval int
		Bars     []moex.Candle
	}{MCInputPolicy, obs.IntervalMinutes, out.Bars})
	if err != nil {
		return fail("mc_input_encoding_failed")
	}
	out.DataID = runtimeHash(raw)
	if len(out.Increments) < MCMinimumIncrements {
		return fail("mc_step_sample_insufficient")
	}
	return out
}

func MCExplanation(reason string) string {
	reason = strings.TrimPrefix(reason, "mc_input_unavailable:")
	switch reason {
	case "mc_step_sample_insufficient", "mc_sample_insufficient", "mc_closed_history_missing":
		return "недостаточно завершённых свечей для оценки риска"
	case "mc_closed_tail_stale_or_illiquid":
		return "нет свежей ликвидной завершённой свечи"
	case "mc_observation_missing", "mc_observation_unavailable_or_expired", "mc_intraday_interval_unavailable":
		return "время получения или интервал данных не подтверждены"
	case "mc_stop_probability_above_threshold":
		return "оценка риска стопа превышает порог"
	case "mc_compute_budget_exceeded":
		return "превышен бюджет вычислений"
	case "mc_settings_invalid", "mc_barriers_invalid", "mc_parameters_invalid":
		return "параметры оценки риска некорректны"
	default:
		return "история или результат оценки риска не подтверждены"
	}
}

type MCGate struct {
	SimulationPolicy     string  `json:"simulationPolicy"`
	Status               string  `json:"status"` // DISABLED, EVALUATED, NO_TRADE
	Reason               string  `json:"reason,omitempty"`
	Input                MCInput `json:"input"`
	Seed                 uint64  `json:"seed"`
	BaseSeed             uint64  `json:"baseSeed"`
	RequestedSimulations int     `json:"requestedSimulations"`
	Samples              int     `json:"samples"`
	Simulations          int     `json:"simulations"`
	HorizonBars          int     `json:"horizonBars"`
	Price                float64 `json:"price"`
	StopFraction         float64 `json:"stopFraction"`
	TakeFraction         float64 `json:"takeFraction"`
	Long                 bool    `json:"long"`
	Threshold            float64 `json:"threshold"`
	ScaleEnabled         bool    `json:"scaleEnabled"`
	PStop                float64 `json:"pStop"`
	Scale                float64 `json:"scale"`
	Result               MCRes   `json:"result"`
	// This interval describes simulation sampling error only. It is not a
	// confidence interval for market profitability or serially dependent history.
	SamplingLow  float64 `json:"samplingLow"`
	SamplingHigh float64 `json:"samplingHigh"`
}

func (in MCInput) DataArtifact() ([]byte, error) {
	raw, err := json.Marshal(struct {
		Policy   string
		Interval int
		Bars     []moex.Candle
	}{MCInputPolicy, in.Observation.IntervalMinutes, in.Bars})
	if err != nil || in.DataID == "" || runtimeHash(raw) != in.DataID {
		return nil, fmt.Errorf("MC input data identity differs")
	}
	return raw, nil
}

// MCBarrierFractions resolves the captured branch context for both runtime and
// research. Without usable branch distances the declared stop and 2R fallback
// are retained. EvaluateMC validates the returned distances before simulation.
func MCBarrierFractions(price float64, br *Branch, stop float64) (float64, float64) {
	take := 0.0
	if br != nil {
		sf, tf := br.StopTakeFrac(price)
		if sf > 0 {
			stop = sf
		}
		take = tf
	}
	if take <= 0 {
		take = 2 * stop
	}
	return stop, take
}

func EvaluateMC(cfg Cfg, input MCInput, price, stop, take float64, long bool, baseSeed uint64) (out MCGate) {
	out.SimulationPolicy = MCSimulationPolicy
	out.BaseSeed, out.RequestedSimulations = baseSeed, cfg.MCSim
	out.Status = "NO_TRADE"
	out.Input = input
	out.Price = price
	out.StopFraction = stop
	out.TakeFraction = take
	out.Long = long
	out.Threshold, out.ScaleEnabled = cfg.MCMaxPStop, cfg.MCScale
	fail := func(reason string) MCGate { out.Reason = reason; out.Scale = 0; return out }
	if cfg.MCSim == 0 {
		out.Status = "DISABLED"
		out.Scale = 1
		return out
	}
	if issue := MCSettingsIssue(cfg); issue != "" {
		return fail(issue)
	}
	if input.Policy != MCInputPolicy || input.Issue != "" {
		return fail("mc_input_unavailable:" + input.Issue)
	}
	// Recompute preparation: exported objects are not authority and callers may
	// not replace increments while retaining somebody else's DataID.
	checked := PrepareMC(input.Bars, input.Observation)
	if checked.Issue != "" || checked.DataID != input.DataID || len(checked.Increments) != len(input.Increments) {
		return fail("mc_input_integrity_failed")
	}
	for i, v := range checked.Increments {
		if v != input.Increments[i] {
			return fail("mc_input_integrity_failed")
		}
	}
	out.Samples = len(checked.Increments)
	if !runtimeFinite(price) || price <= 0 || !runtimeFinite(stop) || stop <= 0 || stop >= 1 || !runtimeFinite(take) || take <= 0 || take >= 1 {
		return fail("mc_barriers_invalid")
	}
	out.HorizonBars = (MCHorizonMinutes + input.Observation.IntervalMinutes - 1) / input.Observation.IntervalMinutes
	raw, _ := json.Marshal(struct {
		Policy, SimulationPolicy, DataID, Ticker string
		Price, Stop, Take                        float64
		Long                                     bool
		N, Bars                                  int
		Base                                     uint64
	}{MCInputPolicy, MCSimulationPolicy, input.DataID, input.Observation.Ticker, price, stop, take, long, cfg.MCSim, out.HorizonBars, baseSeed})
	h := sha256.Sum256(raw)
	out.Seed = binary.BigEndian.Uint64(h[:8])
	out.Result = RunMC(checked.Increments, cfg.MCSim, out.HorizonBars, stop, take, long, out.Seed)
	if !out.Result.Available {
		return fail(out.Result.Issue)
	}
	out.Simulations = out.Result.NSim
	out.PStop = out.Result.PStop
	n := float64(out.Simulations)
	z := 1.959963984540054
	den := 1 + z*z/n
	center := (out.PStop + z*z/(2*n)) / den
	half := z * math.Sqrt(out.PStop*(1-out.PStop)/n+z*z/(4*n*n)) / den
	out.SamplingLow, out.SamplingHigh = math.Max(0, center-half), math.Min(1, center+half)
	if out.PStop > cfg.MCMaxPStop {
		return fail("mc_stop_probability_above_threshold")
	}
	out.Status = "EVALUATED"
	out.Scale = 1
	if cfg.MCScale {
		out.Scale = math.Max(.5, math.Min(1, (1-out.PStop)/.5))
	}
	return out
}

func MCSettingsIssue(cfg Cfg) string {
	if cfg.MCSim == 0 {
		return ""
	}
	if cfg.MCSim < 0 || !runtimeFinite(cfg.MCMaxPStop) || cfg.MCMaxPStop < 0 || cfg.MCMaxPStop > 1 {
		return "mc_settings_invalid"
	}
	if cfg.MCSim > 20000 {
		return "mc_compute_budget_exceeded"
	}
	return ""
}
