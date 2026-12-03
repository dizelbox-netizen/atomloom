package aistrat

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// Hold the actual production writer until AFTER the calls must complete.
// This reproduces the real watchdog stack without historical data or sleeps.
func TestAITradeInputsBusyWriterCannotBlockExecutionReaders(t *testing.T) {
	s, record, coverage := recommendationObservationFixture(t)
	sandboxTestBind(t, s)
	record, coverage = sandboxFreshRecord(record, coverage)
	s.recommendObserved(record, coverage.ObservedAt, coverage)
	s.mu.Lock()
	locked := true
	defer func() {
		if locked {
			s.mu.Unlock()
		}
	}()
	var wg sync.WaitGroup
	errorsSeen := make(chan error, 200)
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				in, err := s.ReadTradeInputs("SBER", nil)
				if in.Recommendation != nil || in.Observation != nil || in.AccuracyPresent {
					errorsSeen <- errors.New("busy source leaked old inputs")
					return
				}
				errorsSeen <- err
			} else {
				r, o, err := s.RecommendationByTickerObserved("SBER")
				if r != nil || o != nil {
					errorsSeen <- errors.New("busy source leaked audited recommendation")
					return
				}
				errorsSeen <- err
			}
		}(i)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("execution readers waited for the training writer")
	}
	close(errorsSeen)
	for err := range errorsSeen {
		if !errors.Is(err, ErrTradeInputsBusy) {
			t.Fatal("busy must remain unavailable", err)
		}
	}
	s.mu.Unlock()
	locked = false
	in, err := s.ReadTradeInputs("SBER", nil)
	if err != nil || in.Recommendation == nil || in.Observation == nil {
		t.Fatal("completed source did not recover", err)
	}
}
