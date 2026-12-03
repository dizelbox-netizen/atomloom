package aistrat

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func recommendationObservationFixture(t *testing.T) (*AIStrategy, BarRecord, BarCoverage) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.MinGate.Enabled = false
	s := NewAIStrategy(cfg, nil)
	s.mdl.mu.Lock()
	s.mdl.trained = true
	s.mdl.featureSchema = DenseFeatureSchema
	s.mdl.buyBase = math.Log(9)
	s.mdl.sellBase = 0
	s.mdl.calibT = 1
	s.mdl.generation++
	s.mdl.mu.Unlock()
	s.SetRecommendationAudit(true)
	record := mkBar(time.Date(2026, 1, 5, 10, 0, 0, 0, mskZone), 100)
	record.Bar.DurationMinutes = 5
	record.Observation.IntervalMinutes = 5
	at := record.Bar.Time.Add(5*time.Minute + time.Second)
	c := BarCoverage{SourceMinutes: 1, TargetMinutes: 5, ObservedAt: at, Input: 5, ClosedSource: 5, Complete: 1, LatestBegin: record.Bar.Time, LatestAvailableAt: record.Bar.Time.Add(5 * time.Minute)}
	return s, record, c
}

func TestRecommendationObservationConcurrentModelPublicationKeepsOneGeneration(t *testing.T) {
	s, r, c := recommendationObservationFixture(t)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			s.mdl.mu.Lock()
			s.mdl.trained = i%2 == 0
			s.mdl.generation++
			s.mdl.mu.Unlock()
			time.Sleep(time.Microsecond)
		}
	}()
	for i := 0; i < 50; i++ {
		s.recommendObserved(r, c.ObservedAt, c)
		actual, o, err := s.RecommendationByTickerObserved("SBER")
		if err != nil || o == nil {
			t.Fatal("concurrent evidence absent", err)
		}
		parsed, err := ParseRecommendationObservation([]byte(o.ArtifactText()), []byte(o.ModelArtifactText()))
		if err != nil || parsed.Recommendation().Trained != actual.Trained {
			t.Fatal("prediction and trained flag mixed generations", err)
		}
	}
	wg.Wait()
}

