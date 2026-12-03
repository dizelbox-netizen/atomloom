package aistrat

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func shapeCalibrationLineageFixture(t *testing.T) (*AIStrategy, string, time.Time, *ShapeWalkReport) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	cfg.Shape.BiasStrength = 1
	s := NewAIStrategy(cfg, nil)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	today := forecastTrainingDay()
	for i := 10; i >= 1; i-- {
		forecastTrainingFile(t, root, today.AddDate(0, 0, -i), "SBER", 5, -1)
	}
	report, err := s.WalkForwardShape(root, 6, 2)
	if err != nil {
		t.Fatal(err)
	}
	day := today.AddDate(0, 0, -5)
	if err := s.refreshShapesAt(day); err != nil {
		t.Fatal(err)
	}
	if err := s.rec.startRecording(); err != nil {
		t.Fatal(err)
	}
	return s, root, day, report
}

func TestShapeCalibrationLineageOfflineRebuildRestartAndSnapshot(t *testing.T) {
	s, root, _, report := shapeCalibrationLineageFixture(t)
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyShapeCalibrationInputs(raw, root); err != nil {
		t.Fatal("actual model/error reconstruction", err)
	}
	f := s.sCalib.Fit
	if f == nil || len(f.Series) != 10 || len(f.Blocks) != 3 || f.Targets != 1260 || !f.AvailableThrough.Equal(forecastTrainingDay().AddDate(0, 0, -1).Add(15*time.Hour)) {
		t.Fatal("wrong actual calibration accounting", f)
	}
	restarted := NewAIStrategy(s.cfg, nil)
	if err := restarted.loadForecastSnapshot(); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(restarted.sCalib)
	if !bytes.Equal(raw, again) {
		t.Fatal("restart changed calibration receipt")
	}
	v, err := restarted.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseParameters(v.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(parsed.Info().MissingBindings, ","), "shape_calibration_lineage") || parsed.Info().ExecutionAuthorized || parsed.Info().LiveAuthorized || parsed.Info().FullStrategyReady {
		t.Fatal("declared lineage lost or promoted into release")
	}
	// Captured parameters own the complete nested trace, not producer arrays.
	restarted.sCalib.Fit.Blocks[0].Evaluations[0].Training[0]++
	if err := parsed.document.ShapeCalibration.Fit.validate(parsed.document.ShapeCalibration); err != nil {
		t.Fatal("producer mutation escaped immutable capture", err)
	}
	if output := os.Getenv("TRADERTIP_SHAPE_CALIBRATION_EXPORT"); output != "" {
		if err := os.MkdirAll(output, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(output, "calibration.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		for _, file := range f.Inputs.Files {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.Path)))
			if err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(output, "raw", filepath.FromSlash(file.Path))
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestShapeCalibrationLineageExactBoundaryAndSelectedUse(t *testing.T) {
	s, _, _, _ := shapeCalibrationLineageFixture(t)
	bound := s.sCalib.Fit.AvailableThrough
	day := forecastDate(bound)
	if got := s.ForecastViewAt(day, "SBER", bound.Add(-time.Nanosecond)); got.Source.Issue != "forecast_inputs_after_request" || len(got.Forecast) != 0 {
		t.Fatal("future target boundary bypassed", got.Source)
	}
	a, b := s.ForecastAt(day, "SBER", bound), s.ForecastAt(day, "SBER", bound.UTC())
	if len(a) == 0 || len(a) != len(b) {
		t.Fatal("exact-boundary/timezone positive control")
	}
	s.cfg.Shape.BiasStrength = 0
	older := day.AddDate(0, 0, -4)
	if got := s.ForecastAt(older, "SBER", older.Add(12*time.Hour)); len(got) == 0 {
		t.Fatal("disabled future correction blocked independent profile")
	}
	s.cfg.Shape.BiasStrength = 1
	s.forecastMu.Lock()
	s.shapesLock.Lock()
	s.shapes = map[string]*shapeProfile{}
	s.shapesLock.Unlock()
	s.fnet = &fnet{}
	s.forecastEpoch.Add(1)
	s.forecastMu.Unlock()
	if got := s.ForecastAt(older, "SBER", older.Add(12*time.Hour)); len(got) == 0 {
		t.Fatal("unused shape correction blocked separate synthetic network")
	}
}

func TestShapeCalibrationLineageRejectsChangedContextBeforeCache(t *testing.T) {
	s, _, _, _ := shapeCalibrationLineageFixture(t)
	day := forecastDate(s.sCalib.Fit.AvailableThrough)
	at := day.Add(16 * time.Hour)
	if len(s.ForecastAt(day, "SBER", at)) == 0 {
		t.Fatal("positive cached control")
	}
	s.cfg.Shape.Amplitude += .01
	if got := s.ForecastViewAt(day, "SBER", at); got.Source.Issue != "forecast_calibration_context_changed" || len(got.Forecast) != 0 {
		t.Fatal("foreign configuration used known calibration/cache", got.Source)
	}
	view := s.ForecastViewAt(day, "SBER", at)
	if view.Plan == nil || view.Plan.Signal != "HOLD" || view.Plan.Issue != view.Source.Issue || len(view.Plan.Points) != 0 {
		t.Fatal("calibration context refusal lost HOLD plan; another model could replace it", view.Plan)
	}
	if _, err := s.SnapshotParameters(); err == nil {
		t.Fatal("foreign calibration configuration entered detached parameters")
	}
}

func TestShapeCalibrationLineageLegacyUnknownAndFailedCandidateKeepsHead(t *testing.T) {
	s, _, _, _ := shapeCalibrationLineageFixture(t)
	before, err := readForecastSnapshot(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	bad := cloneCalibration(s.sCalib)
	bad.Fit.Blocks[0].Totals[0].Count[0]++
	if err := s.saveShapeCalib(bad); err == nil {
		t.Fatal("inconsistent aggregate accepted")
	}
	after, err := readForecastSnapshot(s.cfg)
	if err != nil || before.id != after.id {
		t.Fatal("rejected lineage changed active head", err)
	}
	legacy := cloneCalibration(s.sCalib)
	legacy.Fit = nil
	raw, _ := json.Marshal(legacy)
	loaded, err := parseForecastCalibration(raw, 5)
	if err != nil || loaded.Fit != nil {
		t.Fatal("legacy provenance invented", err)
	}
	if err := VerifyShapeCalibrationInputs(raw, t.TempDir()); err == nil {
		t.Fatal("unknown provenance verified")
	}
}

func TestShapeCalibrationLineageTamperingAndChangedInputRejected(t *testing.T) {
	s, root, _, report := shapeCalibrationLineageFixture(t)
	for _, kind := range []string{"model", "errors", "series", "training", "table", "basis", "algorithm", "availability", "rehashed_aggregate", "omitted_evaluation"} {
		t.Run(kind, func(t *testing.T) {
			c := cloneCalibration(s.sCalib)
			switch kind {
			case "model":
				c.Fit.Blocks[0].Evaluations[0].ParametersSHA256 = strings.Repeat("a", 64)
			case "errors":
				c.Fit.Blocks[0].Evaluations[0].ErrorsSHA256 = strings.Repeat("a", 64)
			case "series":
				c.Fit.Series[0].ValuesSHA256 = strings.Repeat("a", 64)
			case "training":
				c.Fit.Blocks[0].Evaluations[0].Training[0]++
			case "table":
				c.Per["SBER"] = [24]float64{.7}
			case "basis":
				c.Basis = calibrationBasisNetwork
			case "algorithm":
				c.Fit.AlgorithmSHA256 = strings.Repeat("a", 64)
			case "availability":
				c.Fit.AvailableThrough = c.Fit.AvailableThrough.Add(-time.Hour)
			case "rehashed_aggregate":
				for h, n := range c.Fit.Blocks[0].Totals[0].Count {
					if n > 0 {
						c.Fit.Blocks[0].Totals[0].Sum[h] += .01
						break
					}
				}
			case "omitted_evaluation":
				// Keep aggregate counts and hashes consistent after removing an
				// entire block. Only replay of the source can detect this omission.
				for _, e := range c.Fit.Blocks[0].Evaluations {
					c.Fit.Targets -= e.Targets
				}
				c.Fit.Blocks = c.Fit.Blocks[1:]
			default:
				t.Fatal("unimplemented tampering case", kind)
			}
			if kind == "rehashed_aggregate" || kind == "omitted_evaluation" {
				table, err := shapeCalibrationTotalsTable(c.Fit.Blocks, c.Step)
				if err != nil {
					t.Fatal(err)
				}
				c.Per = table.Per
				c.Fit.TableSHA256 = shapeCalibrationTableHash(c)
				if err := c.Fit.validate(c); err != nil {
					t.Fatal("test must reach model/error reconstruction", err)
				}
			}
			raw, _ := json.Marshal(c)
			if err := VerifyShapeCalibrationInputs(raw, root); err == nil {
				t.Fatal("tampered calibration accepted", kind)
			}
		})
	}
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, filepath.FromSlash(s.sCalib.Fit.Inputs.Files[0].Path))
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(original, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyShapeCalibrationInputs(raw, root); err == nil {
		t.Fatal("changed source bytes accepted despite identical prices")
	}
}

func TestShapeCalibrationLineagePersistedActualInputsAndErrors(t *testing.T) {
	_, _, _, report := shapeCalibrationLineageFixture(t)
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if json.Unmarshal(raw, &wire) != nil || len(wire["fit"]) == 0 {
		t.Fatal("shape calibration saved no verifiable input/model/error lineage")
	}
}

func TestShapeCalibrationLineageOrdinaryForecastRejectsFutureTargets(t *testing.T) {
	s, _, day, _ := shapeCalibrationLineageFixture(t)
	if got := s.ForecastAt(day, "SBER", day.Add(12*time.Hour)); len(got) != 0 {
		t.Fatal("past profile used a correction fitted on future target prices", len(got))
	}
}

func TestShapeCalibrationLineageDetachedParametersRejectFutureTargets(t *testing.T) {
	s, _, day, _ := shapeCalibrationLineageFixture(t)
	v, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	if err := v.CheckDeclaredAvailability(day.Add(12 * time.Hour)); err == nil {
		t.Fatal("detached parameters lost future calibration targets")
	}
}
