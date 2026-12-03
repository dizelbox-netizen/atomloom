package main

import (
	"testing"

	"tradertip/internal/backtest"
	"tradertip/internal/proactive"
)

func TestProactiveABUsesResolvedRejectionsAsDenominator(t *testing.T) {
	result := &backtest.BasketResult{
		Full:      backtest.Report{Trades: 1},
		Proactive: &proactive.Stats{Rejected: 5, RejectedPL: 70, RejectedWins: 1},
		RejectedOutcomes: &backtest.BasketRejectedOutcomeAudit{
			Plan:       backtest.BasketRejectedOutcomes{Candidates: 5, Resolved: 2, NetRub: 70},
			MonteCarlo: backtest.BasketRejectedOutcomes{Candidates: 2, Resolved: 2, NetRub: 40},
		},
	}
	got := abRunOf(result)
	if got.Rejected != 5 || got.RejMeasured != 2 || got.RejExpect != 35 || got.RejWins != 1 {
		t.Fatalf("incomplete cases or MC contaminated A/B stats: %+v", got)
	}
	result.RejectedOutcomes = nil
	legacy := abRunOf(result)
	if legacy.RejMeasured != 0 || legacy.RejExpect != 0 {
		t.Fatalf("legacy report implied measured samples: %+v", legacy)
	}
}
