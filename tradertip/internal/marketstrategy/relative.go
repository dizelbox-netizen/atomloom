// Package marketstrategy contains BACKTEST-only closed-market hypotheses.
// It has no broker, position, risk-limit or runtime strategy capability.
package marketstrategy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

type Series struct {
	Ticker          string
	IntervalMinutes int
	Candles         []moex.Candle
}

// Caller supplies only closed prefixes, capped before future observations.
// Evaluators must be deterministic and must not mutate input or retain state.
type Evaluator interface {
	ResearchDefinition() ([]byte, error)
	EvaluateMarketClosed(time.Time, []Series) (map[string]sessionstrategy.Decision, error)
}

type Config struct {
	Universe           []string
	IntervalMinutes    int
	LookbackBars       int
	SessionStartMinute int
	EntryEndMinute     int
	RoundTripCost      float64
	CostMargin         float64
	Control            string
	Seed               int
}

type RelativeStrength struct{ cfg Config }

var moscow = time.FixedZone("MSK", 3*60*60)
var tickerPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)

func DefaultConfig(universe []string) Config {
	return Config{Universe: append([]string(nil), universe...), IntervalMinutes: 5, LookbackBars: 12,
		SessionStartMinute: 600, EntryEndMinute: 1000, RoundTripCost: .003, CostMargin: 1.5, Control: "relative"}
}

func NewRelativeStrength(cfg Config) (*RelativeStrength, error) {
	if len(cfg.Universe) < 2 || len(cfg.Universe) > 40 || cfg.IntervalMinutes <= 0 || cfg.IntervalMinutes > 60 || cfg.LookbackBars < 2 || cfg.LookbackBars > 120 ||
		cfg.SessionStartMinute < 0 || cfg.EntryEndMinute <= cfg.SessionStartMinute || cfg.EntryEndMinute > 1440 ||
		!finite(cfg.RoundTripCost) || cfg.RoundTripCost <= 0 || cfg.RoundTripCost >= 1 || !finite(cfg.CostMargin) || cfg.CostMargin < 1 || cfg.CostMargin > 10 {
		return nil, fmt.Errorf("invalid closed-market configuration")
	}
	if cfg.Control != "relative" && cfg.Control != "absolute" && cfg.Control != "random" || cfg.Control == "random" && cfg.Seed <= 0 || cfg.Control != "random" && cfg.Seed != 0 {
		return nil, fmt.Errorf("invalid market selection control")
	}
	cfg.Universe = append([]string(nil), cfg.Universe...)
	sort.Strings(cfg.Universe)
	for i, ticker := range cfg.Universe {
		if !tickerPattern.MatchString(ticker) || i > 0 && ticker == cfg.Universe[i-1] {
			return nil, fmt.Errorf("invalid fixed market universe")
		}
	}
	return &RelativeStrength{cfg: cfg}, nil
}

func (r *RelativeStrength) ResearchDefinition() ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("missing market strategy")
	}
	return json.Marshal(struct {
		Schema        string
		Algorithm     string
		Configuration Config
		EntryEvent    string
		Exit          string
	}{
		"closed-market-relative-strength-v1", "causal_normalized_momentum_selection", r.cfg,
		"first_complete_session_window_or_changed_nonempty_eligible_pool_with_known_previous_clock",
		"own_momentum_nonpositive_or_causal_session_vwap_lost_independent_of_peers"})
}

