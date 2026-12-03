package aistrat

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func aiParametersFixture(t *testing.T) (*AIStrategy, ParametersInput) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Shape.PathEnabled = false
	s := NewAIStrategy(cfg, nil)
	// Explicit synthetic parameters for numeric capture/replay tests; this
	// fixture does not declare that a network has been fitted or validated.
	s.fnet = newFnet()
	day := time.Date(2026, 9, 21, 0, 0, 0, 0, mskZone)
	s.fCalib = &fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": {.001}}}
	s.sCalib = &fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": {.002}}}
	s.accStore.stats["SBER"] = TickerAccStat{Hits: 6, Total: 10}
	var days []dayL
	for i := 0; i < 12; i++ {
		d := day.AddDate(0, 0, i-20)
		item := dayL{date: d, dow: d.Weekday()}
		for j := 0; j < 60; j++ {
			item.closes = append(item.closes, 100+float64(j)*.01)
			item.mins = append(item.mins, 600+j*5)
		}
		days = append(days, item)
	}
	s.shapes["SBER"] = buildShapeProfile("SBER", days, 5, 3, 3, 0, 0)
	var records []BarRecord
	for i := 0; i < 24; i++ {
		r := mkBar(day.Add(10*time.Hour+time.Duration(i*5)*time.Minute), 100+float64(i)*.01)
		r.Bar.DurationMinutes = 5
		r.Observation.IntervalMinutes = 5
		records = append(records, r)
	}
	return s, ParametersInput{Day: day, At: day.Add(12 * time.Hour), Ticker: "SBER", Bars: records}
}
func mustAIParameters(t *testing.T, s *AIStrategy) *ParametersSnapshot {
	t.Helper()
	v, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAIParametersCaptureIncludesAllFamiliesAndIndependentReplay(t *testing.T) {
	s, input := aiParametersFixture(t)
	snapshot := mustAIParameters(t, s)
	view, err := ParseParameters(snapshot.Artifact())
	if err != nil || view.Info().ID != snapshot.Info().ID {
		t.Fatal("snapshot round trip", err)
	}
	actual := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
	var future []ForecastPoint
	for _, p := range actual {
		at, _ := time.Parse(time.RFC3339Nano, p.Time)
		if at.After(input.At) {
			future = append(future, p)
		}
	}
	replay, err := view.Replay(input)
	if err != nil || len(replay.Forecast) == 0 || !reflect.DeepEqual(replay.Forecast, future) {
		t.Fatal("forecast replay differs", err)
	}
	acc, n, ok := view.TickerAccuracy("SBER")
	if !ok || n != 10 || acc != .6 {
		t.Fatal("accuracy table omitted")
	}
	if !view.Info().CompleteParameterCapture || view.Info().FullStrategyReady || replay.ValidatedOOS || replay.ExecutionAuthorized || replay.LiveAuthorized {
		t.Fatal("parameter capture became trading authority")
	}
	if !strings.Contains(strings.Join(replay.MissingBindings, ","), "forecast_network_fit_lineage") {
		t.Fatal("missing network lineage hidden")
	}
}

func TestAIParametersOwnDataAndIgnoreRuntimeObservations(t *testing.T) {
	s, input := aiParametersFixture(t)
	view := mustAIParameters(t, s)
	before, err := view.Replay(input)
	if err != nil {
		t.Fatal(err)
	}
	s.recs["SBER"] = Recommendation{TargetPrice: 900}
	s.last["SBER"] = &input.Bars[0]
	s.eodRuns++
	s.running = true
	s.forecastCachePut(fcKey{ticker: "SBER"}, []ForecastPoint{{Price: 900}})
	if mustAIParameters(t, s).Info().ID != view.Info().ID {
		t.Fatal("runtime cache or observations changed parameter version")
	}
	s.fnet.B2 += .001
	s.fCalib.Per["SBER"] = [24]float64{.4}
	s.sCalib.Per["SBER"] = [24]float64{.5}
	s.shapes["SBER"].days[0].closes[0] = 110
	s.accStore.stats["SBER"] = TickerAccStat{Hits: 1, Total: 20}
	if mustAIParameters(t, s).Info().ID == view.Info().ID {
		t.Fatal("new parameters omitted")
	}
	after, err := view.Replay(input)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("producer mutated frozen parameters", err)
	}
	raw := view.Artifact()
	raw[0] = '!'
	info := view.Info()
	info.MissingBindings[0] = "edited"
	if view.Artifact()[0] != '{' || view.Info().MissingBindings[0] == "edited" {
		t.Fatal("owned artifact escaped")
	}
}

