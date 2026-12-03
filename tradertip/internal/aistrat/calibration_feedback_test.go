package aistrat

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func calibrationFeedbackFixture() (*AIStrategy, *shapeProfile, dayL) {
	s := &AIStrategy{cfg: Config{AnalysisIntervalMin: 5, Shape: ShapeCfg{Amplitude: 1, BiasStrength: 1}}}
	sp := &shapeProfile{ticker: "SBER", step: 5, nb: 288, nDays: 10, mean: make([]float64, 288), sigma: make([]float64, 288)}
	d := dayL{date: time.Date(2026, 9, 21, 0, 0, 0, 0, mskZone)}
	for j := 0; j < 19; j++ {
		d.closes = append(d.closes, 100)
		d.mins = append(d.mins, 645+j*5)
	}
	return s, sp, d
}

func TestCalibrationFeedbackKnownSumsAndMetrics(t *testing.T) {
	s, sp, d := calibrationFeedbackFixture()
	for i := 3; i < len(d.closes); i++ {
		d.closes[i] = 110
	}
	var prior [24]float64
	for h := range prior {
		prior[h] = .02
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, &prior, acc)
	exportCalibrationFeedback(t, "nonzero-target", s, sp, d, &prior, acc)
	// One forecast at 11:00, sixteen future targets. The raw profile price is
	// exactly 100, the rounded corrected price is 98.02, and the fact is 110.
	want := math.Log(100.0 / 110)
	if acc.forecasts != 1 || acc.points != 16 || math.Abs(acc.calSum["SBER"][0]-11*want) > 1e-12 || math.Abs(acc.calSum["SBER"][1]-5*want) > 1e-12 {
		t.Fatal("hand-calculated learning sums", acc.calSum["SBER"])
	}
	if math.Abs(acc.errSq-16*math.Pow(math.Log(98.02/110), 2)) > 1e-12 {
		t.Fatal("metrics stopped measuring actual corrected forecast", acc.errSq)
	}
}

func TestCalibrationFeedbackRidgeUsesRawPathAndKeepsCorrectedMetrics(t *testing.T) {
	s, sp, d := calibrationFeedbackFixture()
	d.closes, d.mins = nil, nil
	for m := 420; m <= 735; m += 5 {
		d.closes = append(d.closes, 100)
		d.mins = append(d.mins, m)
	}
	fv := observedFeatureVector(bucketLogPath(sp, d.closes[:48], d.mins[:48]), observedBuckets(sp, d.closes[:48], d.mins[:48]), 655/5, sp.nb, todayCtxFeat(sp, d.closes[:48]))
	if fv == nil {
		t.Fatal("ridge fixture lacks causal warmup")
	}
	n := len(fv) + 2
	sp.pv = &pathModel{horizons: []int{1, 6, 12, 18}, mu: make([]float64, n), sd: make([]float64, n), meanY: map[int]float64{}, w: map[int][]float64{}, band: map[int][2]float64{}}
	for i := range sp.pv.sd {
		sp.pv.sd[i] = 1
	}
	for _, h := range sp.pv.horizons {
		sp.pv.meanY[h] = .01
		sp.pv.w[h] = make([]float64, n)
	}
	s.cfg.Shape.PathEnabled = true
	curve := s.pathVecForecast(sp, d.date, d.closes[:48], d.mins[:48], 5, 660, 1440, "SBER", nil)
	if len(curve) == 0 || curve[0].close <= 100 {
		t.Fatal("ridge branch was not exercised")
	}
	base, corrected := newSwAcc(), newSwAcc()
	var prior [24]float64
	for h := range prior {
		prior[h] = .02
	}
	s.shapeEvalDay(sp, "SBER", d, nil, base)
	s.shapeEvalDay(sp, "SBER", d, &prior, corrected)
	exportCalibrationFeedback(t, "ridge", s, sp, d, &prior, corrected)
	if base.points != 16 || base.calSum["SBER"][0] <= 0 || !reflect.DeepEqual(base.calSum, corrected.calSum) || !reflect.DeepEqual(base.calCnt, corrected.calCnt) || base.errSq == corrected.errSq {
		t.Fatal("ridge learning depends on prior correction or metric did not change")
	}
}

