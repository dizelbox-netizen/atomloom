package aistrat

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func calibrationGoldenFixture(t *testing.T, kind string) (*AIStrategy, string, time.Time) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	cfg.Shape.BiasStrength = 1
	s := NewAIStrategy(cfg, nil)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	asOf := time.Date(2026, 11, 14, 0, 0, 0, 0, mskZone)
	days := 10
	if kind == "network" {
		days = 40
	}
	for i := days; i >= 1; i-- {
		forecastTrainingFile(t, root, asOf.AddDate(0, 0, -i), "SBER", 5, -1)
	}
	return s, root, asOf
}

func TestCalibrationWorkerGoldenUnchangedControl(t *testing.T) {
	raw, err := os.ReadFile("testdata/rsa1-golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]map[string]string
	if json.Unmarshal(raw, &expected) != nil {
		t.Fatal("invalid independently exported share-contract golden")
	}
	for _, kind := range []string{"network", "shape"} {
		t.Run(kind, func(t *testing.T) {
			s, root, asOf := calibrationGoldenFixture(t, kind)
			var report any
			var model *fnet
			var calibration *fCalibStore
			var err error
			if kind == "network" {
				report, model, calibration, err = s.networkCalibrationCandidateForAlgorithm(context.Background(), root, 60, 2, 10, 5, asOf, legacyForecastAlgorithmHash())
			} else {
				report, calibration, err = s.shapeCalibrationCandidateContext(context.Background(), root, 6, 2, asOf)
			}
			if err != nil {
				t.Fatal(err)
			}
			a, _ := json.Marshal(report)
			b, _ := json.Marshal(calibration)
			c, _ := json.Marshal(model)
			if trainingHash(a) != expected[kind]["reportSHA256"] || trainingHash(b) != expected[kind]["calibrationSHA256"] || trainingHash(c) != expected[kind]["modelSHA256"] {
				t.Fatalf("independently pinned original math changed: report=%s calibration=%s model=%s", trainingHash(a), trainingHash(b), trainingHash(c))
			}
			if kind == "network" {
				if err := VerifyNetworkCalibrationInputs(b, root); err != nil {
					t.Fatal("could not reconstruct the archived network calibration", err)
				}
			}
		})
	}
}
