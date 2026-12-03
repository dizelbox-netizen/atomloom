package main

import (
	"testing"
	"time"
)

// Runs unchanged against the frozen pre-fix source. This fixture contains
// producer assertions only; it intentionally has no independent issuer trust.
func TestReleaseAuthorityRegressionProducerCannotSelfApprove(t *testing.T) {
	now := time.Now()
	r := AI2Rec{SchemaVersion: "causal-v2", ValidationStatus: "complete", ExecutionApproval: "approved", AsOf: now.Add(-time.Minute), ValidUntil: now.Add(time.Minute), Confidence: .9, Direction: 1, ExpectedReturn: .01, MetaPass: true}
	t.Run("record", func(t *testing.T) {
		if r.entryEligible(now) {
			t.Fatal("producer assertions authorized execution without independent release")
		}
	})
	a := &AI2{data: &ai2File{Tickers: map[string]AI2Rec{"A": r}}}
	t.Run("module", func(t *testing.T) {
		if ai2StrategySignal(a)("A").Fired {
			t.Fatal("unsigned producer enabled the AI2 strategy")
		}
	})
	t.Run("forecast", func(t *testing.T) {
		if ai2ProgSignal(a)("A").Fired {
			t.Fatal("unsigned producer enabled the AI2 forecast strategy")
		}
	})
	t.Run("restored buffer", func(t *testing.T) {
		b := newForecastBuffer()
		b.tasks["A"] = &aiBufTask{Ticker: "A", Source: "ai2", Signal: "BUY", Score: .9, EntryAt: now.Add(-time.Second), ValidUntil: now.Add(time.Minute)}
		if _, _, _, ok := b.offerEntry("A", now); ok {
			t.Fatal("persisted AI2 source/time labels restored authority without independent release")
		}
	})
}
