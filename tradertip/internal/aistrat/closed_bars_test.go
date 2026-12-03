package aistrat

import (
	"math"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestClosedBarsHandComputedCoverageAndOHLCV(t *testing.T) {
	b := denseRegressionBars()[:6]
	at := b[5].Time.Add(time.Minute)
	out, r, err := ResampleClosed(b, 1, 5, at)
	if err != nil || len(out) != 1 || r.Complete != 1 || r.Incomplete != 1 || out[0].DurationMinutes != 5 {
		t.Fatal("coverage", r, err)
	}
	want := b[0]
	want.Time = marketBucket(want.Time, 5)
	want.DurationMinutes = 5
	want.Volume = 0
	for _, v := range b[:5] {
		want.Volume += v.Volume
		want.Close = v.Close
		if v.High > want.High {
			want.High = v.High
		}
		if v.Low < want.Low {
			want.Low = v.Low
		}
	}
	if !reflect.DeepEqual(out[0], want) || !r.LatestAvailableAt.Equal(b[0].Time.Add(5*time.Minute)) {
		t.Fatal("manual aggregate differs", out, want)
	}
}

func TestClosedBarsIgnoreFormingFutureAndNeverMutateInput(t *testing.T) {
	b := denseRegressionBars()[:12]
	saved := append([]Bar(nil), b...)
	asOf := b[5].Time.Add(-time.Nanosecond)
	out, r, err := ResampleClosed(b, 1, 5, asOf)
	if err != nil || len(out) != 0 || r.ClosedSource != 4 || r.FormingOrFuture != 8 || !reflect.DeepEqual(b, saved) {
		t.Fatal(r, err)
	}
	out, _, err = ResampleClosed(b, 1, 5, b[5].Time)
	if err != nil || len(out) != 1 {
		t.Fatal("exact closing boundary not admitted", err)
	}
	b[11].Close = math.NaN() // future unobserved values cannot contaminate a past prefix
	if out, _, err = ResampleClosed(b, 1, 5, b[5].Time); err != nil || len(out) != 1 {
		t.Fatal("future suffix affected closed prefix", err)
	}
}

func TestClosedBarsRejectDuplicatesOrderIntervalsAndInvalidPrices(t *testing.T) {
	for _, alter := range []func([]Bar){func(b []Bar) { b[2].Time = b[1].Time }, func(b []Bar) { b[2].Time = b[0].Time }, func(b []Bar) { b[1].DurationMinutes = 5 }, func(b []Bar) { b[1].Low = 200 }, func(b []Bar) { b[1].Time = b[1].Time.Add(time.Second) }} {
		b := denseRegressionBars()[:10]
		alter(b)
		if out, _, err := ResampleClosed(b, 1, 5, b[len(b)-1].Time.Add(time.Minute)); err == nil || out != nil {
			t.Fatal("bad closed source accepted")
		}
	}
	if _, _, err := ResampleClosed(denseRegressionBars(), 5, 1, time.Now()); err == nil {
		t.Fatal("invented finer observations")
	}
}

func TestClosedBarsMoscowGridAndExplicitCoarserSource(t *testing.T) {
	base := time.Date(2018, 1, 10, 10, 0, 0, 0, mskZone)
	var b []Bar
	for i := 0; i < 4; i++ {
		b = append(b, Bar{DurationMinutes: 5, Time: base.Add(time.Duration(i) * 5 * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 10})
	}
	out, r, err := ResampleClosed(b, 5, 10, base.Add(20*time.Minute))
	if err != nil || len(out) != 2 || r.Incomplete != 0 || !out[0].Time.Equal(base) || out[0].Volume != 20 {
		t.Fatal(out, r, err)
	}
}

func TestClosedBarsPrefixReplayIsStableAndSignalsHaveProvenance(t *testing.T) {
	s := historicalReplayModel(t, 2017)
	bars := replayRegressionBars()
	prefix := s.ReplayBars("A", bars[:503])
	full := s.ReplayBars("A", bars)
	if len(prefix) == 0 || len(full) < len(prefix) {
		t.Fatal("fixture lacks replay")
	}
	buy := false
	for i, p := range prefix {
		step := time.Duration(s.cfg.AnalysisIntervalMin) * time.Minute
		if !p.T.Equal(p.BarBegin.Add(step)) || !p.ValidUntil.Equal(p.T.Add(step)) || p.ModelID == "" || !reflect.DeepEqual(p, full[i]) {
			t.Fatal("noncausal or unstable replay", p)
		}
		buy = buy || p.Dir == 1
	}
	if !buy {
		t.Fatal("causally fitted positive-control model never produced a signal")
	}
}

func TestClosedBarsUnknownAndFutureCalibrationCannotSupplyPastSignal(t *testing.T) {
	s := historicalReplayModel(t, 2017)
	s.mdl.fit = nil
	for _, sig := range s.ReplayBars("A", replayRegressionBars()) {
		if sig.Dir != 0 || sig.Reason != "model_training_provenance_missing" {
			t.Fatal("unknown lineage admitted", sig)
		}
	}
	s = historicalReplayModel(t, 2017)
	val := makeSyntheticVal(60)
	for i := range val {
		val[i].LabelKnownAt = val[i].Bar.Time.Add(time.Hour)
	}
	s.mdl.Calibrate(val) // calibration labels are from 2026, after the 2018 replay
	for _, sig := range s.ReplayBars("A", replayRegressionBars()) {
		if sig.Dir != 0 || sig.Reason != "model_inputs_not_available_at_prediction" {
			t.Fatal("future calibration admitted", sig)
		}
	}
}

func TestClosedBarsFitLineageRoundTripAndScoringDoesNotChangeIt(t *testing.T) {
	s := historicalReplayModel(t, 2017)
	before := cloneFit(s.mdl.fit)
	if before == nil {
		t.Fatal("fit did not retain label lineage")
	}
	s.mdl.Evaluate(makeSyntheticVal(60))
	if !reflect.DeepEqual(before, s.mdl.fit) {
		t.Fatal("scoring changed fitted lineage")
	}
	path := filepath.Join(t.TempDir(), "m.json")
	if err := s.mdl.SaveModel(path); err != nil {
		t.Fatal(err)
	}
	n := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	if err := n.LoadModel(path); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(n.fit, before) {
		t.Fatal("saved model lost training availability")
	}
	core, err := n.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	read, err := ParseModelSnapshot(core.Artifact())
	if err != nil || !reflect.DeepEqual(read.model.fit, before) {
		t.Fatal("core snapshot lost lineage", err)
	}
}

func TestClosedBarsCurrentObservationClearsStaleAndFailedRecommendations(t *testing.T) {
	s := historicalReplayModel(t, 2017)
	bars := replayRegressionBars()
	at := historicalCoverageEnd(bars, 1)
	r := s.ProcessCandlesAt("A", bars, 1, at)
	if r == nil || r.Action != "BUY" || !r.Time.Equal(at) || r.DataAvailableAt.IsZero() || r.DataAvailableAt.After(r.Time) {
		t.Fatal("valid observation not published atomically", r)
	}
	r = s.ProcessCandlesAt("A", bars, 1, at.Add(6*time.Minute))
	if r.Action != "HOLD" || s.recs["A"].Action != "HOLD" || r.VetoReason == "" {
		t.Fatal("stale signal survived")
	}
	bars[2].Time = bars[1].Time
	r = s.ProcessCandlesAt("A", bars, 1, at)
	if r.Action != "HOLD" || r.Coverage.Complete != 0 {
		t.Fatal("invalid source retained an old signal")
	}
}

func TestClosedBarsDurationPersistsInRawObservation(t *testing.T) {
	s := historicalReplayModel(t, 2017)
	recs := s.AnalyzeBars("A", replayRegressionBars())
	if len(recs) == 0 {
		t.Fatal("no records")
	}
	r, ok := decodeLine("A", encodeLine(recs[0]))
	if !ok || r.Bar.DurationMinutes != 5 || r.Observation.IntervalMinutes != 5 {
		t.Fatal("physical interval lost")
	}
}
func TestNativeResearchCloseIgnoresOnlyBinaryRounding(t *testing.T) {
	begin := time.Date(2026, 11, 26, 17, 35, 0, 0, time.UTC)
	raw := []Bar{{Time: begin, Close: 1.265, Volume: 1}}
	end := begin.Add(time.Minute)
	if issue := nativeResearchCloseIssue(raw, 1, end, 1.2650000000000001); issue != "" {
		t.Fatalf("the same quoted close failed reconciliation: %s", issue)
	}
	if issue := nativeResearchCloseIssue(raw, 1, end, 1.265000001); issue == "" {
		t.Fatal("a one-nanoruble difference passed reconciliation")
	}
}
