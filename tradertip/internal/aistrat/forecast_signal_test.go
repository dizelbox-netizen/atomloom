package aistrat

import (
	"bytes"
	"math"
	"reflect"
	"testing"
	"time"
)

// A volatile observation is not predictive information in a zero-output model.
// These are mathematical fixtures, not a fitted or economically validated model.
func forecastSignalFixture(t *testing.T, branch string) (*AIStrategy, ParametersInput) {
	t.Helper()
	s, input := forecastClockFixture(t)
	s.cfg.Reversal.Enabled = false
	s.cfg.Shape.VolScale, s.cfg.Shape.NoiseScale = 1, 1
	s.fnet = &fnet{}
	sp := s.shapes["SBER"]
	for i := range sp.mean {
		sp.mean[i] = 0
	}
	input.Bars = nil
	for i := 0; i < 48; i++ {
		price := 100.0
		if i%2 == 0 {
			price = 99
		}
		r := mkBar(input.Day.Add(10*time.Hour+time.Duration(i*5)*time.Minute), price)
		r.Bar.DurationMinutes, r.Observation.IntervalMinutes = 5, 5
		input.Bars = append(input.Bars, r)
	}
	input.At = input.Day.Add(14 * time.Hour)
	switch branch {
	case "shape":
	case "ridge":
		s.cfg.Shape.PathEnabled, s.cfg.Shape.PathAmp, s.cfg.Shape.PathSwing = true, 1, false
		sp.pv = &pathModel{horizons: []int{6, 12}, mu: make([]float64, pathNFeat), sd: make([]float64, pathNFeat), meanY: map[int]float64{6: 0, 12: 0}, w: map[int][]float64{6: make([]float64, pathNFeat), 12: make([]float64, pathNFeat)}, band: map[int][2]float64{6: {-.02, .02}, 12: {-.02, .02}}, rows: 300}
		for i := range sp.pv.sd {
			sp.pv.sd[i] = 1
		}
	case "network", "fallback":
		s.shapes = map[string]*shapeProfile{}
		if branch == "fallback" {
			s.fnet = nil
		}
	default:
		t.Fatal("unknown fixture branch", branch)
	}
	return s, input
}

func TestForecastSignalZeroModelCannotManufactureTrade(t *testing.T) {
	for _, branch := range []string{"shape", "ridge", "network", "fallback"} {
		t.Run(branch, func(t *testing.T) {
			s, input := forecastSignalFixture(t, branch)
			view := mustAIParameters(t, s)
			parsed, err := ParseParameters(view.Artifact())
			if err != nil {
				t.Fatal(err)
			}
			got, err := parsed.Replay(input)
			if err != nil || len(got.Forecast) < 4 {
				t.Fatal("missing expected path", err)
			}
			plan := got.Plan
			if plan != nil && (plan.Signal != "HOLD" || plan.Score != 0 || len(plan.Points) != 0) {
				t.Errorf("zero model manufactured a trade: signal=%s score=%v returnPct=%v points=%d", plan.Signal, plan.Score, plan.ReturnPct, len(plan.Points))
			}
			for _, point := range got.Forecast {
				if point.Price != 100 {
					t.Errorf("zero model manufactured a price move at %s: %v", point.Time, point.Price)
					break
				}
			}
			if !reflect.DeepEqual(got.Forecast, s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)) {
				t.Fatal("detached expected path differs")
			}
			if branch == "ridge" && (got.Forecast[0].Lo == 0 || got.Forecast[0].Hi == 0) {
				t.Fatal("ridge test silently used fallback instead of observed nodes")
			}
			if got.ValidatedOOS || got.ExecutionAuthorized || got.LiveAuthorized {
				t.Fatal("synthetic mathematics became trading authority")
			}
			exportForecastReplay(t, "no-edge-"+branch, parsed, input, got)
		})
	}
}

