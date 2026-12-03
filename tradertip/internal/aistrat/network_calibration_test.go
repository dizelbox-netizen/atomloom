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

func networkCalibrationFixture(t *testing.T) (*AIStrategy, string, *ForecastWalkReport) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.Shape.MinDays = 1000 // select the actual network, independently of shape
	s := NewAIStrategy(cfg, nil)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	for i := 40; i >= 1; i-- {
		forecastTrainingFile(t, root, forecastTrainingDay().AddDate(0, 0, -i), "SBER", 5, -1)
	}
	report, err := s.WalkForwardForecast(root, 60, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.rec.startRecording(); err != nil {
		t.Fatal(err)
	}
	return s, root, report
}

func TestNetworkCalibrationPersistsActualFit(t *testing.T) {
	s, _, report := networkCalibrationFixture(t)
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if json.Unmarshal(raw, &wire) != nil || len(wire["networkFit"]) == 0 {
		t.Fatal("actual network calibration has no input/model/error lineage")
	}
	if got := s.fCalib.NetworkFit.FinalModel.Fit.AlgorithmSHA256; got != forecastAlgorithmHash() {
		t.Fatal("new calibration used the wrong forecast training algorithm", got)
	}
}

func TestNetworkCalibrationCountsCalendarDatesSeparatelyFromTickerSeries(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	root, err := s.cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	for d := 17; d >= 1; d-- {
		for _, ticker := range []string{"GAZP", "SBER"} {
			forecastTrainingFile(t, root, forecastTrainingDay().AddDate(0, 0, -d), ticker, 5, -1)
		}
	}
	report, err := s.WalkForwardForecast(root, 60, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	if report.EvalDays != 2 || report.EvalSeries != 4 || len(report.Blocks) != 1 || report.Blocks[0].Days != 2 || report.Blocks[0].Series != 4 {
		t.Fatal("correlated ticker series were reported as independent calendar dates", report.EvalDays, report.Blocks)
	}
}

func TestNetworkCalibrationTargetsCannotDisappearWithLegacyNetwork(t *testing.T) {
	s, _, _ := networkCalibrationFixture(t)
	s.fnet.Fit = nil // calibration targets remain known, even if this model is legacy
	day := forecastTrainingDay().AddDate(0, 0, -4)
	if got := s.ForecastAt(day, "SBER", day.Add(14*time.Hour+30*time.Minute)); len(got) != 0 {
		t.Error("future calibration targets disappeared behind legacy network", len(got))
	}
	v, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	if err := v.CheckDeclaredAvailability(day.Add(14*time.Hour + 30*time.Minute)); err == nil {
		t.Error("detached Parameters lost known future calibration targets")
	}
}

func TestNetworkCalibrationWithoutEvaluationKeepsHead(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	before := forecastStoreCommit(t, s, 1)
	root, err := s.cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	forecastTrainingFile(t, root, forecastTrainingDay().AddDate(0, 0, -1), "SBER", 5, -1)
	if _, err := s.WalkForwardForecast(root, 60, 2, 10, 5); err == nil {
		t.Fatal("unobserved walk-forward replaced active model and calibration")
	}
	after, err := readForecastSnapshot(s.cfg)
	if err != nil || after.id != before.id {
		t.Fatal("empty evaluation changed active head", err)
	}
}

func TestNetworkCalibrationRejectsForeignModelBeforePublication(t *testing.T) {
	s, _, _ := networkCalibrationFixture(t)
	c := cloneCalibration(s.fCalib)
	u, err := s.beginForecastUpdate()
	if err != nil {
		t.Fatal(err)
	}
	defer u.close()
	before := u.base.id
	foreign := newFnet()
	foreign.B2 = .123
	if _, err := u.commit(foreign, c, u.base.shapeCalibration); err == nil {
		t.Fatal("network calibration was transplanted into a foreign model")
	}
	after, err := readForecastSnapshot(s.cfg)
	if err != nil || after.id != before {
		t.Fatal("rejected model/calibration pair changed head", err)
	}
}

func TestNetworkCalibrationRebuildRestartSnapshotAndInputBinding(t *testing.T) {
	s, root, report := networkCalibrationFixture(t)
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyNetworkCalibrationInputs(raw, root); err != nil {
		t.Fatal("actual model/error reconstruction", err)
	}
	f := s.fCalib.NetworkFit
	if f == nil || f.Targets != 190 || len(f.Blocks) != 2 || !f.AvailableThrough.Equal(forecastTrainingDay().AddDate(0, 0, -1).Add(15*time.Hour)) {
		t.Fatal("actual calibration accounting differs", f)
	}
	restarted := NewAIStrategy(s.cfg, nil)
	if err := restarted.loadForecastSnapshot(); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(restarted.fCalib)
	if !bytes.Equal(raw, again) {
		t.Fatal("restart changed exact calibration")
	}
	v, err := restarted.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseParameters(v.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(parsed.Info().MissingBindings, ","), "network_calibration_lineage") || parsed.Info().ExecutionAuthorized || parsed.Info().LiveAuthorized || parsed.Info().FullStrategyReady {
		t.Fatal("local receipt lost or promoted into release")
	}
	restarted.fCalib.NetworkFit.Blocks[0].Training[0].ValuesSHA256 = strings.Repeat("b", 64)
	restarted.fCalib.NetworkFit.FinalModel.W1[0][0]++
	if err := parsed.document.NetworkCalibration.NetworkFit.validate(parsed.document.NetworkCalibration); err != nil {
		t.Fatal("producer mutated captured parameters", err)
	}
	if out := os.Getenv("TRADERTIP_NETWORK_CALIBRATION_EXPORT"); out != "" {
		if err := os.MkdirAll(out, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "calibration.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		reportBytes, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "report.json"), reportBytes, 0600); err != nil {
			t.Fatal(err)
		}
		for _, file := range f.FinalModel.Fit.Inputs.Files {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.Path)))
			if err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(out, "raw", filepath.FromSlash(file.Path))
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestNetworkCalibrationStrictNestedDimensions(t *testing.T) {
	s, _, _ := networkCalibrationFixture(t)
	for _, kind := range []string{"block_row", "final_output_weights", "aggregate_count"} {
		t.Run(kind, func(t *testing.T) {
			c := cloneCalibration(s.fCalib)
			if kind == "block_row" {
				c.NetworkFit.Blocks[0].Model.W1[0][fnetIn-1] = 0
				c.NetworkFit.Blocks[0].WeightsSHA256, _ = forecastWeightsHash(c.NetworkFit.Blocks[0].Model)
			}
			if kind == "final_output_weights" {
				c.NetworkFit.FinalModel.W2[fnetHidden-1] = 0
				c.NetworkFit.FinalModel.Fit.WeightsSHA256, _ = forecastWeightsHash(c.NetworkFit.FinalModel)
			}
			raw, _ := json.Marshal(c)
			var object map[string]any
			if err := json.Unmarshal(raw, &object); err != nil {
				t.Fatal(err)
			}
			fit := object["networkFit"].(map[string]any)
			block := fit["blocks"].([]any)[0].(map[string]any)
			switch kind {
			case "block_row":
				rows := block["model"].(map[string]any)["W1"].([]any)
				rows[0] = rows[0].([]any)[:fnetIn-1]
			case "final_output_weights":
				model := fit["finalModel"].(map[string]any)
				model["W2"] = model["W2"].([]any)[:fnetHidden-1]
			case "aggregate_count":
				total := block["totals"].([]any)[0].(map[string]any)
				total["count"] = total["count"].([]any)[:23]
			}
			malformed, _ := json.Marshal(object)
			if _, err := parseForecastCalibration(malformed, 5); err == nil {
				t.Fatal("nested fixed-size arrays silently padded", kind)
			}
		})
	}
}

func TestNetworkCalibrationBoundariesCacheAndUnusedCorrection(t *testing.T) {
	s, _, _ := networkCalibrationFixture(t)
	s.fnet.Fit = nil
	bound := s.fCalib.NetworkFit.AvailableThrough
	day := forecastDate(bound)
	before := s.ForecastViewAt(day, "SBER", bound.Add(-time.Nanosecond))
	if before.Source.Issue != "forecast_inputs_after_request" || len(before.Forecast) != 0 || before.Plan == nil || before.Plan.Signal != "HOLD" {
		t.Fatal("calibration time boundary bypassed", before.Source)
	}
	valid := s.ForecastViewAt(day, "SBER", bound)
	if valid.Source.Issue != "" || len(valid.Forecast) == 0 || !valid.Source.InputsAvailableThrough.Equal(bound) {
		t.Fatal("exact boundary control", valid.Source)
	}
	if again := s.ForecastViewAt(day, "SBER", bound.UTC()); !bytes.Equal(mustForecastJSON(valid.Forecast), mustForecastJSON(again.Forecast)) {
		t.Fatal("timezone changed curve")
	}
	s.fnet.B2 += .001
	refused := s.ForecastViewAt(day, "SBER", bound)
	if refused.Source.Issue != "forecast_calibration_model_changed" || len(refused.Forecast) != 0 || refused.Plan == nil || refused.Plan.Issue != refused.Source.Issue {
		t.Fatal("changed model bypassed calibration/cache guard", refused.Source)
	}
	delete(s.fCalib.Per, "SBER") // unused foreign correction must not veto another source
	if got := s.ForecastAt(day, "SBER", bound); len(got) == 0 {
		t.Fatal("unused calibration blocked independent network")
	}
}

func mustForecastJSON(points []ForecastPoint) []byte { raw, _ := json.Marshal(points); return raw }

func TestNetworkCalibrationTamperingLegacyAndFailedCandidate(t *testing.T) {
	s, root, report := networkCalibrationFixture(t)
	raw, err := os.ReadFile(report.SavedCalib)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"weights", "errors", "training", "evaluation", "table", "availability", "algorithm", "rehashed_aggregate"} {
		t.Run(kind, func(t *testing.T) {
			c := cloneCalibration(s.fCalib)
			switch kind {
			case "weights":
				c.NetworkFit.Blocks[0].WeightsSHA256 = strings.Repeat("a", 64)
			case "errors":
				c.NetworkFit.Blocks[0].ErrorsSHA256 = strings.Repeat("a", 64)
			case "training":
				c.NetworkFit.Blocks[0].Training[0].ValuesSHA256 = strings.Repeat("a", 64)
			case "evaluation":
				c.NetworkFit.Blocks[0].Evaluation[0].ValuesSHA256 = strings.Repeat("a", 64)
			case "table":
				c.Per["SBER"] = [24]float64{.5}
			case "availability":
				c.NetworkFit.AvailableThrough = c.NetworkFit.AvailableThrough.Add(-time.Hour)
			case "algorithm":
				c.NetworkFit.AlgorithmSHA256 = strings.Repeat("a", 64)
			case "rehashed_aggregate":
				// Move errors between two blocks without changing their global sum
				// or the final table. Structural checks alone cannot detect this.
				c.NetworkFit.Blocks[0].Totals[0].Sum[13] += .01
				c.NetworkFit.Blocks[1].Totals[0].Sum[13] -= .01
				var sum [24]float64
				var count [24]int
				for _, b := range c.NetworkFit.Blocks {
					for h, n := range b.Totals[0].Count {
						count[h] += n
						sum[h] += b.Totals[0].Sum[h]
					}
				}
				var values [24]float64
				for h, n := range count {
					if n >= calibMinN {
						values[h] = sum[h] / float64(n)
					}
				}
				c.Per["SBER"] = values
				c.NetworkFit.TableSHA256 = shapeCalibrationTableHash(c)
				if err := c.NetworkFit.validate(c); err != nil {
					t.Fatal("test must reach reconstruction", err)
				}
			}
			modified, _ := json.Marshal(c)
			if err := VerifyNetworkCalibrationInputs(modified, root); err == nil {
				t.Fatal("tampered model/error receipt accepted", kind)
			}
		})
	}
	before, err := readForecastSnapshot(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	bad := cloneCalibration(s.fCalib)
	bad.NetworkFit.Blocks[0].Totals[0].Count[0]++
	if err := s.saveCalib(bad); err == nil {
		t.Fatal("inconsistent calibration published")
	}
	after, err := readForecastSnapshot(s.cfg)
	if err != nil || after.id != before.id {
		t.Fatal("rejected candidate changed head", err)
	}
	legacy := cloneCalibration(s.fCalib)
	legacy.NetworkFit = nil
	old, _ := json.Marshal(legacy)
	if _, err := parseForecastCalibration(old, 5); err != nil {
		t.Fatal("legacy calibration no longer readable", err)
	}
	if err := VerifyNetworkCalibrationInputs(old, root); err == nil {
		t.Fatal("unknown provenance verified")
	}
	file := filepath.Join(root, filepath.FromSlash(s.fCalib.NetworkFit.FinalModel.Fit.Inputs.Files[0].Path))
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(content, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyNetworkCalibrationInputs(raw, root); err == nil {
		t.Fatal("changed source bytes accepted")
	}
}
