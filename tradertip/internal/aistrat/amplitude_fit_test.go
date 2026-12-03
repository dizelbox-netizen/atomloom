package aistrat

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAmplitudeFitCannotScaleFixedCalibration(t *testing.T) {
	s, sp, d := calibrationFeedbackFixture()
	for i := 3; i < len(d.closes); i++ {
		d.closes[i] = 100 * math.Exp(.05)
	}
	var bias [24]float64
	for h := range bias {
		bias[h] = -.1
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, &bias, acc)
	_, skill := ampOptOf(acc.hAmp[:])
	actual := 1 - math.Sqrt(acc.errSq/acc.baseSq)
	if acc.points != 16 || math.Abs(skill-actual) > 1e-9 {
		t.Fatal("amplitude fit invented improvement by scaling a fixed calibration", skill, actual)
	}
}

func amplitudeFitRidgeFixture(t *testing.T) (*AIStrategy, *shapeProfile, dayL) {
	t.Helper()
	s, sp, d := calibrationFeedbackFixture()
	d.closes, d.mins = nil, nil
	for m := 420; m <= 735; m += 5 {
		d.closes = append(d.closes, 100)
		d.mins = append(d.mins, m)
	}
	fv := observedFeatureVector(bucketLogPath(sp, d.closes[:48], d.mins[:48]), observedBuckets(sp, d.closes[:48], d.mins[:48]), 655/5, sp.nb, todayCtxFeat(sp, d.closes[:48]))
	if fv == nil {
		t.Fatal("no observed ridge warmup")
	}
	n := len(fv) + 2
	sp.pv = &pathModel{horizons: []int{1, 6, 12, 18}, mu: make([]float64, n), sd: make([]float64, n), meanY: map[int]float64{}, w: map[int][]float64{}, band: map[int][2]float64{}}
	for i := range sp.pv.sd {
		sp.pv.sd[i] = 1
	}
	for _, h := range sp.pv.horizons {
		sp.pv.meanY[h] = .03
		sp.pv.w[h] = make([]float64, n)
	}
	s.cfg.Shape.PathEnabled = true
	return s, sp, d
}

func TestAmplitudeFitGridCanFindRepresentableValueAboveCurrent(t *testing.T) {
	for _, family := range []string{"profile", "path"} {
		t.Run(family, func(t *testing.T) {
			var s *AIStrategy
			var sp *shapeProfile
			var d dayL
			if family == "path" {
				s, sp, d = amplitudeFitRidgeFixture(t)
				s.cfg.Shape.PathAmp = .2
				s.cfg.Shape.Amplitude = .1
			} else {
				s, sp, d = calibrationFeedbackFixture()
				s.cfg.Shape.Amplitude = .2
				for b := 660 / 5; b < sp.nb; b++ {
					sp.mean[b] = .03
				}
			}
			for i, m := range d.mins {
				if m > 655 {
					d.closes[i] = 102.43
				}
			}
			acc := newSwAcc()
			s.shapeEvalDay(sp, "SBER", d, nil, acc)
			r := amplitudeFitOf(acc.hAmp[:])
			fit := r.Profile
			if family == "path" {
				fit = r.Path
				if r.Profile.Status != "PARAMETER_UNUSED" {
					t.Fatal("ridge model leaked into shape_amplitude fit")
				}
			}
			if fit.Candidate == nil || *fit.Candidate != .8 || fit.BestErrorSq != 0 || fit.Status != "POSTHOC_CANDIDATE" || len(fit.Grid) != 11 || r.Trials != 11 {
				t.Fatal("wrong bounded-grid fit", fit)
			}
			if r.ValidatedOOS || r.ExecutionAuthorized || r.LiveAuthorized || r.Scope != "POSTHOC_ON_EVALUATED_TARGETS" {
				t.Fatal("posthoc fit invented independent approval")
			}
			exportAmplitudeFit(t, family, s, sp, d, nil, acc, r)
		})
	}
}