func (*RelativeStrength) ResearchRequirements() sessionstrategy.ExecutionRequirements {
	return sessionstrategy.ExecutionRequirements{CashLongOnly: true, ExitWithoutProfitFloor: true, RequireHoldingLimit: true}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

type features struct {
	peer                      sessionstrategy.MarketPeer
	sessionKnown, windowKnown bool
	close                     float64
}

func (r *RelativeStrength) feature(cs []moex.Candle, index int) features {
	f := features{}
	if index < 0 {
		return f
	}
	c := cs[index]
	f.close = c.Close
	start := time.Date(c.Begin.In(moscow).Year(), c.Begin.In(moscow).Month(), c.Begin.In(moscow).Day(), 0, 0, 0, 0, moscow).Add(time.Duration(r.cfg.SessionStartMinute) * time.Minute)
	interval := time.Duration(r.cfg.IntervalMinutes) * time.Minute
	f.sessionKnown = cs[0].Begin.Equal(start)
	pv, volume := 0., 0.
	for i := 0; i <= index; i++ {
		if i > 0 && !cs[i].Begin.Equal(cs[i-1].Begin.Add(interval)) {
			f.sessionKnown = false
		}
		v := float64(cs[i].Volume)
		pv += (cs[i].High + cs[i].Low + cs[i].Close) / 3 * v
		volume += v
	}
	if !finite(pv) || !finite(volume) {
		f.sessionKnown = false
	}
	if f.sessionKnown && volume > 0 {
		f.peer.VWAP = pv / volume
	}
	if index < r.cfg.LookbackBars || cs[index-r.cfg.LookbackBars].Close <= 0 {
		return f
	}
	f.windowKnown = true
	for i := index - r.cfg.LookbackBars; i <= index; i++ {
		if cs[i].Volume <= 0 || i > index-r.cfg.LookbackBars && !cs[i].Begin.Equal(cs[i-1].Begin.Add(interval)) {
			f.windowKnown = false
		}
	}
	if !f.windowKnown {
		return f
	}
	anchor := cs[index-r.cfg.LookbackBars].Close
	f.peer.Momentum = c.Close/anchor - 1
	for i := index - r.cfg.LookbackBars + 1; i <= index; i++ {
		bar, previous := cs[i], cs[i-1].Close
		f.peer.ATR += math.Max(bar.High-bar.Low, math.Max(math.Abs(bar.High-previous), math.Abs(bar.Low-previous)))
	}
	f.peer.ATR /= float64(r.cfg.LookbackBars)
	if f.peer.ATR > 0 {
		f.peer.Normalized = (c.Close - anchor) / f.peer.ATR
	}
	if !finite(f.peer.Momentum) || !finite(f.peer.ATR) || !finite(f.peer.Normalized) {
		f.windowKnown = false
		f.peer.Momentum, f.peer.ATR, f.peer.Normalized = 0, 0, 0
	}
	return f
}

// Select preserves exact opportunity count across relative/random controls;
// it does not promise equal fills, exposure or independent observations.
func Select(control string, seed int, at time.Time, peers []sessionstrategy.MarketPeer) []string {
	if control != "relative" && control != "absolute" && control != "random" {
		return nil
	}
	var eligible []sessionstrategy.MarketPeer
	for _, p := range peers {
		if p.Eligible {
			eligible = append(eligible, p)
		}
	}
	if len(eligible) == 0 {
		return nil
	}
	sort.Slice(eligible, func(i, j int) bool { return eligible[i].Ticker < eligible[j].Ticker })
	if control == "absolute" {
		out := make([]string, len(eligible))
		for i, p := range eligible {
			out[i] = p.Ticker
		}
		return out
	}
	best := eligible[0]
	digest := func(ticker string) string {
		sum := sha256.Sum256([]byte("rs1-v1|" + strconv.Itoa(seed) + "|" + at.UTC().Format(time.RFC3339Nano) + "|" + ticker))
		return hex.EncodeToString(sum[:])
	}
	for _, p := range eligible[1:] {
		if control == "relative" && p.Normalized > best.Normalized || control == "random" && digest(p.Ticker) < digest(best.Ticker) {
			best = p
		}
	}
	return []string{best.Ticker}
}

func (r *RelativeStrength) EvaluateMarketClosed(at time.Time, input []Series) (map[string]sessionstrategy.Decision, error) {
	if r == nil || at.IsZero() || len(input) != len(r.cfg.Universe) {
		return nil, fmt.Errorf("explicit fixed market and close clock required")
	}
	byTicker := map[string][]moex.Candle{}
	day := at.In(moscow).Format("2006-01-02")
	interval := time.Duration(r.cfg.IntervalMinutes) * time.Minute
	for _, series := range input {
		if _, exists := byTicker[series.Ticker]; exists || series.IntervalMinutes != r.cfg.IntervalMinutes {
			return nil, fmt.Errorf("duplicate or mismatched market series")
		}
		for i, c := range series.Candles {
			if c.Begin.IsZero() || c.Begin.Add(interval).After(at) || i > 0 && !c.Begin.After(series.Candles[i-1].Begin) || c.Volume < 0 ||
				!finite(c.Open) || !finite(c.High) || !finite(c.Low) || !finite(c.Close) || c.Low <= 0 || c.High < c.Low || c.Open < c.Low || c.Open > c.High || c.Close < c.Low || c.Close > c.High {
				return nil, fmt.Errorf("invalid, forming or future market input")
			}
		}
		lo := len(series.Candles)
		for lo > 0 && series.Candles[lo-1].Begin.In(moscow).Format("2006-01-02") == day {
			lo--
		}
		byTicker[series.Ticker] = series.Candles[lo:len(series.Candles):len(series.Candles)]
	}
	decisions := map[string]sessionstrategy.Decision{}
	current, previous := map[string]features{}, map[string]features{}
	known, priorKnown := true, true
	bootstrap := true
	positive, priorPositive := 0, 0
	for _, ticker := range r.cfg.Universe {
		cs, exists := byTicker[ticker]
		if !exists {
			return nil, fmt.Errorf("market universe differs from definition")
		}
		d := sessionstrategy.Decision{Schema: sessionstrategy.DecisionSchema, At: at, SessionDay: day, Signal: strategy.Hold, SourceBars: len(cs), Reason: "market_history_unavailable"}
		if len(cs) == 0 || !cs[len(cs)-1].Begin.Add(interval).Equal(at) {
			known, priorKnown, bootstrap = false, false, false
			decisions[ticker] = d
			continue
		}
		cur := r.feature(cs, len(cs)-1)
		cur.peer.Ticker, cur.peer.At = ticker, at
		current[ticker] = cur
		d.VWAPProxy = cur.peer.VWAP
		// Own risk reductions do not require a contemporaneous peer bar.
		if cs[len(cs)-1].Volume > 0 && ((cur.windowKnown && cur.peer.Momentum <= 0) || (cur.sessionKnown && cur.peer.VWAP > 0 && cur.close <= cur.peer.VWAP)) {
			d.Signal, d.Score, d.Reason = strategy.Sell, -1, "market_own_momentum_or_vwap_exit"
		}
		if d.Signal == strategy.Hold && cur.sessionKnown && cur.windowKnown {
			d.Reason = "market_waiting_for_common_event"
		}
		decisions[ticker] = d
		if !cur.sessionKnown || !cur.windowKnown {
			known = false
		}
		if cur.windowKnown && cur.peer.Momentum > 0 {
			positive++
		}
		if len(cs) != r.cfg.LookbackBars+1 {
			bootstrap = false
		}
		prev := r.feature(cs, len(cs)-2)
		previous[ticker] = prev
		if !prev.sessionKnown || !prev.windowKnown {
			priorKnown = false
		}
		if prev.windowKnown && prev.peer.Momentum > 0 {
			priorPositive++
		}
	}
	holdReason := func(reason string) {
		for ticker, d := range decisions {
			if d.Signal == strategy.Hold {
				d.Reason = reason
				decisions[ticker] = d
			}
		}
	}
	if !known {
		for ticker, d := range decisions {
			if d.Signal == strategy.Hold && d.Reason == "market_waiting_for_common_event" {
				d.Reason = "market_peer_history_unavailable"
				decisions[ticker] = d
			}
		}
		return decisions, nil
	}
	minute := at.In(moscow).Hour()*60 + at.In(moscow).Minute()
	if minute > r.cfg.EntryEndMinute {
		holdReason("market_entry_time_closed")
		return decisions, nil
	}
	var peers []sessionstrategy.MarketPeer
	var eligible, prior []string
	majority := len(r.cfg.Universe)/2 + 1
	for _, ticker := range r.cfg.Universe {
		cur := current[ticker]
		cur.peer.Eligible = positive >= majority && cur.peer.ATR > 0 && cur.peer.Momentum >= r.cfg.CostMargin*r.cfg.RoundTripCost && cur.peer.VWAP > 0 && cur.close > cur.peer.VWAP
		peers = append(peers, cur.peer)
		if cur.peer.Eligible {
			eligible = append(eligible, ticker)
		}
		prev := previous[ticker]
		if priorKnown && priorPositive >= majority && prev.peer.ATR > 0 && prev.peer.Momentum >= r.cfg.CostMargin*r.cfg.RoundTripCost && prev.peer.VWAP > 0 && prev.close > prev.peer.VWAP {
			prior = append(prior, ticker)
		}
	}
	if len(eligible) == 0 {
		if positive < majority {
			holdReason("market_majority_not_positive")
		} else {
			holdReason("market_no_cost_floor_candidate")
		}
		return decisions, nil
	}
	if !bootstrap && !priorKnown {
		holdReason("market_previous_window_unknown")
		return decisions, nil
	}
	if priorKnown && strings.Join(eligible, "|") == strings.Join(prior, "|") {
		for _, ticker := range r.cfg.Universe {
			d := decisions[ticker]
			if d.Signal != strategy.Sell {
				d.Reason = "market_eligible_pool_unchanged"
			}
			decisions[ticker] = d
		}
		return decisions, nil
	}
	selected := Select(r.cfg.Control, r.cfg.Seed, at, peers)
	for _, ticker := range r.cfg.Universe {
		d := decisions[ticker]
		d.Market = &sessionstrategy.MarketContext{Schema: "closed-market-context-v1", At: at, PreviousKnown: priorKnown, Control: r.cfg.Control, Seed: r.cfg.Seed,
			Universe: append([]string(nil), r.cfg.Universe...), Eligible: append([]string(nil), eligible...), PreviousEligible: append([]string(nil), prior...), Selected: append([]string(nil), selected...), Peers: append([]sessionstrategy.MarketPeer(nil), peers...)}
		if d.Signal != strategy.Sell {
			d.Reason = "market_event_not_selected"
		}
		for _, winner := range selected {
			if ticker == winner {
				d.Signal, d.Score, d.Reason = strategy.Buy, 1, "market_transition_selected"
			}
		}
		decisions[ticker] = d
	}
	return decisions, nil
}
