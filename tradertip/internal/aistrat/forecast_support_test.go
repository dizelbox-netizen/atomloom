package aistrat

import (
	"math"
	"testing"
	"time"
)

func forecastSupportProfile(days, bars, lastBars int) *shapeProfile {
	var history []dayL
	for i := 0; i < days; i++ {
		d := dayL{date: time.Date(2026, 8, 1+i, 0, 0, 0, 0, mskZone)}
		d.dow = d.date.Weekday()
		n := bars
		if i == days-1 && lastBars > 0 {
			n = lastBars
		}
		for j := 0; j < n; j++ {
			d.closes, d.mins = append(d.closes, 100+float64(j)*.01), append(d.mins, 600+j*5)
		}
		history = append(history, d)
	}
	return buildShapeProfile("SBER", history, 5, 1, 3, 0, 0)
}

func TestForecastSupportLogPathCarriesTailWithoutInventingReturnToOpen(t *testing.T) {
	sp := &shapeProfile{step: 5, nb: 1440 / 5}
	path := bucketLogPath(sp, []float64{100, 110}, []int{600, 605})
	for _, minute := range []int{605, 610, 900, 1435} {
		if math.Abs(path[minute/5]-math.Log(1.1)) > 1e-12 {
			t.Fatalf("missing tail returned to opening price at %d: %v", minute, path[minute/5])
		}
	}
}

func TestForecastSupportStateAnalogHorizonsStartAtCurrentAnchor(t *testing.T) {
	sp := forecastSupportProfile(4, 100, 100)
	current := sp.days[0]
	closes, mins := current.closes[:60], current.mins[:60]
	sh := DefaultConfig().Shape
	sh.AnalogK, sh.AnalogState, sh.AnalogVolNorm = 20, true, false
	anchor := mins[len(mins)-1] / 5
	candidates := analogStateCollect(sp, sh, closes, mins, mins[len(mins)-1], .001)
	if len(candidates) < 2 {
		t.Fatal("missing state analog candidates")
	}
	for _, candidate := range candidates {
		if math.Abs(candidate.rel[anchor]) > 1e-12 {
			t.Fatal("historical anchor became an immediate forecast jump", candidate.rel[anchor])
		}
	}
}

func TestForecastSupportAnalogAggregationDoesNotUseUnobservedTail(t *testing.T) {
	sp := forecastSupportProfile(4, 60, 60)
	current := sp.days[0]
	sh := DefaultConfig().Shape
	sh.AnalogK, sh.AnalogState, sh.AnalogVolNorm = 4, false, false
	closes, mins := current.closes[:40], current.mins[:40]
	med, _, _ := analogMedianBand(sp, sh, closes, mins, mins[len(mins)-1], .001)
	if med != nil && !math.IsNaN(med[(600+60*5)/5]) {
		t.Fatal("unobserved tail was included as a real analog target")
	}
}

func TestForecastSupportFeatureMatrixHasNoSyntheticWarmupOrTail(t *testing.T) {
	sp := forecastSupportProfile(1, 80, 80)
	d := &sp.days[0]
	features := sp.dayFeatVecs(d)
	first := 600 / 5
	if features[first] != nil || features[first+31] != nil || features[first+32] == nil || features[first+80] != nil {
		t.Fatal("feature rows used pre-open warmup or synthetic post-close observations")
	}
}

func TestForecastSupportPathCountsOnlyRealWarmRows(t *testing.T) {
	sp := forecastSupportProfile(8, 80, 80)
	sh := DefaultConfig().Shape
	sh.PathHorizons = []int{1}
	model := trainPathModel(sp, sh)
	if model == nil || model.rows != 8*(80-32) {
		t.Fatalf("each day has exactly 48 warmed observed anchors: model=%+v", model)
	}
}

func TestForecastSupportPathCannotCallTrainResidualsOutOfSample(t *testing.T) {
	sp := forecastSupportProfile(8, 80, 10)
	sh := DefaultConfig().Shape
	sh.PathHorizons = []int{1}
	if model := trainPathModel(sp, sh); model != nil {
		t.Fatal("short validation day was replaced by in-sample residual calibration")
	}
}

func TestForecastSupportDetachedReplayUsesObservedPathModel(t *testing.T) {
	s, input := forecastClockFixture(t)
	sp := forecastSupportProfile(8, 80, 80)
	sh := s.cfg.Shape
	sh.PathHorizons = []int{1, 144}
	sp.pv = trainPathModel(sp, sh)
	if sp.pv == nil || len(sp.pv.horizons) != 1 || sp.pv.horizons[0] != 1 {
		t.Fatal("adequate observed train/validation fixture did not fit")
	}
	for i := range sp.pv.w[1] {
		sp.pv.w[1][i] = 0
	}
	sp.pv.meanY[1] = .01
	s.cfg.Shape.PathEnabled, s.cfg.Shape.PathAmp, s.cfg.Shape.AnalogWeight = true, 1, 0
	s.shapes["SBER"] = sp
	input.Bars = nil
	for i := 0; i < 40; i++ {
		r := mkBar(input.Day.Add(10*time.Hour+time.Duration(i*5)*time.Minute), 100)
		r.Bar.DurationMinutes, r.Observation.IntervalMinutes = 5, 5
		input.Bars = append(input.Bars, r)
	}
	input.At = input.Day.Add(13*time.Hour + 20*time.Minute)
	view := mustAIParameters(t, s)
	parsed, err := ParseParameters(view.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	result, err := parsed.Replay(input)
	if err != nil || len(result.Forecast) == 0 {
		t.Fatal("observed ridge replay unavailable", err)
	}
	// 100*exp(.01)=101.0050167, rounded by the public price format to 101.01.
	if result.Forecast[0].Price != 101.01 || result.Forecast[0].Time != input.At.Add(5*time.Minute).Format(time.RFC3339) {
		t.Fatal("replay took a fallback or mislabeled the observed ridge node", result.Forecast[0])
	}
	exportForecastReplay(t, "ridge-node", parsed, input, result)
}
