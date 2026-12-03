package adaptation

// Deterministic feedback arithmetic. These functions have no broker, clock,
// owner-limit mutation, training, persistence or execution authority.
import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"tradertip/internal/trades"
)

const FeedbackPolicyVersion = 2

var feedbackMSK = time.FixedZone("MSK", 3*60*60)

func FeedbackDay(at time.Time) time.Time {
	if at.IsZero() {
		return time.Time{}
	}
	at = at.In(feedbackMSK)
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, feedbackMSK)
}

// ReplayAggregates uses closing-time order, with ID as the deterministic tie
// break. A zero net outcome retains the native non-loss convention. Global
// counts include all rows; ticker resets affect only their ticker table. The
// loss streak includes only the represented MSK day, never an arrival order.
// Financial admission is separate; callers of this arithmetic primitive must
// provide owned, previously admitted observations.
func ReplayAggregates(rows []trades.Trade, day time.Time, resets map[string]time.Time, asOf time.Time) (State, error) {
	var empty State
	if asOf.IsZero() || len(rows) > 10000 || len(resets) > 10000 || !day.IsZero() && (!day.Equal(FeedbackDay(day)) || day.After(asOf)) {
		return empty, fmt.Errorf("feedback replay day, cutoff or budget invalid")
	}
	type observation struct {
		id, ticker string
		exit       time.Time
		pnl        float64
	}
	ordered := make([]observation, 0, len(rows))
	seen := map[string]bool{}
	for _, tr := range rows {
		exit, err := time.Parse(time.RFC3339Nano, tr.ExitTime)
		if err != nil || exit.IsZero() || exit.After(asOf) || strings.TrimSpace(tr.ID) == "" || strings.TrimSpace(tr.Ticker) == "" || seen[tr.ID] || !finite(tr.PnL) {
			return empty, fmt.Errorf("feedback observation is unavailable, repeated or invalid")
		}
		seen[tr.ID] = true
		ordered = append(ordered, observation{tr.ID, tr.Ticker, exit, tr.PnL})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if !ordered[i].exit.Equal(ordered[j].exit) {
			return ordered[i].exit.Before(ordered[j].exit)
		}
		return ordered[i].id < ordered[j].id
	})
	s := State{Day: day, Observations: len(rows), Tickers: map[string]Statistic{}, TickerResets: map[string]time.Time{}}
	for ticker, reset := range resets {
		if strings.TrimSpace(ticker) == "" || reset.IsZero() || reset.After(asOf) {
			return empty, fmt.Errorf("feedback ticker reset unavailable")
		}
		s.TickerResets[ticker] = reset.UTC()
	}
	if len(ordered) > 0 {
		s.LatestOutcomeAt = ordered[len(ordered)-1].exit.UTC()
		latestDay := FeedbackDay(s.LatestOutcomeAt)
		if s.Day.IsZero() {
			s.Day = latestDay
		} else if latestDay.After(s.Day) {
			return empty, fmt.Errorf("feedback day precedes an admitted outcome")
		}
	}
	for _, o := range ordered {
		if o.pnl < 0 {
			s.Losses++
		} else {
			s.Wins++
		}
		if !o.exit.Before(s.Day) {
			if o.pnl < 0 {
				s.LossStreak++
			} else {
				s.LossStreak = 0
			}
		}
		if reset, ok := resets[o.ticker]; ok && !o.exit.After(reset) {
			continue
		}
		v := s.Tickers[o.ticker]
		v.N++
		v.PnL += o.pnl
		if !finite(v.PnL) {
			return empty, fmt.Errorf("feedback aggregate overflow")
		}
		if o.pnl >= 0 {
			v.Wins++
		}
		s.Tickers[o.ticker] = v
	}
	return s, nil
}

func SameAggregates(a, b State) bool {
	return a.Day.Equal(b.Day) && a.Wins == b.Wins && a.Losses == b.Losses && a.LossStreak == b.LossStreak && a.Observations == b.Observations && a.LatestOutcomeAt.Equal(b.LatestOutcomeAt) && reflect.DeepEqual(a.Tickers, b.Tickers) && reflect.DeepEqual(a.TickerResets, b.TickerResets)
}

// VerifyOutcomes checks current-policy dataset identity and source-derived
// aggregates. Observed quarantine/configuration flags remain conservative
// observations; this cannot prove omitted admission events or clear a hold.
func (s *Snapshot) VerifyOutcomes(rows []trades.Trade, asOf time.Time) error {
	if s == nil || s.state.Version != FeedbackPolicyVersion || !s.AvailableAt(asOf) {
		return fmt.Errorf("current available feedback snapshot required; legacy replay has no aggregate source coverage")
	}
	accepted, admission := trades.PrepareLearningOutcomes(rows, asOf)
	if len(accepted) != len(rows) || admission.DatasetSHA256 != s.state.State.DatasetSHA256 {
		return fmt.Errorf("feedback dataset differs from exact admitted outcomes")
	}
	expected, err := ReplayAggregates(accepted, s.state.State.Day, s.state.State.TickerResets, asOf)
	if err != nil {
		return err
	}
	if !SameAggregates(expected, s.state.State) {
		return fmt.Errorf("feedback aggregates differ from original admitted outcomes")
	}
	return nil
}

func CaptureVerified(config Config, state State, rows []trades.Trade, asOf time.Time) (*Snapshot, error) {
	s, err := captureVersion(FeedbackPolicyVersion, config, state)
	if err != nil {
		return nil, err
	}
	if err = s.VerifyOutcomes(rows, asOf); err != nil {
		return nil, err
	}
	return s, nil
}
