package aistrat

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAIAdmissionCanceledPublicOperationsLeaveNoRelease(t *testing.T) {
	s, _, _ := recommendationObservationFixture(t)
	p := mustAIParameters(t, s)
	candidate, err := s.StageSandboxResearchCandidateContext(context.Background(), p.Artifact(), SandboxCandidateOptions{Tickers: []string{"SBER"}, Classifier: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.StageSandboxResearchCandidateContext(ctx, p.Artifact(), SandboxCandidateOptions{Tickers: []string{"SBER"}, Classifier: true}); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled staging error lost", err)
	}
	if _, err := s.ReviewSandboxCandidateContext(ctx, candidate.ID, time.Now()); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled review error lost", err)
	}
	if _, err := s.SelectSandboxCandidateContext(ctx, candidate.ID, "NONE", sandboxTestScope()); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled selection error lost", err)
	}
	if err := s.LoadSandboxAdmissionContext(ctx, sandboxTestScope()); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled restore error lost", err)
	}
	if _, err := os.Stat(sandboxReleaseRoot(s.cfg, sandboxTestScope())); !os.IsNotExist(err) {
		t.Fatal("canceled operations created release artifacts", err)
	}
}

func TestAIAdmissionBudgetAndCancellationPreservePreviousHead(t *testing.T) {
	s, _, _ := recommendationObservationFixture(t)
	selected := sandboxTestBind(t, s)
	path := filepath.Join(sandboxReleaseRoot(s.cfg, sandboxTestScope()), "current.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, budget := range []bool{false, true} {
		limits := DefaultWorkLimits()
		limits.MaxInputFiles = 1
		ctx, cancel, _, err := newWorkContext(context.Background(), limits)
		if err != nil {
			t.Fatal(err)
		}
		want := ErrWorkBudget
		if !budget {
			cancel()
			want = context.Canceled
		}
		_, err = s.SelectSandboxCandidateContext(ctx, selected.CandidateID, selected.GenerationID, sandboxTestScope())
		cancel()
		if !errors.Is(err, want) {
			t.Fatal("refusal lost its cause", want, err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) || s.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
			t.Fatal("refusal changed selected or bound generation", err)
		}
		fresh := NewAIStrategy(s.cfg, nil)
		if err := fresh.LoadSandboxAdmissionContext(context.Background(), sandboxTestScope()); err != nil || fresh.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
			t.Fatal("refusal invalidated previous durable generation", err)
		}
	}
}

func TestAIAdmissionConcurrentSelectionUsesOneCompareAndSwap(t *testing.T) {
	s, _, _ := recommendationObservationFixture(t)
	selected := sandboxTestBind(t, s)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	ready := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-ready
			_, err := s.SelectSandboxCandidateContext(context.Background(), selected.CandidateID, selected.GenerationID, sandboxTestScope())
			results <- err
		}()
	}
	close(ready)
	wg.Wait()
	close(results)
	passed := 0
	for err := range results {
		if err == nil {
			passed++
		}
	}
	if passed != 1 || s.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
		t.Fatal("selection raced or hot-swapped running generation", passed)
	}
	g, err := readSandboxReleaseContext(context.Background(), s.cfg, sandboxTestScope())
	if err != nil || g.release.Sequence != 2 || g.release.Previous != selected.GenerationID {
		t.Fatal("release history lost the single successful successor", err)
	}
}

