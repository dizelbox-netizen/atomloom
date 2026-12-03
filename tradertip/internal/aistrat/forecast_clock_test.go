package aistrat

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func forecastClockFixture(t *testing.T) (*AIStrategy, ParametersInput) {
	t.Helper()
	s, input := aiParametersFixture(t)
	s.cfg.Shape.PathEnabled, s.cfg.Shape.AnalogK, s.cfg.Shape.VolScale = false, 0, 0
	s.cfg.Shape.MomentumStrength, s.cfg.Shape.EMAStrength, s.cfg.Shape.BiasStrength = 0, 0, 0
	s.cfg.Shape.Amplitude = 1
	s.cfg.Shape.AmpByH = nil
	s.fCalib, s.sCalib = nil, nil
	for i := range input.Bars {
		input.Bars[i].Bar.Open, input.Bars[i].Bar.High, input.Bars[i].Bar.Low, input.Bars[i].Bar.Close = 100, 100, 100, 100
	}
	sp := s.shapes["SBER"]
	sp.dow = [7]bool{}
	for i := range sp.mean {
		sp.mean[i] = 0
	}
	sp.mean[12*60/5] = math.Log(1.1)
	sp.mean[(12*60+5)/5] = math.Log(1.2)
	return s, input
}

func TestForecastClockEveryBranchUsesTargetCloseTime(t *testing.T) {
	for _, branch := range []string{"shape", "network", "fallback"} {
		t.Run(branch, func(t *testing.T) {
			s, input := forecastClockFixture(t)
			if branch != "shape" {
				s.shapes = map[string]*shapeProfile{}
			}
			if branch == "fallback" {
				s.fnet = nil
			}
			curve := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
			if len(curve) == 0 {
				t.Fatal("fixture has no forecast")
			}
			first, err := time.Parse(time.RFC3339Nano, curve[0].Time)
			if err != nil || !first.Equal(input.At.Add(5*time.Minute)) {
				t.Fatalf("next candle closes at 12:05, got %s: %v", curve[0].Time, err)
			}
		})
	}
}

