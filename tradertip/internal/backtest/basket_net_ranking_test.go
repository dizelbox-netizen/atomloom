package backtest

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestBasketNetRankingFitsKnownSessionsAndExcludesCutoff(t *testing.T) {
	cutoff := time.Date(2026, 1, 12, 0, 0, 0, 0, msk)
	r := &BasketResult{}
	for i, label := range []struct {
		at     time.Time
		ticker string
		net    float64
	}{
		{cutoff.Add(-48 * time.Hour), "A", 10},
		{cutoff.Add(-47 * time.Hour), "A", 20},
		{cutoff.Add(-24 * time.Hour), "A", -5},
		{cutoff, "A", 70},
		{cutoff.Add(-24 * time.Hour), "B", 9},
	} {
		r.Trades = append(r.Trades, Trade{Ticker: label.ticker, ExitTime: i,
			Financials: &TradeFinancials{EntryNotional: 100, NetPnL: label.net, Commission: 1, GrossPnL: label.net + 1}})
		r.ExitEvents = append(r.ExitEvents, BasketExitEvent{Ticker: label.ticker, ExecutionBar: i,
			Shares: 1, Status: "filled", AvailableAt: label.at})
	}
	model, err := FitBasketNetRanking(r, strings.Repeat("a", 64), cutoff, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := model.Estimates[0]; got.Ticker != "A" || got.Sessions != 2 || got.ClosedTrades != 3 ||
		math.Abs(got.MeanNetReturn-.05) > 1e-12 {
		t.Fatal("expected equal-weighted daily means, excluding the cutoff event", got)
	}
	cfg := BasketQualityConfig{Rule: "net_expectation", NetRanking: &model}
	for _, tc := range []struct {
		ticker, reason string
		at             time.Time
	}{
		{"A", "", cutoff},
		{"A", "net_estimate_not_yet_available", cutoff.Add(-time.Nanosecond)},
		{"B", "insufficient_net_estimate_sessions", cutoff},
		{"C", "net_estimate_missing", cutoff},
	} {
		got := AssessBasketEntryQuality(cfg, tc.ticker, tc.at, 5, nil, clockParams().Cost, 0, 0)
		if got.Allowed != (tc.reason == "") || got.Reason != tc.reason {
			t.Fatalf("unexpected score for %s: %+v", tc.ticker, got)
		}
	}
	r.ExitEvents = append(r.ExitEvents, r.ExitEvents[0])
	if _, err := FitBasketNetRanking(r, strings.Repeat("a", 64), cutoff, 2); err == nil {
		t.Fatal("duplicate terminal execution was accepted")
	}
}

func TestBasketNetRankingChangesCapitalPriorityAndCanChooseCash(t *testing.T) {
	fine := clockTape(15)
	at := fine[0].Begin
	stocks := []BasketStock{clockStock("A", fine), clockStock("B", fine)}
	p := clockParams()
	p.MaxPositions, p.Intraday = 1, true
	p.RequireSessionCalendar = true
	p.SessionCalendar = calendarFixture(t, calendarRecord(at, at.Add(2*time.Hour)))
	run := func() *BasketResult {
		t.Helper()
		r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, stocks, p)
		if r.Full.InputError != "" || r.Clock == nil {
			t.Fatal(r.Full.InputError)
		}
		return r
	}
	if r := run(); len(r.Clock.Orders) != 1 || r.Clock.Orders[0].Ticker != "A" || r.Clock.Orders[0].Filled == 0 {
		t.Fatal("fixture requires A to win the original ranking", r.Clock.Orders)
	}
	model := &BasketNetRanking{TrainedBefore: at, TrainingResultID: strings.Repeat("b", 64), MinimumSessions: 2,
		Estimates: []BasketNetEstimate{{"A", 2, 2, .001}, {"B", 2, 2, .002}}}
	p.EntryQuality = &BasketQualityConfig{Rule: "net_expectation", NetRanking: model}
	if r := run(); len(r.Clock.Orders) != 1 || r.Clock.Orders[0].Ticker != "B" || r.Clock.Orders[0].Filled == 0 {
		t.Fatal("after-cost estimate did not take priority for the same scarce slot", r.Clock.Orders)
	}
	model.Estimates[0].MeanNetReturn, model.Estimates[1].MeanNetReturn = -.001, 0
	if r := run(); len(r.Clock.Orders) != 0 || r.Cash != p.Initial || r.EntryQuality.Rejected["nonpositive_net_expectation"] != 2 {
		t.Fatal("nonpositive estimates should leave the account in cash", r.EntryQuality)
	}
}

func TestBasketNetRankingUsesSignalWindowThroughSubmissionDelay(t *testing.T) {
	cutoff := time.Date(2026, 1, 12, 0, 0, 0, 0, msk)
	r := &BasketResult{Clock: &BasketClockAudit{SignalMinutes: map[string]int{"A": 5}}}
	for day := 1; day <= 2; day++ {
		morning := cutoff.AddDate(0, 0, -day).Add(11*time.Hour + 50*time.Minute)
		for _, entry := range []struct {
			signal time.Time
			net    float64
		}{{morning, 1}, {morning.Add(2 * time.Hour), -2}} {
			index := len(r.Trades) * 2
			asked := entry.signal.Add(10 * time.Minute)
			r.EntryEvents = append(r.EntryEvents, BasketEntryEvent{Ticker: "A", SignalBarBegin: entry.signal,
				ExecutionBar: index, RequestAt: asked, AvailableAt: asked.Add(time.Minute), Shares: 1, Reason: "filled"})
			r.ExitEvents = append(r.ExitEvents, BasketExitEvent{Ticker: "A", ExecutionBar: index + 1,
				AvailableAt: asked.Add(5 * time.Minute), Shares: 1, Status: "filled"})
			r.Trades = append(r.Trades, Trade{Ticker: "A", EntryTime: index, ExitTime: index + 1,
				Financials: &TradeFinancials{EntryNotional: 100, NetPnL: entry.net, Commission: .25, GrossPnL: entry.net + .25}})
		}
	}
	id := strings.Repeat("c", 64)
	rank, err := FitBasketWindowNetRanking(r, id, cutoff, 2, 120)
	if err != nil || len(rank.Windows) != 2 {
		t.Fatal(rank, err)
	}
	cfg := BasketQualityConfig{Rule: "net_expectation", NetRanking: &rank}
	for _, pc := range []struct {
		hour   int
		reason string
	}{{11, ""}, {12, "nonpositive_net_expectation"}, {14, "net_estimate_missing"}} {
		got := AssessBasketEntryQuality(cfg, "A", cutoff.Add(time.Duration(pc.hour)*time.Hour), 5, nil, clockParams().Cost, 0, 0)
		if got.Reason != pc.reason || got.Allowed != (pc.reason == "") {
			t.Fatalf("wrong estimate for hour %d: %+v", pc.hour, got)
		}
	}
	r.EntryEvents[0].RequestAt = r.EntryEvents[0].SignalBarBegin
	if _, err := FitBasketWindowNetRanking(r, id, cutoff, 2, 120); err == nil {
		t.Fatal("accepted an order requested before its signal was available")
	}
}
