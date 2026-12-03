package main

import (
	"fmt"
	"math"
	"time"

	"tradertip/internal/replay"
)

// These are properties of the legacy recorder, not inferred values for absent
// state. Even an exact diagnostic match cannot certify replay or deployment.
func legacyReplayLimitations() []string {
	return []string{
		"historical lots/ticks and complete effective configuration are not recorded",
		"quotes omit decision fields; gate/scaled/peak snapshots are post-decision",
		"auto-tune responses and original gate timestamps are unavailable",
		"recorded actions follow rebalance filtering but precede EOD/risk/execution",
		"price event study is not a shared-capital execution backtest",
	}
}

type replayComparison struct {
	Compared           int
	DirectionMatches   int
	ExactMatches       int
	QuantityMismatches int
	UnknownRecorded    int
	ExtraActions       int
	Details            []string
}

func compareReplayActions(ticks []replay.TickSnap, actions []Action) replayComparison {
	var result replayComparison
	byTicker := make(map[string][]Action)
	for _, action := range actions {
		byTicker[action.Ticker] = append(byTicker[action.Ticker], action)
	}
	for _, tick := range ticks {
		result.Compared++ // HOLD is a decision too; never remove it from denominator.
		actual := byTicker[tick.Ticker]
		delete(byTicker, tick.Ticker)
		if tick.Action == "" || (tick.Action != "HOLD" && tick.Qty <= 0) {
			result.UnknownRecorded++
			continue
		}
		if tick.Action == "HOLD" && tick.Qty == 0 && len(actual) == 0 {
			result.DirectionMatches++
			result.ExactMatches++
			continue
		}
		if len(actual) == 1 && actionKind(actual[0]) == tick.Action {
			result.DirectionMatches++
			if actual[0].Shares == tick.Qty {
				result.ExactMatches++
				continue
			}
			result.QuantityMismatches++
		}
		if len(result.Details) < 8 {
			actualText := "HOLD 0"
			if len(actual) == 1 {
				actualText = fmt.Sprintf("%s %d", actionKind(actual[0]), actual[0].Shares)
			} else if len(actual) > 1 {
				actualText = fmt.Sprintf("%d действий, снимок содержит только одно", len(actual))
			}
			result.Details = append(result.Details, fmt.Sprintf("%s: записано %s %d, replay %s", tick.Ticker, tick.Action, tick.Qty, actualText))
		}
	}
	for _, extra := range byTicker {
		result.ExtraActions += len(extra)
	}
	return result
}

// A bounded event outcome requires the entry observation at the signal instant
// and an endpoint near the specified horizon. Never fill missing outcomes with
// zero or silently turn a four-hour label into a next-session label.
func forwardEventNet(series []struct {
	ts time.Time
	p  float64
}, from time.Time, horizon, tolerance time.Duration, roundTripPct float64) (float64, bool) {
	if horizon <= 0 || tolerance < 0 || !finiteReplay(roundTripPct) || roundTripPct < 0 {
		return 0, false
	}
	var p0, p1 float64
	var previous time.Time
	for _, point := range series {
		if point.ts.IsZero() || (!previous.IsZero() && !point.ts.After(previous)) || !finiteReplay(point.p) || point.p <= 0 {
			return 0, false
		}
		previous = point.ts
		if point.ts.Equal(from) {
			p0 = point.p
		}
		if p1 == 0 && !point.ts.Before(from.Add(horizon)) && !point.ts.After(from.Add(horizon+tolerance)) {
			p1 = point.p
		}
	}
	if p0 <= 0 || p1 <= 0 {
		return 0, false
	}
	return (p1/p0-1)*100 - roundTripPct, true
}

func finiteReplay(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// evaluateLegacyDecision calls the current production decision function without
// constructing an Engine or broker. Missing legacy inputs remain explicit
// limitations; this is not a historical reconstruction or an execution engine.
func evaluateLegacyDecision(s replay.CycleSnap, override string) ([]Action, error) {
	quotes := make([]Quote, 0, len(s.Ticks))
	pos, avgp := map[string]int{}, map[string]float64{}
	scaled, peak := map[string]bool{}, map[string]float64{}
	last := map[string]time.Time{}
	gates := map[string]*gateCounts{}
	for _, tick := range s.Ticks {
		quotes = append(quotes, snapToQuote(tick))
		if tick.Held != 0 {
			pos[tick.Ticker], avgp[tick.Ticker] = tick.Held, tick.AvgCost
			scaled[tick.Ticker], peak[tick.Ticker] = tick.Scaled, tick.WinPeak
		}
		if tick.Cooldown != "" {
			at, err := time.Parse(time.RFC3339Nano, tick.Cooldown)
			if err != nil {
				return nil, fmt.Errorf("invalid recorded cooldown for %s", tick.Ticker)
			}
			last[tick.Ticker] = at
		}
		if tick.GatePeak > 0 || tick.GateKnife > 0 || tick.GateWall > 0 {
			gates[tick.Ticker] = &gateCounts{peak: tick.GatePeak, knife: tick.GateKnife, wall: tick.GateWall, last: s.Ts}
		}
	}
	cfg := snapCfg(s)
	if err := applyCfgOverride(&cfg, override); err != nil {
		return nil, err
	}
	return decide(cfg, quotes, pos, s.Free, s.Total, func(string) int { return 1 }, last, s.Ts, avgp, scaled, s.Hurdle, peak, gates), nil
}
