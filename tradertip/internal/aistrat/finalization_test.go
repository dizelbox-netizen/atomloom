package aistrat

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFinalizationPolicyConfigurationIsStrictAndRuntimeOnly(t *testing.T) {
	cfg, _, err := DecodeConfigSource([]byte(`{"finalization":{"mode":"previous_civil_day","quiet_seconds":12,"successful_polls":3}}`))
	if err != nil || cfg.Finalization.QuietSeconds != 12 || cfg.Finalization.SuccessfulPolls != 3 {
		t.Fatal("configured daily policy", err)
	}
	a := DefaultConfig()
	b := a.Clone()
	b.Finalization = FinalizationPolicy{Mode: "off", QuietSeconds: 60, SuccessfulPolls: 4}
	x, _ := parameterConfigJSON(a)
	y, _ := parameterConfigJSON(b)
	if string(x) != string(y) || strings.Contains(string(x), "finalization") {
		t.Fatal("operational schedule changed predictor identity")
	}
	if _, err := ParsePredictiveConfiguration(x); err != nil {
		t.Fatal("existing predictor configuration rejected", err)
	}
	for _, raw := range []string{`{"finalization":{"mode":"exchange_closed"}}`, `{"finalization":{"quiet_seconds":-1}}`, `{"finalization":{"quiet_seconds":86401}}`, `{"finalization":{"successful_polls":1}}`, `{"finalization":{"successful_polls":1001}}`, `{"finalization":{"quiet_seconds":1.5}}`, `{"finalization":{"unknown":1}}`, `{"finalization":null}`} {
		if _, _, err := DecodeConfigSource([]byte(raw)); err == nil {
			t.Fatal("invalid daily policy accepted", raw)
		}
	}
	defaults, err := (FinalizationPolicy{}).Normalized(a.AnalysisIntervalMin)
	if err != nil || defaults.QuietSeconds != a.AnalysisIntervalMin*60 || defaults.SuccessfulPolls != 2 {
		t.Fatal("quiet default did not derive from analysis interval", defaults, err)
	}
	if err := ValidateFileConfig(a); err != nil {
		t.Fatal(err)
	}
}

func TestFinalizationResearchKeepsCurrentDateRecordingActive(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	if err := s.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	day := forecastDate(time.Now()).AddDate(0, 0, -1)
	current := mkBar(forecastDate(time.Now()).Add(10*time.Hour), 100)
	wrote := false
	s.log = func(message string) {
		if strings.Contains(message, "catch-up staged day") && !wrote {
			wrote = true
			if !s.RawDayObservation(day).Running {
				t.Error("automatic research stopped the recorder")
			}
			if err := s.rec.recordBarContext(context.Background(), current); err != nil {
				t.Error("current-date append blocked by historical research", err)
			}
		}
	}
	if err := s.ResearchDayContext(context.Background(), day); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.rec.dayPath(current.Bar.Time, current.Ticker))
	if err != nil || string(raw) != encodeLine(current) || !wrote || !s.running || !s.rec.running || s.EODRuns() != 1 {
		t.Fatal("daily research lost concurrent collection or model commit", err)
	}
	if !trainingDayCovered(catchUpView(t, cfg), day) {
		t.Fatal("successful research omitted requested date")
	}
}

func TestFinalizationResearchCancellationPreservesCollectionAndCandidate(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	if err := s.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	before, model := catchUpView(t, cfg).id, s.mdl
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(message string) {
		if strings.Contains(message, "catch-up staged day") {
			cancel()
		}
	}
	if err := s.ResearchDayContext(ctx, forecastDate(time.Now()).AddDate(0, 0, -1)); !errors.Is(err, context.Canceled) {
		t.Fatal("research cancellation not propagated", err)
	}
	if catchUpView(t, cfg).id != before || s.mdl != model || s.EODRuns() != 0 || !s.RawDayObservation(time.Now()).Running {
		t.Fatal("canceled research mutated candidate or stopped collection")
	}
	if err := s.rec.recordBarContext(context.Background(), mkBar(forecastDate(time.Now()).Add(10*time.Hour), 101)); err != nil {
		t.Fatal("collection failed after research cancellation", err)
	}
}

func TestFinalizationResearchRejectsCurrentFutureAndUnreadyRaw(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg).id
	for _, day := range []time.Time{{}, forecastDate(time.Now()), forecastDate(time.Now()).AddDate(0, 0, 1), forecastDate(time.Now()).AddDate(0, 0, -1)} {
		if err := s.ResearchDayContext(context.Background(), day); err == nil {
			t.Fatal("unready/current/future archive research accepted", day)
		}
	}
	if catchUpView(t, cfg).id != before || s.rec.running {
		t.Fatal("rejected research mutated storage or started collection")
	}
}

func TestFinalizationRawDayFenceIsLocalBoundedAndDateSpecific(t *testing.T) {
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	if err := s.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	yesterday := forecastDate(time.Now()).AddDate(0, 0, -1)
	before := s.RawDayObservation(yesterday)
	row := mkBar(yesterday.Add(23*time.Hour), 100)
	if err := s.rec.recordBarContext(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	after := s.RawDayObservation(yesterday)
	if !after.Available || !after.Running || after.Revision <= before.Revision || after.Epoch == 0 {
		t.Fatal("admitted late-day append did not advance its fence")
	}
	s.rec.recordBar(row)
	if s.RawDayObservation(yesterday).Revision != after.Revision {
		t.Fatal("acknowledged duplicate changed write revision")
	}
	row.Ticker, row.Bar.Time = "OTHER", yesterday.Add(25*time.Hour)
	s.rec.recordBar(row)
	if s.RawDayObservation(yesterday).Revision != after.Revision {
		t.Fatal("current-date activity reset prior-date quiet period")
	}
	for i := 2; i <= 20; i++ {
		row.Bar.Time = yesterday.AddDate(0, 0, i).Add(time.Hour)
		s.rec.recordBar(row)
	}
	if len(s.rec.rawDayWrites) > 8 {
		t.Fatal("write-fence memory grows with runtime length")
	}
	if err := s.FlushRecordingContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	if s.RawDayObservation(time.Now()).Epoch <= after.Epoch {
		t.Fatal("reopened writer reused observation epoch")
	}
}