func TestAIAdmissionFrozenForecastAndOriginRejectResearchReplacement(t *testing.T) {
	s, in := forecastClockFixture(t)
	s.cfg.Reversal.Enabled = false // this test isolates generation binding
	p := mustAIParameters(t, s)
	// Historical capture stays a research origin; selecting matching bytes now
	// must not retroactively admit it to the Sandbox trading buffer.
	old, err := p.CaptureForecastOrigin(in, in.At.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := s.StageSandboxResearchCandidateContext(context.Background(), p.Artifact(), SandboxCandidateOptions{Tickers: []string{"SBER"}, Forecast: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectSandboxCandidateContext(context.Background(), candidate.ID, "NONE", sandboxTestScope()); err != nil {
		t.Fatal(err)
	}
	if err := s.LoadSandboxAdmissionContext(context.Background(), sandboxTestScope()); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckSandboxForecastOrigin(old); err == nil {
		t.Fatal("old research origin retroactively admitted")
	}
	at := time.Now()
	in.Day, in.At = forecastDate(at), at
	in.Bars, in.Recommendation, in.Classification = nil, nil, nil
	current, err := p.CaptureForecastOrigin(in, time.Now())
	if err != nil || s.CheckSandboxForecastOrigin(current) != nil {
		t.Fatal("matching new origin refused", err)
	}
	s.shapesLock.Lock()
	s.shapes["SBER"].mean[0] += .5
	s.shapesLock.Unlock()
	replacement := mustAIParameters(t, s)
	if replacement.id == p.id {
		t.Fatal("research control did not change parameters")
	}
	foreign, err := replacement.CaptureForecastOrigin(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CheckSandboxForecastOrigin(foreign); err == nil {
		t.Fatal("new research forecast entered selected generation")
	}
	frozen, err := s.TradingParametersForTickerAt("SBER", time.Now())
	if err != nil || frozen.id != p.id || s.CheckSandboxForecastOrigin(current) != nil {
		t.Fatal("research forecast publication changed Sandbox generation", err)
	}
	if _, err := s.TradingParametersForTickerAt("LKOH", time.Now()); err == nil {
		t.Fatal("forecast outside selected universe allowed")
	}
}

func TestAIAdmissionLockProcessHelper(t *testing.T) {
	root := os.Getenv("TRADERTIP_ADMISSION_TEST_LOCK")
	if root == "" {
		t.Skip("explicit isolated lock child only")
	}
	unlock, err := lockTrainingStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	fmt.Println("admission-test-lock-ready")
	select {}
}

func TestAIAdmissionKernelLockReleasedAfterKilledWriter(t *testing.T) {
	s, _, _ := recommendationObservationFixture(t)
	selected := sandboxTestBind(t, s)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-test.run=^TestAIAdmissionLockProcessHelper$", "-test.timeout=14s")
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_ADMISSION_TEST_LOCK=" + sandboxReleaseRoot(s.cfg, sandboxTestScope())}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	scanner := bufio.NewScanner(stdout)
	ready := false
	for scanner.Scan() {
		if scanner.Text() == "admission-test-lock-ready" {
			ready = true
			break
		}
	}
	if !ready {
		t.Fatal("actual child writer did not hold lock", scanner.Err())
	}
	if _, err := s.SelectSandboxCandidateContext(context.Background(), selected.CandidateID, selected.GenerationID, sandboxTestScope()); err == nil {
		t.Fatal("second process bypassed actual writer lock")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("child did not terminate abnormally")
	}
	next, err := s.SelectSandboxCandidateContext(context.Background(), selected.CandidateID, selected.GenerationID, sandboxTestScope())
	if err != nil || next.GenerationID == selected.GenerationID || s.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
		t.Fatal("kernel lock survived dead writer or running generation changed", err)
	}
}

func TestAIAdmissionNativeWorkerCandidateBindsInputsAndDoesNotSelectItself(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	report := s.CatchUpClassifierContext(context.Background())
	if report.Error != "" || !report.ModelTrained || !report.Published {
		t.Fatal("actual synthetic training failed", report)
	}
	view, err := readDailyJob(context.Background(), cfg, forecastDate(time.Now()), true)
	if err != nil || view == nil || view.last.Kind != "terminal" || view.last.End.SandboxCandidateID == "" {
		t.Fatal("completed native attempt did not stage candidate", err)
	}
	end := view.last.End
	if s.SandboxAdmissionStatus().State != "not_selected" {
		t.Fatal("research job selected its own output")
	}
	doc, p, err := readSandboxCandidateContext(context.Background(), cfg, end.SandboxCandidateID)
	if err != nil || doc.Anchor == nil || p.id != end.SandboxParametersID || doc.Anchor.Attempt != view.last.Attempt {
		t.Fatal("native candidate lost attempt/model binding", err)
	}
	review, err := s.ReviewSandboxCandidateContext(context.Background(), end.SandboxCandidateID, time.Now())
	if err != nil || !review.EligibleForObservation || strings.Contains(strings.Join(review.MissingEconomicEvidence, ","), "native_attempt_and_input_provenance") || review.ValidatedOOS {
		t.Fatal("native technical review cannot verify actual receipt", err, review)
	}
	anchor := *doc.Anchor
	anchor.Day = forecastDate(time.Now()).AddDate(0, 0, -1).Format("2006-01-02")
	foreign, err := stageSandboxCandidateContext(context.Background(), cfg, p.Artifact(), doc.Options, &anchor)
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := s.ReviewSandboxCandidateContext(context.Background(), foreign.ID, time.Now())
	if err != nil || rejected.EligibleForObservation || len(rejected.Rejections) == 0 {
		t.Fatal("resealed candidate with unrelated attempt admitted", err, rejected)
	}
	selected, err := s.SelectSandboxCandidateContext(context.Background(), end.SandboxCandidateID, "NONE", sandboxTestScope())
	if err != nil || s.SandboxAdmissionStatus().State != "not_selected" {
		t.Fatal("explicit selection changed running generation", err)
	}
	if err := s.LoadSandboxAdmissionContext(context.Background(), sandboxTestScope()); err != nil {
		t.Fatal(err)
	}
	if err := s.StartupResearchContext(context.Background(), false); err != nil || s.SandboxAdmissionStatus().GenerationID != selected.GenerationID {
		t.Fatal("later research replaced selected native generation", err)
	}
	status := s.LatestResearchStatus(context.Background())
	if status.SandboxCandidateID == "" || status.SandboxParametersID == "" || status.ExecutionAuthorized || status.LiveApproved {
		t.Fatal("read-only status omitted candidate or granted authority", status)
	}
}
