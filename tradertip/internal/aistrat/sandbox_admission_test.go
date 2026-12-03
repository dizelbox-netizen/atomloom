package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAIAdmissionLegacyUnapprovedRecommendationCannotTrade(t *testing.T) {
	s, record, c := recommendationObservationFixture(t)
	now := time.Now()
	record.Bar.Time = now.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	c.ObservedAt = now
	c.LatestBegin = record.Bar.Time
	c.LatestAvailableAt = record.Bar.Time.Add(5 * time.Minute)
	result := s.recommendObserved(record, now, c)
	if result.Action != "BUY" || !RecommendationFreshAt(result, s.cfg, now) {
		t.Fatal("positive unapproved research fixture invalid", result)
	}
	input, err := s.ReadTradeInputs(record.Ticker, nil)
	if err == nil {
		t.Fatal("unapproved research model exposed to actual trade adapter", input.Recommendation)
	}
}
func TestAIAdmissionLegacyLoadedModelDoesNotInventTraining(t *testing.T) {
	writer := statusTestModel(t)
	s, err := StartAIStrategyContext(context.Background(), writer.cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	if !s.Trained() {
		t.Fatal("valid saved model was not loaded")
	}
	if s.EODRuns() != 0 {
		t.Fatal("loading saved weights invents a completed training/archive pass", s.EODRuns())
	}
}

func sandboxTestScope() SandboxAccountScope {
	return SandboxAccountScope{Broker: "tinkoff", Account: "00000000-0000-4000-8000-000000000001"}
}
func sandboxTestBind(t *testing.T, s *AIStrategy) SandboxAdmissionStatus {
	t.Helper()
	p, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := s.StageSandboxResearchCandidateContext(context.Background(), p.Artifact(), SandboxCandidateOptions{Tickers: []string{"SBER"}, Classifier: true})
	if err != nil {
		t.Fatal(err)
	}
	review, err := s.ReviewSandboxCandidateContext(context.Background(), candidate.ID, time.Now())
	if err != nil || !review.EligibleForObservation || review.ValidatedOOS || review.ExecutionAuthorized || review.LiveApproved || len(review.MissingEconomicEvidence) == 0 {
		t.Fatal("technical import screen mislabeled", err, review)
	}
	selected, err := s.SelectSandboxCandidateContext(context.Background(), candidate.ID, "NONE", sandboxTestScope())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.LoadSandboxAdmissionContext(context.Background(), sandboxTestScope()); err != nil {
		t.Fatal(err)
	}
	if selected.State != "selected_for_next_start" || s.SandboxAdmissionStatus().State != "bound_for_sandbox_observation" {
		t.Fatal("selected/loaded generation conflated")
	}
	return selected
}
func sandboxFreshRecord(record BarRecord, c BarCoverage) (BarRecord, BarCoverage) {
	now := time.Now()
	record.Bar.Time = now.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	c.ObservedAt = now
	c.LatestBegin = record.Bar.Time
	c.LatestAvailableAt = record.Bar.Time.Add(5 * time.Minute)
	return record, c
}
func TestAIAdmissionFrozenGenerationSurvivesResearchPublicationAndAccuracyChanges(t *testing.T) {
	s, record, c := recommendationObservationFixture(t)
	s.accStore.Merge(map[string]TickerAccStat{"SBER": {Hits: 9, Total: 10}}, 1)
	selected := sandboxTestBind(t, s)
	record, c = sandboxFreshRecord(record, c)
	research := s.recommendObserved(record, c.ObservedAt, c)
	first, err := s.ReadTradeInputs("SBER", nil)
	if err != nil || first.Recommendation == nil || first.Recommendation.Action != "BUY" || first.Observation == nil || first.Accuracy.Hits != 9 || research.Action != "BUY" {
		t.Fatal("admitted positive fixture", err, first)
	}
	original := first.Observation
	before := original.ModelID()
	previous, generation, _ := s.modelBaseline()
	replacement := previous.detached()
	replacement.buyBase = -10
	replacement.sellBase = 10
	replacement.generation++
	if err := s.publishModel(previous, generation, replacement, nil); err != nil {
		t.Fatal(err)
	}
	after, err := s.ReadTradeInputs("SBER", nil)
	if err != nil || after.Observation.ID() != original.ID() || after.Recommendation.Action != "BUY" {
		t.Fatal("research publication discarded or replaced admitted observation", err)
	}
	s.accStore.Merge(map[string]TickerAccStat{"SBER": {Hits: 0, Total: 30}}, 1)
	c.ObservedAt = time.Now()
	research = s.recommendObserved(record, c.ObservedAt, c)
	after, err = s.ReadTradeInputs("SBER", original)
	if err != nil || research.Action == "BUY" || after.Recommendation.Action != "BUY" || after.Observation.ModelID() != before || after.Accuracy.Hits != 9 || after.Accuracy.Total != 10 || s.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
		t.Fatal("mutable research state leaked into trade inputs", err, research, after)
	}
	after.Recommendation.TargetPrice = 999
	owned, err := s.ReadTradeInputs("SBER", original)
	if err != nil || owned.Recommendation.TargetPrice == 999 {
		t.Fatal("returned data aliases generation", err)
	}
	if _, err := s.ReadTradeInputs("GAZP", nil); err == nil {
		t.Fatal("unapproved ticker consumed model")
	}
	if _, err := s.TradingParametersAt(time.Now().Add(-time.Hour)); err == nil {
		t.Fatal("generation used before actual bootstrap")
	}
}
func TestAIAdmissionSelectionRestoreCASAndFailedCandidateKeepPrevious(t *testing.T) {
	s, _, _ := recommendationObservationFixture(t)
	selected := sandboxTestBind(t, s)
	scope := sandboxTestScope()
	root := sandboxReleaseRoot(s.cfg, scope)
	old, err := os.ReadFile(filepath.Join(root, "current.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectSandboxCandidateContext(context.Background(), selected.CandidateID, "NONE", scope); err == nil {
		t.Fatal("stale owner selection replayed")
	}
	cfg := s.cfg.Clone()
	restarted := NewAIStrategy(cfg, nil)
	if err := restarted.LoadSandboxAdmissionContext(context.Background(), scope); err != nil || restarted.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
		t.Fatal("generation lost across restart", err)
	}
	wrong := scope
	wrong.Account = "00000000-0000-4000-8000-000000000002"
	if err := NewAIStrategy(cfg, nil).LoadSandboxAdmissionContext(context.Background(), wrong); err == nil {
		t.Fatal("account scope ignored")
	}
	bad := NewAIStrategy(cfg, nil)
	parameters, err := bad.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := bad.StageSandboxResearchCandidateContext(context.Background(), parameters.Artifact(), SandboxCandidateOptions{Tickers: []string{"SBER"}, Classifier: true})
	if err != nil {
		t.Fatal(err)
	}
	review, err := bad.ReviewSandboxCandidateContext(context.Background(), rejected.ID, time.Now())
	if err != nil || review.EligibleForObservation || len(review.Rejections) == 0 {
		t.Fatal("untrained candidate accepted", err, review)
	}
	if _, err := s.SelectSandboxCandidateContext(context.Background(), rejected.ID, selected.GenerationID, scope); err == nil {
		t.Fatal("rejected model selected")
	}
	current, _ := os.ReadFile(filepath.Join(root, "current.json"))
	if !bytes.Equal(old, current) || s.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
		t.Fatal("failed candidate changed accepted generation")
	}
	next, err := s.SelectSandboxCandidateContext(context.Background(), selected.CandidateID, selected.GenerationID, scope)
	if err != nil {
		t.Fatal(err)
	}
	if next.GenerationID == selected.GenerationID {
		t.Fatal("new explicit release not versioned")
	}
	if err := s.LoadSandboxAdmissionContext(context.Background(), scope); err == nil || s.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
		t.Fatal("selection hot-swapped running generation", err)
	}
}
func TestAIAdmissionCorruptObjectsScopeAndReleaseHistoryCannotAuthorize(t *testing.T) {
	for _, kind := range []string{"parameters", "candidate_scope", "review", "missing_head", "rollback", "tail", "foreign_account"} {
		t.Run(kind, func(t *testing.T) {
			s, _, _ := recommendationObservationFixture(t)
			selected := sandboxTestBind(t, s)
			scope := sandboxTestScope()
			root := sandboxReleaseRoot(s.cfg, scope)
			switch kind {
			case "parameters":
				if err := os.WriteFile(sandboxObjectPath(s.cfg, selected.ParametersID), []byte("corrupt"), 0600); err != nil {
					t.Fatal(err)
				}
			case "candidate_scope":
				doc, _, err := readSandboxCandidateContext(context.Background(), s.cfg, selected.CandidateID)
				if err != nil {
					t.Fatal(err)
				}
				doc.Scope = "LIVE"
				raw, _ := json.Marshal(doc)
				if err := os.WriteFile(sandboxObjectPath(s.cfg, selected.CandidateID), raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "review":
				g, err := readSandboxReleaseContext(context.Background(), s.cfg, scope)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(sandboxObjectPath(s.cfg, g.release.Review), []byte(`{"eligible_for_observation":true,"live_approved":true}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing_head":
				if err := os.Remove(filepath.Join(root, "current.json")); err != nil {
					t.Fatal(err)
				}
			case "tail":
				if err := os.WriteFile(sandboxReleasePath(root, 2), []byte("orphan"), 0600); err != nil {
					t.Fatal(err)
				}
			case "foreign_account":
				scope.Account = "00000000-0000-4000-8000-000000000002"
			case "rollback":
				old, _ := os.ReadFile(filepath.Join(root, "current.json"))
				if _, err := s.SelectSandboxCandidateContext(context.Background(), selected.CandidateID, selected.GenerationID, scope); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "current.json"), old, 0600); err != nil {
					t.Fatal(err)
				}
			}
			fresh := NewAIStrategy(s.cfg, nil)
			if err := fresh.LoadSandboxAdmissionContext(context.Background(), scope); err == nil {
				t.Fatal("invalid generation restored", kind)
			}
			if _, err := fresh.ReadTradeInputs("SBER", nil); !errors.Is(err, ErrSandboxModelNotAdmitted) {
				t.Fatal("invalid source gained model use", err)
			}
			if fresh.SandboxAdmissionStatus().LiveApproved || fresh.SandboxAdmissionStatus().ExecutionAuthorized {
				t.Fatal("technical selection granted money authority")
			}
		})
	}
}
func TestAIAdmissionReviewDoesNotTrustCallerFlagsOrFutureAvailability(t *testing.T) {
	s, _, _ := recommendationObservationFixture(t)
	p, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := s.StageSandboxResearchCandidateContext(context.Background(), p.Artifact(), SandboxCandidateOptions{Tickers: []string{"SBER"}, Classifier: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReviewSandboxCandidateContext(context.Background(), candidate.ID, time.Now().Add(time.Hour)); err == nil {
		t.Fatal("future review clock trusted")
	}
	for _, options := range []SandboxCandidateOptions{{Tickers: []string{"SBER"}}, {Classifier: true}, {Tickers: []string{"SBER", "SBER"}, Classifier: true}, {Tickers: []string{"../SBER"}, Classifier: true}} {
		if _, err := s.StageSandboxResearchCandidateContext(context.Background(), p.Artifact(), options); err == nil {
			t.Fatal("invalid candidate contract accepted", options)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.SelectSandboxCandidateContext(ctx, candidate.ID, "NONE", sandboxTestScope()); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled selection mutated state", err)
	}
	if _, err := os.Stat(sandboxReleaseRoot(s.cfg, sandboxTestScope())); !os.IsNotExist(err) {
		t.Fatal("canceled selection created release state", err)
	}
	if r, err := s.ReviewSandboxCandidateContext(context.Background(), candidate.ID, time.Now()); err != nil || !strings.Contains(strings.Join(r.MissingEconomicEvidence, ","), "out_of_sample") || r.ValidatedOOS || r.LiveApproved {
		t.Fatal("technical screen mislabeled economic evidence", err, r)
	}
}
