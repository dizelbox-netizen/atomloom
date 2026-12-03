package model

import (
	"testing"
	"time"
	"tradertip/internal/trades"
)

func TestEntryDecisionModelUsesDecisionWeekdayAndRejectsAlteredFeatures(t *testing.T) {
	tr := mkWin("SBER")
	tr.EntryTime, tr.ExitTime = "2026-11-03T00:30:00+03:00", "2026-11-03T01:30:00+03:00"
	at, _ := time.Parse(time.RFC3339Nano, "2026-11-02T23:59:00+03:00")
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: at, Ticker: tr.Ticker, Buy: true, ReferencePrice: tr.EntryPrice, Score: tr.Score, Vol: tr.Vol, RVOL: tr.EntryRvol, Drop: tr.EntryDrop, Regime: tr.Regime, Ind: tr.Ind, Strats: tr.EntryStrats})
	if err != nil {
		t.Fatal(err)
	}
	tr.EntryDecision = d
	tr = syntheticOutcomeCash(tr)
	exit, _ := time.Parse(time.RFC3339Nano, tr.ExitTime)
	if reason := trainingExclusion(tr, exit); reason != "" {
		t.Fatal("invalid positive control", reason)
	}
	if FeaturesFromTrade(tr).Weekday != time.Monday {
		t.Fatal("model used execution-day information instead of decision time")
	}
	tr.Ind[0] = -.7
	if reason := trainingExclusion(tr, exit); reason != "invalid_entry_decision" {
		t.Fatal("altered vector still admitted", reason)
	}
}