func TestForecastClockReplayRetainsFirstOneStepPrice(t *testing.T) {
	s, input := forecastClockFixture(t)
	view := mustAIParameters(t, s)
	parsed, err := ParseParameters(view.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	result, err := parsed.Replay(input)
	if err != nil || len(result.Forecast) < 2 {
		t.Fatal("missing replay", err)
	}
	if result.Forecast[0].Time != input.At.Add(5*time.Minute).Format(time.RFC3339) || result.Forecast[0].Price != 110 || result.Forecast[1].Price != 120 {
		t.Fatalf("first one-step forecast discarded or mislabeled: %+v", result.Forecast[:2])
	}
	exportForecastReplay(t, "one-step", parsed, input, result)
}

func exportForecastReplay(t *testing.T, name string, model *ParametersSnapshot, input ParametersInput, result ParametersReplay) {
	t.Helper()
	root := os.Getenv("TRADERTIP_CLOCK_EXPORT")
	if root == "" {
		return
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	observation, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	output, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string][]byte{"parameters.json": model.Artifact(), "input.json": observation, "result.json": output} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestForecastClockDailyCurveDoesNotWrapIntoNextDate(t *testing.T) {
	s, input := forecastClockFixture(t)
	input.Bars = input.Bars[:1]
	input.Bars[0].Bar.Time = input.Day.Add(23*time.Hour + 45*time.Minute)
	input.At = input.Day.Add(23*time.Hour + 50*time.Minute)
	curve := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
	if len(curve) != 1 || curve[0].Time != input.Day.Add(23*time.Hour+55*time.Minute).Format(time.RFC3339) {
		t.Fatalf("daily curve must contain only 23:55 close, got %+v", curve)
	}
}

func TestForecastClockEvaluationUsesClosedAnchorAndObservedTargets(t *testing.T) {
	for _, gaps := range []bool{false, true} {
		s, input := forecastClockFixture(t)
		sp := s.shapes["SBER"]
		for i := range sp.mean {
			sp.mean[i] = 0
		}
		day := dayL{date: input.Day, dow: input.Day.Weekday()}
		for minute := 600; minute <= 720; minute += 5 {
			if gaps && (minute == 675 || minute == 680) {
				continue
			}
			day.closes, day.mins = append(day.closes, 100), append(day.mins, minute)
		}
		acc := newSwAcc()
		s.shapeEvalDay(sp, "SBER", day, nil, acc)
		want := 13 // 11:00 observation knows 10:55 candle; 11:00..12:00 targets.
		if gaps {
			want -= 2
		}
		if acc.forecasts != 1 || acc.terminalN != 1 || acc.points != want || acc.errSq != 0 || acc.baseSq != 0 {
			t.Fatalf("closed-anchor evaluation gaps=%v: forecasts=%d points=%d want=%d", gaps, acc.forecasts, acc.points, want)
		}
	}
}

func TestForecastClockLiveCacheFilterDoesNotReturnPastPredictions(t *testing.T) {
	s, input := forecastClockFixture(t)
	if cutoff := forecastCutoff(input.Day, time.Time{}, input.At); !cutoff.Equal(input.At) {
		t.Fatal("live default omitted its observation clock")
	}
	if cutoff := forecastCutoff(input.Day.AddDate(0, 0, -1), time.Time{}, input.At); !cutoff.IsZero() {
		t.Fatal("retrospective full-day chart changed to a claim of current prediction")
	}
	key := fcKey{epoch: s.forecastEpoch.Load(), day: input.Day.Format("2006-01-02"), ticker: input.Ticker, at: input.At.UTC().Format(time.RFC3339Nano)}
	s.forecastCachePut(key, []ForecastPoint{{Time: input.At.Format(time.RFC3339), Price: 999}, {Time: input.At.Add(5 * time.Minute).Format(time.RFC3339), Price: 110}})
	got := s.ForecastAt(input.Day, input.Ticker, input.At)
	if len(got) != 1 || got[0].Price != 110 {
		t.Fatal("cache bypassed the explicit observation clock", got)
	}
	stored, _ := s.forecastCacheGet(key)
	if len(stored) != 2 || stored[0].Price != 999 {
		t.Fatal("filter edited the saved forecast")
	}
}

func TestForecastClockTerminalMetricsDoNotInventMidnightTarget(t *testing.T) {
	s, input := forecastClockFixture(t)
	sp := s.shapes["SBER"]
	for i := range sp.mean {
		sp.mean[i] = 0
	}
	day := dayL{date: input.Day, dow: input.Day.Weekday()}
	for minute := 21 * 60; minute < 24*60; minute += 5 {
		day.closes, day.mins = append(day.closes, 100), append(day.mins, minute)
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", day, nil, acc)
	if acc.forecasts == 0 || acc.points == 0 || acc.terminalN != 0 {
		t.Fatal("midnight close outside the daily forecast became a terminal observation", acc.forecasts, acc.points, acc.terminalN)
	}
	info := &ShapeWalkReport{Forecasts: acc.forecasts, TerminalForecasts: acc.terminalN}
	if text := info.Summary(); len(text) == 0 {
		t.Fatal("missing unavailable terminal summary")
	}
}

func TestForecastClockCalibrationFamiliesCannotChangeOtherBranch(t *testing.T) {
	for _, branch := range []string{"shape", "network"} {
		t.Run(branch, func(t *testing.T) {
			s, input := forecastClockFixture(t)
			if branch == "network" {
				s.shapes = map[string]*shapeProfile{}
			}
			before := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
			values := [24]float64{}
			values[12] = .01
			if branch == "shape" {
				values[0] = .5
				s.cfg.Shape.BiasStrength = 1
				s.fCalib = &fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": values}}
			} else {
				s.sCalib = &fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": values}}
			}
			after := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
			if len(before) == 0 || !reflect.DeepEqual(before, after) {
				t.Fatal("calibration from another estimator changed", branch)
			}
		})
	}
}

func TestForecastClockNetworkCalibrationUsesFeatureAnchorHour(t *testing.T) {
	closes, minutes := make([]float64, 24), make([]int, 24)
	for i := range closes {
		closes[i], minutes[i] = 100, 600+i*5
	}
	calibration := [24]float64{11: .01}
	curve := (&fnet{}).predictPath(closes, minutes, 720, 5, 735, 0, 4, &calibration)
	// The first anchor is 11:55 (bias .01), the next anchor 12:00 (bias 0).
	// A calibrated simple return of -.01 gives 100*(1-.01)=99 on step one.
	// The next feature hour is 12:00: zero correction keeps the price at 99.
	if len(curve) < 2 || curve[0].close != 99 || curve[1].close != 99 {
		t.Fatal("network used the target hour instead of its feature anchor hour", curve)
	}
}