func TestAIParametersBusyDependenciesNeverReusePrevious(t *testing.T) {
	s, _ := aiParametersFixture(t)
	_ = mustAIParameters(t, s)
	for _, lock := range []struct{ lock, unlock func() }{
		{s.mu.Lock, s.mu.Unlock}, {s.forecastMu.Lock, s.forecastMu.Unlock}, {s.shapesLock.Lock, s.shapesLock.Unlock}, {s.mdl.mu.Lock, s.mdl.mu.Unlock}, {s.accStore.mu.Lock, s.accStore.mu.Unlock},
	} {
		lock.lock()
		view, err := s.SnapshotParameters()
		lock.unlock()
		if view != nil || !errors.Is(err, ErrParametersBusy) {
			t.Fatal("busy component waited or reused a snapshot", err)
		}
	}
	if _, err := (*AIStrategy)(nil).SnapshotParameters(); err == nil {
		t.Fatal("absent AI captured")
	}
	if _, err := (&AIStrategy{}).SnapshotParameters(); err == nil {
		t.Fatal("uninitialized AI captured")
	}
}

func TestAIParametersRejectUnknownMissingNullAndTemporalChanges(t *testing.T) {
	s, input := aiParametersFixture(t)
	v := mustAIParameters(t, s)
	for _, raw := range [][]byte{
		append(v.Artifact(), '\n'),
		bytes.Replace(v.Artifact(), []byte(`"scope":`), []byte(`"executionAuthorized":true,"scope":`), 1),
		bytes.Replace(v.Artifact(), []byte(`"network":true`), []byte(`"network":null`), 1),
		bytes.Replace(v.Artifact(), []byte(`"network":true,`), nil, 1),
		bytes.Replace(v.Artifact(), []byte(`"analysis_interval_min":5`), []byte(`"analysis_interval_min":null`), 1),
	} {
		if bytes.Equal(raw, v.Artifact()) {
			t.Fatal("malformed fixture did not change")
		}
		if _, err := ParseParameters(raw); err == nil {
			t.Fatal("malformed artifact accepted")
		}
	}
	var doc parameterDocument
	json.Unmarshal(v.Artifact(), &doc)
	doc.Shapes["SBER"].Days[0].Minutes[0] = -1
	raw, _ := json.Marshal(doc)
	if _, err := ParseParameters(raw); err == nil {
		t.Fatal("invalid shape minutes accepted")
	}
	if err := v.CheckDeclaredAvailability(input.Day.AddDate(0, 0, -30)); err == nil {
		t.Fatal("future shape observations accepted")
	}
	if _, err := v.Replay(ParametersInput{}); err == nil {
		t.Fatal("implicit replay clock accepted")
	}
}

func TestAIParametersNetworkAndPathReplayMatchActualBranches(t *testing.T) {
	for _, branch := range []string{"network", "path", "anchor"} {
		t.Run(branch, func(t *testing.T) {
			s, input := aiParametersFixture(t)
			if branch == "network" {
				s.shapes = map[string]*shapeProfile{}
			}
			if branch == "anchor" {
				s.shapes = map[string]*shapeProfile{}
				s.fnet = nil
				r := Recommendation{Ticker: "SBER", Time: input.At, BarBegin: input.At.Add(-5 * time.Minute), DataAvailableAt: input.At, Action: "BUY", TargetPrice: 110}
				s.recs["SBER"] = r
				input.Recommendation = &r
			}
			if branch == "path" {
				s.cfg.Shape.PathEnabled = true
				p := &pathModel{horizons: []int{1, 2}, mu: make([]float64, 20), sd: make([]float64, 20), meanY: map[int]float64{1: .001, 2: .002}, w: map[int][]float64{1: make([]float64, 20), 2: make([]float64, 20)}, band: map[int][2]float64{1: {-.003, .003}, 2: {-.004, .004}}, rows: 100}
				for i := range p.sd {
					p.sd[i] = 1
				}
				s.shapes["SBER"].pv = p
			}
			actual := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
			future := []ForecastPoint{}
			for _, point := range actual {
				at, _ := time.Parse(time.RFC3339Nano, point.Time)
				if at.After(input.At) {
					future = append(future, point)
				}
			}
			view := mustAIParameters(t, s)
			parsed, err := ParseParameters(view.Artifact())
			if err != nil {
				t.Fatal(err)
			}
			// Remove all storage services; detached replay must never consult them.
			s.rec = nil
			s.anl = nil
			s.log = func(string) { panic("snapshot capture must not invoke observers") }
			_ = mustAIParameters(t, s)
			r, err := parsed.Replay(input)
			if err != nil || len(r.Forecast) == 0 || !reflect.DeepEqual(r.Forecast, future) {
				t.Fatal("branch differs after byte round trip", branch, err)
			}
			if branch == "path" {
				s.shapes["SBER"].pv.w[1][0] = .05
				if mustAIParameters(t, s).Info().ID == view.Info().ID {
					t.Fatal("path weights omitted")
				}
			}
		})
	}
}

