package aistrat

import (
	"testing"
	"time"
)

// These tests use only pre-fix APIs and can run on the frozen previous source.
func TestClosedBarRegressionIncompleteTailIsNotFullCandle(t *testing.T) {
	if n := len(resampleBarsToMin(denseRegressionBars()[:6], 5)); n != 1 {
		t.Fatal("partial tail was emitted as a full candle", n)
	}
}

func TestClosedBarRegressionMissingSourceSlotInvalidatesBucket(t *testing.T) {
	b := denseRegressionBars()[:10]
	b = append(append([]Bar(nil), b[:2]...), b[3:]...)
	if n := len(resampleBarsToMin(b, 5)); n != 1 {
		t.Fatal("missing source minute was silently accepted", n)
	}
}

func TestClosedBarRegressionAggregateHasBucketStart(t *testing.T) {
	b := denseRegressionBars()[:10]
	b[0].Time = b[0].Time.Add(time.Minute)
	b = b[:1]
	if n := len(resampleBarsToMin(b, 5)); n != 0 {
		t.Fatal("leading fragment masquerades as an aligned full bar", n)
	}
}

func historicalReplayModel(t *testing.T, year int) *AIStrategy {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.AnalysisIntervalMin = 5
	cfg.MinGate.Enabled = false
	cfg.Model.Trees = 3
	cfg.Model.Depth = 1
	s := NewAIStrategy(cfg, nil)
	rows := makeSyntheticVal(40)
	for i := range rows {
		rows[i].Target = TargetBuy
		rows[i].Bar.Time = time.Date(year, 1, 1, 10, i, 0, 0, time.UTC)
		rows[i].LabelKnownAt = rows[i].Bar.Time.Add(time.Hour)
	}
	if err := s.mdl.train(rows, true); err != nil {
		t.Fatal(err)
	}
	return s
}

func replayRegressionBars() []Bar {
	b := denseRegressionBars()
	var out []Bar
	for offset := 0; offset < 4; offset++ {
		for _, bar := range b {
			bar.Time = bar.Time.Add(time.Duration(offset*len(b)) * time.Minute)
			out = append(out, bar)
		}
	}
	return out
}

func TestClosedBarRegressionSignalCannotPrecedeContributingPrices(t *testing.T) {
	s := historicalReplayModel(t, 2017)
	bars := replayRegressionBars()
	signals := s.ReplayBars("A", bars)
	if len(signals) == 0 {
		t.Fatal("fixture has no analysis signals")
	}
	firstPossible := bars[0].Time.Add(60 * 5 * time.Minute)
	if signals[0].T.Before(firstPossible) {
		t.Fatal("signal timestamp predates its full analysis candle", signals[0].T, firstPossible)
	}
}

func TestClosedBarRegressionFutureTrainedModelCannotPredictPast(t *testing.T) {
	s := historicalReplayModel(t, 2019)
	for _, sig := range s.ReplayBars("A", replayRegressionBars()) {
		if sig.Dir != 0 {
			t.Fatal("model fitted on future labels supplied a past signal")
		}
	}
}