func TestForecastSignalLegacyTextureCannotMoveExpectationOrBand(t *testing.T) {
	for _, branch := range []string{"shape", "ridge"} {
		t.Run(branch, func(t *testing.T) {
			s, input := forecastSignalFixture(t, branch)
			before := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
			s.cfg.Shape.VolScale, s.cfg.Shape.NoiseScale = 50, .1
			s.cfg.Shape.TailDF, s.cfg.Shape.GarchLambda = 9, .5
			after := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
			if len(before) == 0 || !reflect.DeepEqual(before, after) {
				t.Fatal("scenario texture changed the expected path or its measured band")
			}
		})
	}
}

func TestForecastSignalNetworkPreservesCalibratedSimpleReturn(t *testing.T) {
	s, input := forecastSignalFixture(t, "network")
	s.fnet.B2 = .01
	curve := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
	if len(curve) < 2 || curve[0].Price != 101 || curve[1].Price != 102.01 {
		t.Fatal("expected simple return erased or compounded in wrong units", curve[:min(len(curve), 2)])
	}
	view := mustAIParameters(t, s)
	result, err := view.Replay(input)
	if err != nil || !reflect.DeepEqual(result.Forecast, curve) {
		t.Fatal("directional replay differs", err)
	}
	exportForecastReplay(t, "simple-return", view, input, result)
	values := [24]float64{13: .01, 14: .01}
	s.fCalib = &fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": values}}
	curve = s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
	// The first anchors are 13:55 and 14:00, both calibrated to zero.
	if len(curve) < 2 || curve[0].Price != 100 || curve[1].Price != 100 {
		t.Fatal("calibration did not cancel the network's simple return")
	}
}

func TestForecastSignalNetworkKeepsExistingNumericBound(t *testing.T) {
	s, input := forecastSignalFixture(t, "network")
	for _, value := range []float64{.01, -.01} {
		s.fnet.B2 = value
		curve := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
		if len(curve) < 60 {
			t.Fatal("numeric bound test did not exercise a long horizon")
		}
		last := curve[len(curve)-1].Price
		want := roundSig(100 * math.Exp(math.Copysign(.5, value)))
		if last != want {
			t.Fatalf("existing ±.5 log-space bound changed: got %v want %v", last, want)
		}
		for _, point := range curve {
			if point.Price < roundSig(100*math.Exp(-.5)) || point.Price > roundSig(100*math.Exp(.5)) {
				t.Fatal("numeric bound exceeded", point)
			}
		}
	}
}

func TestForecastSignalNetworkRejectsNonfinitePrediction(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		model := &fnet{B2: value}
		if got := model.predictPath([]float64{100}, []int{600}, 605, 5, 630, .01, 4, nil); len(got) != 0 {
			t.Errorf("nonfinite network output became a price: %v", got)
		}
		calib := [24]float64{10: value}
		if got := (&fnet{}).predictPath([]float64{100}, []int{600}, 605, 5, 630, .01, 4, &calib); len(got) != 0 {
			t.Errorf("nonfinite calibration became a price: %v", got)
		}
	}
}

func TestForecastSignalReplayRejectsOldMathematics(t *testing.T) {
	s, _ := forecastSignalFixture(t, "network")
	raw := mustAIParameters(t, s).Artifact()
	legacy := bytes.Replace(raw, []byte(`"schema":"`+ParametersSchema+`"`), []byte(`"schema":"ai-parameters-v1"`), 1)
	if _, err := ParseParameters(legacy); err == nil {
		t.Fatal("legacy stochastic mathematics silently replayed with changed semantics")
	}
}

func TestForecastSignalStartupDoesNotPublishRandomWeights(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	if s.fnet != nil {
		t.Fatal("startup exposes randomly initialized, never-trained network as forecast")
	}
	if mustAIParameters(t, s).Info().NetworkPresent {
		t.Fatal("parameter manifest declares an untrained random network present")
	}
}