func TestAIParametersClassifierReplayAndKnownTrainingAvailability(t *testing.T) {
	s, input := aiParametersFixture(t)
	s.mdl.cfg.Trees = 4
	s.mdl.cfg.Depth = 2
	rows := makeSyntheticVal(64)
	for i := range rows {
		rows[i].Bar.DurationMinutes = 5
		rows[i].Observation.IntervalMinutes = 5
		rows[i].LabelKnownAt = rows[i].Bar.Time.Add(time.Hour)
	}
	if err := s.mdl.train(rows, true); err != nil {
		t.Fatal(err)
	}
	record := input.Bars[len(input.Bars)-1]
	input.Classification = &record
	want, issue := s.mdl.PredictObservation(s.cfg, record)
	if issue != "" {
		t.Fatal("classifier fixture is not usable", issue)
	}
	view := mustAIParameters(t, s)
	parsed, err := ParseParameters(view.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	r, err := parsed.Replay(input)
	if err != nil || r.Classification != want || r.ClassificationIssue != "" || !view.Info().ClassifierTrained {
		t.Fatal("classifier replay mismatch", err)
	}
	if err := parsed.CheckDeclaredAvailability(time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("known future fit accepted")
	}
	input.At = record.Bar.Time
	if _, err := parsed.Replay(input); err == nil {
		t.Fatal("unclosed classification record used")
	}
}

func TestAIParametersConcurrentCaptureAndDetachedReaders(t *testing.T) {
	s, input := aiParametersFixture(t)
	view := mustAIParameters(t, s)
	want, err := view.Replay(input)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(role int) {
			defer wg.Done()
			for j := 0; j < 12; j++ {
				if role == 0 {
					s.forecastMu.Lock()
					s.fnet.B2 += .000001
					s.forecastMu.Unlock()
					s.accStore.Merge(map[string]TickerAccStat{"SBER": {Hits: 1, Total: 2}}, .7)
				}
				if role == 1 {
					if _, err := s.SnapshotParameters(); err != nil && !errors.Is(err, ErrParametersBusy) {
						t.Error(err)
					}
				}
				if role >= 2 {
					got, err := view.Replay(input)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Error("detached replay changed", err)
						return
					}
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestAIParametersEveryParameterFamilyChangesIdentity(t *testing.T) {
	for name, change := range map[string]func(*AIStrategy){
		"configuration":      func(s *AIStrategy) { s.cfg.Shape.Amplitude += .01 },
		"classifier":         func(s *AIStrategy) { s.mdl.buyBase += .01 },
		"network":            func(s *AIStrategy) { s.fnet.B2 += .01 },
		"networkCalibration": func(s *AIStrategy) { s.fCalib.Per["SBER"] = [24]float64{.01} },
		"shapeCalibration":   func(s *AIStrategy) { s.sCalib.Per["SBER"] = [24]float64{.01} },
		"shapeMean":          func(s *AIStrategy) { s.shapes["SBER"].mean[0] += .01 },
		"shapeSigma":         func(s *AIStrategy) { s.shapes["SBER"].sigma[0] += .01 },
		"shapeDays":          func(s *AIStrategy) { s.shapes["SBER"].days[0].closes[0] += .01 },
		"accuracy":           func(s *AIStrategy) { s.accStore.stats["SBER"] = TickerAccStat{Hits: 7, Total: 10} },
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := aiParametersFixture(t)
			before := mustAIParameters(t, s)
			change(s)
			if mustAIParameters(t, s).Info().ID == before.Info().ID {
				t.Fatal("parameter family omitted", name)
			}
		})
	}
}

func TestAIParametersRejectsExternalInternalIndicatorsAndBadNumbers(t *testing.T) {
	s, _ := aiParametersFixture(t)
	s.stratSetVal.SetAISignal(func(string) strategy.Result { panic("snapshot invoked external indicator") })
	if _, err := s.SnapshotParameters(); err == nil {
		t.Fatal("unknown external indicator was claimed as a fixed model")
	}
	s, _ = aiParametersFixture(t)
	s.fnet.B2 = math.NaN()
	if _, err := s.SnapshotParameters(); err == nil {
		t.Fatal("nonfinite network parameters captured")
	}
	s, _ = aiParametersFixture(t)
	s.accStore.stats["SBER"] = TickerAccStat{Hits: 20, Total: 10}
	if _, err := s.SnapshotParameters(); err == nil {
		t.Fatal("impossible accuracy statistics captured")
	}
}
