package aistrat

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestForecastStoreRejectsMalformedWeightsWithoutMutation(t *testing.T) {
	m := newFnet()
	before := *m
	path := t.TempDir() + "/network.json"
	if err := os.WriteFile(path, []byte(`{"W1":[[1]],"B1":[0],"W2":[0],"B2":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.load(path); err == nil || *m != before {
		t.Fatal("truncated arrays accepted or receiver partially changed", err)
	}
}

func TestForecastStoreRetrainingClearsPreviousNetworkCalibration(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	if err := newFnet().save(s.forecastNetPath()); err != nil {
		t.Fatal(err)
	}
	if err := s.saveCalib(&fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": {.9}}}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	forecastTrainingFile(t, root, forecastTrainingDay().AddDate(0, 0, -1), "SBER", 5, -1)
	if _, err := s.buildForecastNet(root, time.Time{}); err != nil {
		t.Fatal(err)
	}
	restarted := NewAIStrategy(s.cfg, nil)
	restarted.Open()
	if s.fCalib != nil || restarted.fCalib != nil {
		t.Fatal("new network inherited bias learned for its predecessor")
	}
}

func TestForecastStoreFailedPreparationKeepsSavedNetwork(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	if err := newFnet().save(s.forecastNetPath()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.forecastNetPath())
	if err != nil {
		t.Fatal(err)
	}
	// The old path saves the new network before discovering this invalid
	// destination for its calibration, leaving different restart parameters.
	if err := os.Mkdir(s.calibPath(), 0700); err != nil {
		t.Fatal(err)
	}
	root, first := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -20)
	for i := 0; i < 16; i++ {
		forecastTrainingFile(t, root, first.AddDate(0, 0, i), "SBER", 5, -1)
		forecastTrainingFile(t, root, first.AddDate(0, 0, i), "GAZP", 5, -1)
	}
	if _, err := s.WalkForwardForecast(root, 730, 1, 10, 1); err == nil {
		t.Fatal("invalid calibration destination accepted")
	}
	after, err := os.ReadFile(s.forecastNetPath())
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed training changed persisted network", err)
	}
}

func TestForecastStoreConcurrentTrainerIsRejected(t *testing.T) {
	cfg := trainingTestConfig(t)
	root := t.TempDir()
	forecastTrainingFile(t, root, forecastTrainingDay().AddDate(0, 0, -1), "SBER", 5, -1)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s := NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "завершённых непрерывных серий") {
			once.Do(func() { close(started); <-release })
		}
	})
	other := NewAIStrategy(cfg, nil)
	first := make(chan error, 1)
	go func() { _, err := s.buildForecastNet(root, time.Time{}); first <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("first trainer did not reach the controlled barrier")
	}
	second := make(chan error, 1)
	go func() { _, err := other.buildForecastNet(root, time.Time{}); second <- err }()
	select {
	case err := <-second:
		close(release)
		if firstErr := <-first; firstErr != nil {
			t.Fatal(firstErr)
		}
		if err == nil {
			t.Fatal("a second trainer overwrote the same storage while the first was paused")
		}
	case <-time.After(5 * time.Second):
		close(release)
		<-first
		<-second
		t.Fatal("concurrent trainer blocked instead of returning unavailable")
	}
}