func TestRecommendationObservationOriginalModelAndHandComputedProbability(t *testing.T) {
	s, record, c := recommendationObservationFixture(t)
	r := s.recommendObserved(record, c.ObservedAt, c)
	// Softmax(ln(9),0,0)=(9,1,1)/11; mix 90% with prior (1/4,1/4,1/2).
	if r.Action != "BUY" || math.Abs(r.Confidence-(.9*9/11+.025)) > 1e-14 || math.Abs(r.Probs.Sell-(.9/11+.025)) > 1e-14 || math.Abs(r.Probs.Hold-(.9/11+.05)) > 1e-14 {
		t.Fatal("hand-calculated probability mismatch", r)
	}
	if r.TargetPrice != record.Bar.Close*(1+s.cfg.Labeling.MinProfitPct/100) || r.StopLoss != record.Bar.Close*(1-s.cfg.Labeling.MaxDrawdownPct/100) {
		t.Fatal("target/stop mismatch")
	}
	got, o, err := s.RecommendationByTickerObserved("SBER")
	if err != nil || !reflect.DeepEqual(got, r) || o == nil {
		t.Fatal(err)
	}
	before := mustAIParameters(t, s)
	if err = before.CheckRecommendationObservation(o); err != nil {
		t.Fatal(err)
	}
	record.Ind[0] = 999 // Producer input no longer owns evidence storage.
	parsed, err := ParseRecommendationObservation([]byte(o.ArtifactText()), []byte(o.ModelArtifactText()))
	expectedRaw, _ := json.Marshal(r)
	var actualRaw []byte
	if parsed != nil {
		actualRaw, _ = json.Marshal(parsed.Recommendation())
	}
	if err != nil || parsed.ID() != o.ID() || !bytes.Equal(actualRaw, expectedRaw) {
		t.Fatal("owned evidence did not replay", err)
	}
	s.mdl.mu.Lock()
	s.mdl.buyBase = -10
	s.mdl.sellBase = 10
	s.mdl.generation++
	s.mdl.mu.Unlock()
	_, old, err := s.RecommendationByTickerObserved("SBER")
	if err != nil || old.ID() != o.ID() || old.ModelID() != o.ModelID() {
		t.Fatal("getter rebuilt the old recommendation from new weights")
	}
	after := mustAIParameters(t, s)
	if after.CheckRecommendationObservation(o) == nil {
		t.Fatal("new weights claimed the preceding BUY")
	}
	if parsed.FreshAt(r.DataAvailableAt.Add(5*time.Minute)) == nil || parsed.FreshAt(r.Time.Add(-time.Nanosecond)) == nil {
		t.Fatal("expiry or future generation accepted")
	}
	if path := os.Getenv("TRADERTIP_RECOMMENDATION_EXPORT"); path != "" {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		for name, raw := range map[string][]byte{"observation.json": []byte(o.ArtifactText()), "model.json": []byte(o.ModelArtifactText()), "parameters.json": before.Artifact()} {
			if err := os.WriteFile(filepath.Join(path, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRecommendationObservationSharesModelsAndDropsInvalidatedEvidence(t *testing.T) {
	s, r, c := recommendationObservationFixture(t)
	s.recommendObserved(r, c.ObservedAt, c)
	_, first, _ := s.RecommendationByTickerObserved("SBER")
	r.Ticker = "LKOH"
	s.recommendObserved(r, c.ObservedAt, c)
	_, second, _ := s.RecommendationByTickerObserved("LKOH")
	if first.model != second.model || len(s.recommendationAudit.models) != 1 || s.recommendationAudit.models[first.ModelID()] != 2 {
		t.Fatal("one immutable model was duplicated for each ticker")
	}
	want := len(first.raw) + len(second.raw) + len(first.model.raw)
	if s.recommendationAudit.bytes != want {
		t.Fatal("deduplicated evidence budget differs", s.recommendationAudit.bytes, want)
	}
	s.InvalidateObservation("SBER", c.ObservedAt.Add(time.Second))
	got, o, err := s.RecommendationByTickerObserved("SBER")
	if err == nil || got == nil || got.Action != "HOLD" || o != nil || s.recommendationAudit.models[first.ModelID()] != 1 {
		t.Fatal("failed source retained old BUY evidence")
	}
	s.SetRecommendationAudit(false)
	if got, o, err := s.RecommendationByTickerObserved("LKOH"); got == nil || o != nil || err == nil {
		t.Fatal("disabled capture retained prior evidence")
	}
}

func TestRecommendationObservationMinGateAndOversizeRemainFailClosed(t *testing.T) {
	s, r, c := recommendationObservationFixture(t)
	s.cfg.MinGate.Enabled = true
	s.cfg.MinGate.MaxAboveMinPct = .1
	r.MinDistPct = 1
	result := s.recommendObserved(r, c.ObservedAt, c)
	_, o, err := s.RecommendationByTickerObserved("SBER")
	if err != nil || result.Action != "HOLD" || result.VetoReason == "" {
		t.Fatal("min-gate not retained", err)
	}
	if _, err = ParseRecommendationObservation([]byte(o.ArtifactText()), []byte(o.ModelArtifactText())); err != nil {
		t.Fatal(err)
	}
	r.IndN = []string{strings.Repeat("x", RecommendationObservationMaxBytes)}
	result = s.recommendObserved(r, c.ObservedAt, c)
	if _, o, err = s.RecommendationByTickerObserved("SBER"); err == nil || o != nil || result.Action != "HOLD" {
		t.Fatal("oversized capture reused old evidence or changed the result")
	}
}

func TestRecommendationObservationRejectsTamperingAndNoncanonicalInputs(t *testing.T) {
	s, r, c := recommendationObservationFixture(t)
	s.recommendObserved(r, c.ObservedAt, c)
	_, o, _ := s.RecommendationByTickerObserved("SBER")
	for _, change := range []func(*recommendationObservationDocument){
		func(d *recommendationObservationDocument) { d.Recommendation.Confidence += .01 },
		func(d *recommendationObservationDocument) { d.Record.Bar.Close = 101 },
		func(d *recommendationObservationDocument) { d.Recommendation.TargetPrice++ },
		func(d *recommendationObservationDocument) {
			d.Record.Observation.PreviousTime = d.Record.Bar.Time
			d.Record.Observation.HasPrevious = true
		},
		func(d *recommendationObservationDocument) { d.Recommendation.Time = d.Record.Bar.Time },
		func(d *recommendationObservationDocument) { d.ModelID = strings.Repeat("f", 64) },
	} {
		var doc recommendationObservationDocument
		if json.Unmarshal([]byte(o.raw), &doc) != nil {
			t.Fatal("fixture decode")
		}
		change(&doc)
		raw, _ := json.Marshal(doc)
		if _, err := ParseRecommendationObservation(raw, []byte(o.model.raw)); err == nil {
			t.Fatal("tampered evidence accepted")
		}
	}
	if _, err := ParseRecommendationObservation(append([]byte(o.raw), '\n'), []byte(o.model.raw)); err == nil {
		t.Fatal("noncanonical observation accepted")
	}
	if _, err := ParseRecommendationObservation([]byte(o.raw), append([]byte(o.model.raw), '\n')); err == nil {
		t.Fatal("changed model bytes accepted")
	}
	if bytes.Contains([]byte(o.raw), []byte("buyTrees")) {
		t.Fatal("classifier was embedded into every ticker receipt")
	}
}
