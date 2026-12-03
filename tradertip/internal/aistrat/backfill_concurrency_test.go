package aistrat

import (
	"testing"
	"time"
)

func TestBackfillConcurrentDatasetView(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.AnalysisIntervalMin = 1
	s := NewAIStrategy(cfg, nil)
	bars := replayRegressionBars()
	started, stop, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	observed := make(chan int, 1)
	go func() {
		defer close(done)
		largest := 0
		close(started)
		for {
			select {
			case <-stop:
				observed <- largest
				return
			default:
				if n := s.DatasetSize(); n > largest {
					largest = n
				}
			}
		}
	}()
	<-started
	n := s.BackfillTickerAt("SBER", bars, 1, bars[len(bars)-1].Time.Add(time.Minute))
	close(stop)
	<-done
	if n <= 0 || s.DatasetSize() != n {
		t.Fatal("import/view count", n, s.DatasetSize())
	}
	if seen := <-observed; seen > n {
		t.Fatal("view observed an impossible count", seen, n)
	}
	rows, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil || len(rows) != n {
		t.Fatal("persisted import differs from memory", len(rows), n, err)
	}
	t.Logf("independent disk/memory count: %d imported records", n)
}
