package backtest

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestBasketTechnicalBuyVotesUseSameClosedBarCachedAndUncached(t *testing.T) {
	at := time.Date(2025, 6, 10, 10, 0, 0, 0, msk)
	bars := make([]moex.Candle, 29)
	for i := range bars {
		bars[i] = entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 100, 100)
		bars[i].High, bars[i].Low = 110, 98
	}
	bars[23].High, bars[23].Low = 100.1, 99.3 // Pattern only, before the channel's warmup.
	bars[24].High, bars[24].Low = 100.1, 99.3 // Pattern and channel near the bottom of its range.
	bars[26].Open, bars[26].Close, bars[26].High, bars[26].Low = 99.1, 99.1, 102, 99
	bars[27].Open, bars[27].Close, bars[27].High, bars[27].Low = 99.1, 106, 109.5, 99.1
	bars[28].Open, bars[28].Close, bars[28].High, bars[28].Low = 106, 106, 108, 104
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: bars, WarmupBars: 24}}
	p := entryCausalParams()
	p.MinScore, p.EntryJournal = .5, true
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"паттерны": true, "канал": true}})
	cache := PrecomputeSignals(set, stocks, p)
	if cache.InputError != "" || cache.ByTk["A"][23].NStrongBuy != 1 || cache.ByTk["A"][24].NStrongBuy != 2 {
		t.Fatalf("test candles produced different votes: %v %v", cache.InputError, cache.ByTk["A"])
	}
	baseline := RunBasket(set, stocks, p)
	p.MinTechnicalBuyVotes = 2
	plain := RunBasket(set, stocks, p)
	p.Signals = cache
	cached := RunBasket(set, stocks, p)
	for _, result := range []*BasketResult{plain, cached} {
		if result.Full.InputError != "" || result.EntryExecution.Filled != 1 || len(result.Trades) != 1 ||
			result.Admission.Rejected["technical_buy_votes"] != 1 {
			t.Fatal("vote gate did not deny one entry, allow the next and retain the exit", result.Full.InputError, result.EntryExecution, result.Trades, result.Admission)
		}
		events := result.Admission.Events
		if len(events) < 2 || events[0].Reason != "technical_buy_votes" || events[1].Reason != "scheduled" ||
			events[0].TechnicalBuyVotes == nil || *events[0].TechnicalBuyVotes != 1 ||
			events[1].TechnicalBuyVotes == nil || *events[1].TechnicalBuyVotes != 2 ||
			!events[0].SourceEnd.Equal(bars[24].Begin) || !events[1].DecisionAt.Equal(bars[25].Begin) {
			t.Fatal("vote audit lost closed-bar provenance", events)
		}
	}
	if !reflect.DeepEqual(plain.Admission, cached.Admission) || !reflect.DeepEqual(plain.Trades, cached.Trades) || plain.Cash != cached.Cash {
		t.Fatal("cached and uncached votes changed admissions or money")
	}
	if baseline.Full.InputError != "" || len(baseline.Admission.Events) == 0 ||
		baseline.Admission.Events[0].Reason != "scheduled" || baseline.Admission.Events[0].TechnicalBuyVotes != nil {
		t.Fatal("default vote gate or audit behavior changed", baseline.Admission)
	}
}

func TestBasketTechnicalBuyVotesRejectIncompatibleConfig(t *testing.T) {
	stocks, p := admissionFixture()
	p.MinTechnicalBuyVotes = 2
	set := strategy.NewSet(strategy.SetConfig{})
	for _, tc := range []struct {
		name string
		ind  interface{}
		edit func(*BasketParams, []BasketStock)
		want string
	}{
		{"other_strategy", entryOnceCausal{}, func(*BasketParams, []BasketStock) {}, "invalid_technical_buy_votes"},
		{"too_few_strategies", strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"канал": true}}), func(*BasketParams, []BasketStock) {}, "invalid_technical_buy_votes"},
		{"invalid_minimum", set, func(p *BasketParams, _ []BasketStock) { p.MinTechnicalBuyVotes = -1 }, "invalid_technical_buy_votes"},
		{"ai_entries", set, func(p *BasketParams, _ []BasketStock) { p.AIScoreMin = .7 }, "invalid_technical_buy_votes"},
		{"shorts", set, func(p *BasketParams, _ []BasketStock) { p.Short = true }, "invalid_technical_buy_votes"},
		{"unknown_source_clock", set, func(_ *BasketParams, s []BasketStock) { s[0].IntervalMinutes = 0 }, "technical_buy_votes_require_source_clock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := p
			input := append([]BasketStock(nil), stocks...)
			tc.edit(&params, input)
			r := RunBasket(tc.ind, input, params)
			if !strings.Contains(r.Full.InputError, tc.want) || r.Trades != nil || r.Cash != p.Initial {
				t.Fatal("vote gate did not reject incompatible inputs", r.Full.InputError, r.Trades, r.Cash)
			}
		})
	}
}
