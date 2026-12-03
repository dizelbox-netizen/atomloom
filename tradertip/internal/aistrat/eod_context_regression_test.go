package aistrat

import (
	"testing"
	"time"
)

func TestEODContextLegacyBudgetPreservesLearning(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	s.cfg.CatchUpWork.MaxRows = 1
	if err := s.rec.startRecording(); err != nil {
		t.Fatal(err)
	}
	s.running = true
	before, model := catchUpView(t, cfg).id, s.mdl
	s.CloseDay(forecastDate(time.Now()).AddDate(0, 0, -1))
	if catchUpView(t, cfg).id != before || s.DatasetSize() != 0 || s.EODRuns() != 0 || s.mdl != model {
		t.Fatal("EOD ignored configured work limit and published learning state")
	}
}

func TestEODContextLegacyFailedFitPreservesLearning(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	s.cfg.Model.ValDays = 365
	if err := s.rec.startRecording(); err != nil {
		t.Fatal(err)
	}
	s.running = true
	before, model := catchUpView(t, cfg).id, s.mdl
	s.CloseDay(forecastDate(time.Now()).AddDate(0, 0, -1))
	if catchUpView(t, cfg).id != before || s.DatasetSize() != 0 || s.EODRuns() != 0 || s.mdl != model {
		t.Fatal("failed EOD fit published labels, coverage or learning count")
	}
}
