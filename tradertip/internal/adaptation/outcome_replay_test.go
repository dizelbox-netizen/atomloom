package adaptation

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func replayOutcome(t *testing.T, id, ticker string, pnl float64, exit time.Time) trades.Trade {
	t.Helper()
	entry := exit.Add(-time.Minute)
	tr := trades.Trade{ID: id, Ticker: ticker, Qty: 1, EntryPrice: 100, ExitPrice: 100 + pnl, PnL: pnl, PnLPct: pnl, Win: pnl > 0, CommissionSource: "broker", EntryTime: entry.Format(time.RFC3339Nano), ExitTime: exit.Format(time.RFC3339Nano), PnLPctBasis: trades.LifecycleNotionalReturn, CashFlow: trades.NewLifecycleCash(ticker, false, 0, 0)}
	for i, leg := range []struct {
		price float64
		at    time.Time
	}{{100, entry}, {100 + pnl, exit}} {
		err := tr.CashFlow.Record(trades.LifecycleCashEvent{Entry: i == 0, Shares: 1, OriginalShares: 1, Price: leg.price, FeeSource: "broker", At: leg.at.Format(time.RFC3339Nano), OrderID: id + []string{"-entry", "-exit"}[i], RequestedShares: 1, CumulativeShares: 1, CumulativeNotional: leg.price})
		if err != nil {
			t.Fatal(err)
		}
	}
	return tr
}

func outcomeReplayFixture(t *testing.T) (Config, State, []trades.Trade, time.Time) {
	t.Helper()
	day := time.Date(2026, 11, 12, 0, 0, 0, 0, feedbackMSK)
	at := day.Add(14 * time.Hour)
	rows := []trades.Trade{
		replayOutcome(t, "old", "A", -10, day.Add(-time.Hour)), replayOutcome(t, "today1", "A", -5, day.Add(time.Hour)),
		replayOutcome(t, "today2", "B", 0, day.Add(2*time.Hour)), replayOutcome(t, "today3", "B", -2, day.Add(3*time.Hour)),
		replayOutcome(t, "today4", "A", -3, day.Add(4*time.Hour)),
	}
	state, err := ReplayAggregates(rows, day, map[string]time.Time{"A": day.Add(90 * time.Minute)}, at)
	if err != nil {
		t.Fatal(err)
	}
	_, admission := trades.PrepareLearningOutcomes(rows, at)
	state.DatasetSHA256 = admission.DatasetSHA256
	return Config{Streak: 2, Scale: .25, BlockWR: .5, MinTrades: 1}, state, rows, at
}

func TestAdaptiveOutcomeReplayHandCalculatedDayResetAndZero(t *testing.T) {
	c, s, rows, at := outcomeReplayFixture(t)
	if s.Observations != 5 || s.Wins != 1 || s.Losses != 4 || s.LossStreak != 2 || s.Tickers["A"] != (Statistic{N: 1, PnL: -3}) || s.Tickers["B"] != (Statistic{N: 2, Wins: 1, PnL: -2}) {
		t.Fatal(s)
	}
	view, err := CaptureVerified(c, s, rows, at)
	if err != nil {
		t.Fatal(err)
	}
	block, scale, err := view.ReadNative("A", at)
	if err != nil || !block || scale != .25 {
		t.Fatal(block, scale, err)
	}
	block, scale, err = view.ReadNative("B", at)
	if err != nil || block || scale != .25 {
		t.Fatal(block, scale, err)
	}
	if view.Info().FeedbackPolicyVersion != FeedbackPolicyVersion {
		t.Fatal(view.Info())
	}
	read, err := Parse(view.Artifact())
	if err != nil || read.VerifyOutcomes(rows, at) != nil {
		t.Fatal(err)
	}
}

func TestAdaptiveOutcomeReplayCanonicalOrderAndNewDay(t *testing.T) {
	_, s, rows, at := outcomeReplayFixture(t)
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	got, err := ReplayAggregates(rows, s.Day, s.TickerResets, at)
	if err != nil || !SameAggregates(s, got) {
		t.Fatal(got, err)
	}
	got, err = ReplayAggregates(rows, s.Day.AddDate(0, 0, 1), s.TickerResets, at.AddDate(0, 0, 1))
	if err != nil || got.LossStreak != 0 || got.Wins != s.Wins || !reflect.DeepEqual(got.Tickers, s.Tickers) {
		t.Fatal(got, err)
	}
}

func TestAdaptiveOutcomeReplayRejectsCoherentAggregateReplacements(t *testing.T) {
	c, s, rows, at := outcomeReplayFixture(t)
	for _, kind := range []string{"streak", "ticker-pnl", "winner", "reset", "latest"} {
		t.Run(kind, func(t *testing.T) {
			raw, _ := json.Marshal(s)
			var changed State
			_ = json.Unmarshal(raw, &changed)
			switch kind {
			case "streak":
				changed.LossStreak = 0
			case "ticker-pnl":
				v := changed.Tickers["A"]
				v.PnL = 3
				changed.Tickers["A"] = v
			case "winner":
				changed.Wins++
				changed.Losses--
				v := changed.Tickers["A"]
				v.Wins++
				changed.Tickers["A"] = v
			case "reset":
				changed.TickerResets["A"] = at
			case "latest":
				changed.LatestOutcomeAt = at
			}
			untrusted, err := captureVersion(FeedbackPolicyVersion, c, changed)
			if err != nil {
				t.Fatal("negative control must be structurally valid", err)
			}
			if untrusted.VerifyOutcomes(rows, at) == nil {
				t.Fatal("consistent snapshot values replaced source statistics", kind)
			}
		})
	}
}

func TestAdaptiveOutcomeReplayRetainsObservedHoldsAndLegacyRules(t *testing.T) {
	c, s, rows, at := outcomeReplayFixture(t)
	s.NeedsRebuild = true
	current, err := CaptureVerified(c, s, rows, at)
	if err != nil {
		t.Fatal(err)
	}
	block, scale, err := current.ReadNative("B", at)
	if err != nil || !block || scale != 0 {
		t.Fatal("source math cleared an observed hold", err)
	}
	legacy, err := Capture(c, s)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.VerifyOutcomes(rows, at) == nil || legacy.Info().FeedbackPolicyVersion != 0 {
		t.Fatal("legacy snapshot acquired current aggregate proof")
	}
	oldRule, _ := legacy.RuleDefinition()
	newRule, _ := current.RuleDefinition()
	if oldRule.ID() == newRule.ID() {
		t.Fatal("changed feedback policy kept the old rule identity")
	}
	for _, rule := range []*RuleDefinition{oldRule, newRule} {
		parsed, err := ParseRuleDefinition(rule.Artifact())
		if err != nil || parsed.ID() != rule.ID() {
			t.Fatal(err)
		}
	}
}

func TestAdaptiveOutcomeReplayRejectsFutureDuplicateAndInvalidDay(t *testing.T) {
	_, s, rows, at := outcomeReplayFixture(t)
	for _, kind := range []string{"future", "duplicate", "day", "reset"} {
		list := append([]trades.Trade(nil), rows...)
		day := s.Day
		resets := map[string]time.Time{}
		switch kind {
		case "future":
			list[0].ExitTime = at.Add(time.Hour).Format(time.RFC3339Nano)
		case "duplicate":
			list = append(list, list[0])
		case "day":
			day = day.Add(time.Hour)
		case "reset":
			resets["A"] = at.Add(time.Hour)
		}
		if _, err := ReplayAggregates(list, day, resets, at); err == nil {
			t.Fatal("invalid feedback source admitted", kind)
		}
	}
}