func TestAmplitudeFitRepricingMatchesActualForecasters(t *testing.T) {
	for _, family := range []string{"profile", "path", "clipped-profile"} {
		t.Run(family, func(t *testing.T) {
			var s *AIStrategy
			var sp *shapeProfile
			var d dayL
			if family == "path" {
				s, sp, d = amplitudeFitRidgeFixture(t)
			} else {
				s, sp, d = calibrationFeedbackFixture()
				for b := 660 / 5; b < sp.nb; b++ {
					sp.mean[b] = .03
				}
			}
			if family == "clipped-profile" {
				for b := 660 / 5; b < sp.nb; b++ {
					sp.mean[b] = 2
				}
			}
			var prior [24]float64
			for i := range prior {
				prior[i] = .02
			}
			var closes []float64
			var minutes []int
			for i, m := range d.mins {
				if m <= 655 {
					closes = append(closes, d.closes[i])
					minutes = append(minutes, m)
				}
			}
			seed := closes[len(closes)-1]
			curve := s.shapeForecast(sp, d.date, closes, minutes, 5, 660, 1440, "SBER", &prior)
			if len(curve) == 0 || family == "path" && curve[0].amplitude.family != amplitudePath {
				t.Fatal("branch not exercised")
			}
			for _, value := range amplitudeGrid() {
				cfg := s.cfg.Clone()
				if family == "path" {
					cfg.Shape.PathAmp = value
				} else {
					cfg.Shape.Amplitude = value
				}
				actual := (&AIStrategy{cfg: cfg}).shapeForecast(sp, d.date, closes, minutes, 5, 660, 1440, "SBER", &prior)
				if len(actual) != len(curve) {
					t.Fatal("coordinate changed target support")
				}
				for i, p := range curve {
					if p.amplitude.price(seed, value) != actual[i].close {
						t.Fatal("candidate price differs from actual forecaster", family, value, i)
					}
				}
			}
		})
	}
}

func TestAmplitudeFitOverridesMaskGlobalParameterAndRemainConfigured(t *testing.T) {
	s, sp, d := calibrationFeedbackFixture()
	s.cfg.Shape.Amplitude = .2
	s.cfg.Shape.AmpByH = []float64{.4}
	for b := 660 / 5; b < sp.nb; b++ {
		sp.mean[b] = .03
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, nil, acc)
	r := amplitudeFitOf(acc.hAmp[:])
	// Targets <=60m use the fixed override, while targets >60m use global .2.
	if r.Profile.Points != 16 || r.Profile.ModeledPoints != 4 || r.ByHorizon[0].Profile.ModeledPoints != 0 || r.ByHorizon[1].Profile.ModeledPoints != 4 {
		t.Fatal("override was treated as the global parameter", r.Profile)
	}
	s.cfg.Shape.AmpByH = []float64{.4, .4, .4, .4}
	acc = newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, nil, acc)
	r = amplitudeFitOf(acc.hAmp[:])
	if r.Profile.Status != "PARAMETER_UNUSED" || r.Profile.Candidate != nil || r.Trials != 0 {
		t.Fatal("masked global parameter gained a candidate", r.Profile)
	}
	exportAmplitudeFit(t, "overrides", s, sp, d, nil, acc, r)
	if len(s.cfg.Shape.AmpByH) != 4 || s.cfg.Shape.AmpByH[0] != .4 {
		t.Fatal("research changed configuration")
	}
}

