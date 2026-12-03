package aistrat

import (
	"testing"
	"time"
)

func noBuyFixture(n int) []BarRecord {
	start := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	out := make([]BarRecord, n)
	for i := range out {
		out[i] = BarRecord{Ticker: "A", Bar: Bar{Time: start.Add(time.Duration(i) * 5 * time.Minute), Open: 100, High: 100.1, Low: 99.9, Close: 100}}
	}
	return out
}

func TestHistoricalNoBuyHasMatureLabelsAndTrainingNegatives(t *testing.T) {
	c := DefaultConfig()
	c.Labeling.LookaheadBars = 3
	c.AnalysisIntervalMin = 5
	a := NewDayAnalyzer(c, nil, nil)
	data := noBuyFixture(10)
	labels := a.noBuyLabels(data)
	if len(labels) != 7 {
		t.Fatalf("expected 7 mature labels, got %d", len(labels))
	}
	for i, l := range labels {
		if !l.NoBuy || l.Target != TargetHold || !l.LabelKnownAt.Equal(data[i+3].Bar.Time.Add(5*time.Minute)) {
			t.Fatal("label maturity/target lost")
		}
	}
	periods := a.NoBuyPeriods(data)
	if len(periods) != 1 || periods[0].Kind != "retrospective_label" {
		t.Fatalf("%+v", periods)
	}
	if len(a.TrainingBars(data)) < 7 {
		t.Fatal("no negative examples in training")
	}
	if len(a.NoBuyPeriods(data[:3])) != 0 {
		t.Fatal("incomplete future horizon labeled as loss")
	}
}

func TestNoBuyUsesNextOpenAndKnownCosts(t *testing.T) {
	c := DefaultConfig()
	c.Labeling.LookaheadBars = 2
	c.Labeling.NoBuyRoundTripPct = .3
	a := NewDayAnalyzer(c, nil, nil)
	bars := noBuyFixture(3)
	bars[0].Bar.Close = 90 // gap to next open is not a trade's profit
	if len(a.noBuyLabels(bars)) != 1 {
		t.Fatal("same-close entry fabricated profit across gap")
	}
	bars[2].Bar.High = 102
	if len(a.noBuyLabels(bars)) != 0 {
		t.Fatal("profitable opportunity incorrectly labeled no-buy")
	}
}

func TestTrainingLabelsRejectMissingCandlesAndCrossDatePairs(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Labeling.LookaheadBars = 2
	cfg.Reversal.Enabled = false
	a := NewDayAnalyzer(cfg, nil, nil)
	flat := noBuyFixture(3)
	flat[2].Bar.Time = flat[2].Bar.Time.Add(5 * time.Minute)
	if got := a.TrainingBars(flat); len(got) != 0 {
		t.Fatalf("labeled a missing future candle: %+v", got)
	}
	move := noBuyFixture(3)
	move[1].Bar.Low = 99
	move[2].Bar.High, move[2].Bar.Close = 104, 103
	if got := a.LabelBars(move); len(got) != 2 {
		t.Fatalf("positive control has %d labels", len(got))
	}
	move[2].Bar.Time = move[2].Bar.Time.Add(5 * time.Minute)
	if got := a.LabelBars(move); len(got) != 0 {
		t.Fatalf("selected a swing pair across a missing candle: %+v", got)
	}
	start := time.Date(2026, 10, 1, 23, 50, 0, 0, mskZone)
	for i := range move {
		move[i].Bar.Time = start.Add(time.Duration(i) * 5 * time.Minute)
	}
	if got := a.LabelBars(move); len(got) != 0 {
		t.Fatalf("selected a swing pair across the Moscow date: %+v", got)
	}
}
