package tune

import (
	"testing"
	"time"
	"tradertip/internal/trades"
)

func TestEntryDecisionContextUsesSignalHourInsteadOfFillHour(t *testing.T) {
	tr := historicalFixture(3, 16, 1, 20, 1.2)
	entry, err := time.Parse(time.RFC3339Nano, tr.EntryTime)
	if err != nil {
		t.Fatal(err)
	}
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: entry.Add(-10 * time.Minute), Ticker: tr.Ticker, Buy: true, ReferencePrice: tr.EntryPrice, Score: tr.Score, Vol: tr.Vol, RVOL: tr.EntryRvol, Drop: tr.EntryDrop, Turnover: tr.EntryTurnover, Breadth: tr.EntryBreadth, BreadthKnown: true, Regime: tr.Regime})
	if err != nil {
		t.Fatal(err)
	}
	tr.EntryDecision = d
	c, why := banditContextOf(tr)
	if why != "" || c.Hour != 15 {
		t.Fatalf("bandit used late-fill hour: %+v %s", c, why)
	}
	cell, ok := CellOf(tr)
	if !ok || cell.Hour != 15 {
		t.Fatal("analysis and bandit disagree on decision hour")
	}
}