func TestAmplitudeFitNoIdentificationTieAndUnknownComponents(t *testing.T) {
	s, sp, d := calibrationFeedbackFixture()
	var bias [24]float64
	for i := range bias {
		bias[i] = -.1
	}
	for i := 3; i < len(d.closes); i++ {
		d.closes[i] = 100 * math.Exp(.05)
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, &bias, acc)
	r := amplitudeFitOf(acc.hAmp[:])
	if r.Profile.Status != "NOT_IDENTIFIABLE" || r.Profile.Candidate != nil || r.Profile.TiedBest != 11 {
		t.Fatal("fixed-only curve invented parameter evidence", r.Profile)
	}
	exportAmplitudeFit(t, "fixed", s, sp, d, &bias, acc, r)
	var h swH
	h.add(fBar{close: 100}, 100, 101)
	if got := amplitudeFitOf([]swH{h}); got.Profile.Status != "MISSING_COMPONENTS" || got.Profile.Candidate != nil {
		t.Fatal("unknown decomposition treated as valid")
	}
	var sums amplitudeSums
	sums.points, sums.modeled, sums.sensitive = 1, 1, 1
	sums.current, sums.flat = 10, 10
	for i := range sums.loss {
		sums.loss[i] = 2
	}
	sums.loss[0], sums.loss[1] = 1, 1
	if got := sums.fit("shape_amplitude"); got.Status != "TIED_GRID_MINIMUM" || got.Candidate != nil || got.TiedBest != 2 {
		t.Fatal("tied grid minimum was unique", got)
	}
}

func TestAmplitudeFitActualWorkflowConfigAndReport(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	cfg.Shape.Amplitude = .2
	cfg.Shape.AmpByH = []float64{.6, .6, .6, .6}
	s := NewAIStrategy(cfg, nil)
	root := t.TempDir()
	today := forecastTrainingDay()
	for i := 8; i >= 1; i-- {
		forecastTrainingFile(t, root, today.AddDate(0, 0, -i), "SBER", 5, -1)
	}
	report, err := s.WalkForwardShape(root, 4, 2)
	if err != nil || report.AmplitudeFit == nil || report.Points == 0 {
		t.Fatal("actual workflow", err)
	}
	if !reflect.DeepEqual(report.EvaluationShape.AmpByH, cfg.Shape.AmpByH) || report.AmplitudeFit.Profile.Status != "PARAMETER_UNUSED" || report.AmpByH != nil {
		t.Fatal("evaluation silently removed overrides or suggested new slots")
	}
	text := report.Summary()
	if !strings.Contains(text, "POSTHOC") || strings.Contains(text, "рекомендация для shape_amplitude") {
		t.Fatal("console misrepresented reused targets")
	}
	if !reflect.DeepEqual(s.cfg.Shape.AmpByH, cfg.Shape.AmpByH) || s.cfg.Shape.Amplitude != .2 {
		t.Fatal("research applied parameters")
	}
}

func TestAmplitudeFitFixedEMACannotBecomeProfileSignal(t *testing.T) {
	s, sp, d := amplitudeFitRidgeFixture(t)
	s.cfg.Shape.PathEnabled = false
	s.cfg.Shape.EMAStrength = .4
	for i := range d.closes {
		if i < 48 {
			d.closes[i] = 100 + .2*float64(i)
		} else {
			d.closes[i] = 109.4
		}
	}
	curve := s.shapeForecast(sp, d.date, d.closes[:48], d.mins[:48], 5, 660, 1440, "SBER", nil)
	if len(curve) == 0 || curve[0].amplitude.ema == 0 {
		t.Fatal("EMA branch was not exercised")
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, nil, acc)
	r := amplitudeFitOf(acc.hAmp[:])
	if r.Profile.Status != "NOT_IDENTIFIABLE" || r.Profile.Candidate != nil || r.Profile.SkillVsFlat != nil || acc.errSq <= 0 {
		t.Fatal("fixed EMA or zero baseline invented profile evidence", r.Profile)
	}
}