func TestCalibrationFeedbackBasisWireSnapshotAndRestart(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	c := &fCalibStore{Basis: calibrationBasisShape, Step: 5, Per: map[string][24]float64{"SBER": {.01}}}
	if err := s.saveShapeCalib(c); err != nil {
		t.Fatal(err)
	}
	restarted := NewAIStrategy(s.cfg, nil)
	if err := restarted.loadForecastSnapshot(); err != nil || restarted.sCalib == nil || restarted.sCalib.Basis != c.Basis {
		t.Fatal("basis lost on restart", err)
	}
	v, err := restarted.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseParameters(v.Artifact())
	if err != nil || parsed.document.ShapeCalibration.Basis != c.Basis {
		t.Fatal("basis lost on snapshot round trip", err)
	}
	if !strings.Contains(strings.Join(parsed.Info().MissingBindings, ","), "shape_calibration_lineage") || parsed.Info().ExecutionAuthorized {
		t.Fatal("basis substituted for provenance/authority")
	}
	var wrong parameterDocument
	if json.Unmarshal(v.Artifact(), &wrong) != nil {
		t.Fatal("wire fixture")
	}
	wrong.NetworkCalibration = cloneCalibration(wrong.ShapeCalibration)
	wrong.Present["networkCalibration"] = true
	badWire, _ := json.Marshal(wrong)
	if _, err := ParseParameters(badWire); err == nil {
		t.Fatal("wrong calibration basis accepted in detached parameters")
	}
	before, err := readForecastSnapshot(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.saveCalib(c); err == nil {
		t.Fatal("shape target definition accepted for network")
	}
	after, err := readForecastSnapshot(s.cfg)
	if err != nil || before.id != after.id {
		t.Fatal("rejected basis changed active head", err)
	}
	bad := *c
	bad.Basis = "invented_target_definition"
	raw, _ := json.Marshal(bad)
	if _, err := parseForecastCalibration(raw, 5); err == nil {
		t.Fatal("unknown basis accepted")
	}
	legacy := &fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": {.01}}}
	raw, _ = json.Marshal(legacy)
	if bytes.Contains(raw, []byte("basis")) {
		t.Fatal("legacy field was not absent")
	}
	old, err := parseForecastCalibration(raw, 5)
	if err != nil || old.Basis != "" {
		t.Fatal("legacy basis invented", err)
	}
}

func TestCalibrationFeedbackActualWalkForwardDeterministicAndBasis(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	cfg.Shape.MomentumStrength, cfg.Shape.EMAStrength = 0, 0
	root := t.TempDir()
	today := forecastTrainingDay()
	for i := 10; i >= 1; i-- {
		for asset, ticker := range []string{"SBER", "GAZP", "LKOH"} {
			file := forecastTrainingFile(t, root, today.AddDate(0, 0, -i), ticker, 5, -1)
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			for j, line := range lines {
				parts := strings.Split(line, "\t")
				price := []float64{200, 40, 700}[asset] + float64(asset+1)*.003*float64(j) + .02*math.Sin(float64(i*7+j)/12)
				for c := 1; c <= 4; c++ {
					parts[c] = strconv.FormatFloat(price, 'g', -1, 64)
				}
				lines[j] = strings.Join(parts, "\t")
			}
			if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var expected []byte
	for attempt := 0; attempt < 2; attempt++ {
		cfg.Storage.Path = t.TempDir()
		s := NewAIStrategy(cfg, nil)
		report, err := s.WalkForwardShape(root, 6, 2)
		if err != nil || report.Points == 0 || report.CalibrationBasis != calibrationBasisShape || s.sCalib.Basis != calibrationBasisShape {
			t.Fatal("actual workflow did not save raw target basis", err, report)
		}
		raw, _ := json.Marshal(s.sCalib)
		if attempt == 0 {
			expected = raw
		} else if !bytes.Equal(expected, raw) {
			t.Fatal("identical inputs changed calibration bytes")
		}
		if output := os.Getenv("TRADERTIP_CALIBRATION_EXPORT"); output != "" && attempt == 0 {
			if err := os.MkdirAll(output+"/walk-forward", 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(output+"/walk-forward/calibration.json", raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCalibrationFeedbackPriorCorrectionCannotBecomeLearningTarget(t *testing.T) {
	s, sp, d := calibrationFeedbackFixture()
	var prior [24]float64
	for h := range prior {
		prior[h] = .02
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, &prior, acc)
	if acc.forecasts != 1 || acc.points != 16 || acc.calCnt["SBER"][0] != 11 || acc.calCnt["SBER"][1] != 5 || acc.errSq <= 0 {
		t.Fatal("fixture must measure the real calibrated error and exactly 16 targets", acc)
	}
	exportCalibrationFeedback(t, "small-correction", s, sp, d, &prior, acc)
	for _, sum := range acc.calSum["SBER"] {
		if math.Abs(sum) > 1e-12 {
			t.Fatal("previous correction contaminated the next raw-error calibration target", sum)
		}
	}
}

func TestCalibrationFeedbackClippedCorrectionCannotBeInvertedAsRawError(t *testing.T) {
	s, sp, d := calibrationFeedbackFixture()
	var prior [24]float64
	for h := range prior {
		prior[h] = 2
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, &prior, acc)
	if acc.points != 16 || acc.errSq < 1 {
		t.Fatal("fixture did not exercise path clipping", acc.points, acc.errSq)
	}
	exportCalibrationFeedback(t, "clipped", s, sp, d, &prior, acc)
	for _, sum := range acc.calSum["SBER"] {
		if math.Abs(sum) > 1e-12 {
			t.Fatal("clipped calibrated prices were used instead of the uncalibrated path", sum)
		}
	}
}

func exportCalibrationFeedback(t *testing.T, name string, s *AIStrategy, sp *shapeProfile, d dayL, prior *[24]float64, acc *swAcc) {
	t.Helper()
	root := os.Getenv("TRADERTIP_CALIBRATION_EXPORT")
	if root == "" {
		return
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var closes []float64
	var minutes []int
	for i, m := range d.mins {
		if m <= 655 {
			closes = append(closes, d.closes[i])
			minutes = append(minutes, m)
		}
	}
	raw := s.shapeForecast(sp, d.date, closes, minutes, 5, 660, 1440, "SBER", nil)
	corrected := s.shapeForecast(sp, d.date, closes, minutes, 5, 660, 1440, "SBER", prior)
	input, _ := json.Marshal(map[string]any{"day": d.date, "at": d.date.Add(11 * time.Hour), "minutes": d.mins, "closes": d.closes, "step": 5, "prior": prior, "rawForecast": forecastPoints(d.date, 5, raw), "correctedForecast": forecastPoints(d.date, 5, corrected)})
	result, _ := json.Marshal(map[string]any{"learningSums": acc.calSum["SBER"], "learningCounts": acc.calCnt["SBER"], "errSq": acc.errSq, "baseSq": acc.baseSq, "points": acc.points, "forecasts": acc.forecasts, "basis": calibrationBasisShape, "validatedOOS": false, "executionAuthorized": false, "liveAuthorized": false})
	for name, data := range map[string][]byte{"input.json": input, "result.json": result} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