func TestAmplitudeFitMixedFamiliesKeepOtherCoordinateFixed(t *testing.T) {
	var h swH
	for _, family := range []amplitudeFamily{amplitudeProfile, amplitudePath} {
		h.add(fBar{close: 100.6, amplitude: forecastAmplitude{family: family, component: .03}}, 100, 102.43)
	}
	r := amplitudeFitOf([]swH{h})
	want := math.Pow(math.Log(100.6/102.43), 2)
	for _, fit := range []AmplitudeCoordinateFit{r.Profile, r.Path} {
		if fit.Points != 2 || fit.ModeledPoints != 1 || fit.Candidate == nil || *fit.Candidate != .8 || math.Abs(fit.BestErrorSq-want) > 1e-12 || fit.BestErrorSq <= 0 {
			t.Fatal("coordinate fit changed the independent estimator", fit)
		}
	}
	if r.Trials != 22 {
		t.Fatal("wrong count of coordinate hypotheses", r.Trials)
	}
}

func TestAmplitudeFitPerfectCurrentPredictionIsNotAnImprovement(t *testing.T) {
	var h swH
	h.add(fBar{close: 102.43, amplitude: forecastAmplitude{family: amplitudeProfile, component: .03}}, 100, 102.43)
	r := amplitudeFitOf([]swH{h})
	if r.Profile.Status != "NO_IMPROVEMENT" || r.Profile.Candidate != nil || r.Profile.BestErrorSq != 0 || r.Profile.ImprovementVsCurrent != nil {
		t.Fatal("perfect current prediction produced invented improvement", r.Profile)
	}
}

func exportAmplitudeFit(t *testing.T, name string, s *AIStrategy, sp *shapeProfile, d dayL, prior *[24]float64, acc *swAcc, fit *AmplitudeFitReport) {
	t.Helper()
	root := os.Getenv("TRADERTIP_AMPLITUDE_EXPORT")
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
	curve := s.shapeForecast(sp, d.date, closes, minutes, 5, 660, 1440, "SBER", prior)
	rows := []map[string]any{}
	for _, p := range curve {
		if p.min > 735 {
			continue
		}
		a := p.amplitude
		rows = append(rows, map[string]any{"minute": p.min, "price": p.close, "family": a.family, "component": a.component, "momentum": a.momentum, "ema": a.ema, "bias": a.bias, "override": a.profileOverride})
	}
	input, _ := json.Marshal(map[string]any{"day": d.date, "seed": closes[len(closes)-1], "anchorMinute": 655, "minutes": d.mins, "closes": d.closes, "rows": rows})
	output, _ := json.Marshal(map[string]any{"fit": fit, "errorSq": acc.errSq, "baseSq": acc.baseSq, "points": acc.points})
	for name, raw := range map[string][]byte{"input.json": input, "result.json": output} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAmplitudeFitCannotScaleFixedMomentum(t *testing.T) {
	s, sp, d := calibrationFeedbackFixture()
	s.cfg.Shape.BiasStrength, s.cfg.Shape.MomentumStrength = 0, .4
	d.closes[0], d.closes[1], d.closes[2] = 100, 101, 102
	for i := 3; i < len(d.closes); i++ {
		d.closes[i] = 102 * math.Exp(.0005*float64(i-2))
	}
	acc := newSwAcc()
	s.shapeEvalDay(sp, "SBER", d, nil, acc)
	_, skill := ampOptOf(acc.hAmp[:])
	actual := 1 - math.Sqrt(acc.errSq/acc.baseSq)
	if acc.points != 16 || math.Abs(skill-actual) > 1e-9 {
		t.Fatal("amplitude fit invented improvement by scaling fixed momentum", skill, actual)
	}
}

func TestAmplitudeFitShortHorizonListUsesGlobalFallback(t *testing.T) {
	defer func() {
		if recover() != nil {
			t.Fatal("missing horizon amplitude panicked instead of using the global fallback")
		}
	}()
	sh := ShapeCfg{Amplitude: .2, AmpByH: []float64{.4}}
	if got := ampFor(sh, 90); got != .2 {
		t.Fatal("missing slot did not use documented fallback", got)
	}
}
