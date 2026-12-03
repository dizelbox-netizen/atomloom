package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
)

const sandboxReleaseSchema = "ai-sandbox-observation-release-v1"
const sandboxReleaseMax = 10000

type SandboxAccountScope struct {
	Broker  string `json:"broker"`
	Account string `json:"account"`
}
type sandboxRelease struct {
	Schema     string              `json:"schema"`
	Scope      string              `json:"scope"`
	Storage    string              `json:"storage"`
	Account    SandboxAccountScope `json:"account"`
	Sequence   int                 `json:"sequence"`
	Previous   string              `json:"previous,omitempty"`
	Candidate  string              `json:"candidate"`
	Parameters string              `json:"parameters"`
	Review     string              `json:"technical_review"`
	At         time.Time           `json:"at"`
}
type sandboxReleaseHead struct {
	Version  int    `json:"version"`
	Sequence int    `json:"sequence"`
	ID       string `json:"id"`
}
type sandboxModelGeneration struct {
	id         string
	release    sandboxRelease
	parameters *ParametersSnapshot
	options    SandboxCandidateOptions
	boundAt    time.Time
}
type SandboxAdmissionStatus struct {
	Schema              string `json:"schema"`
	State               string `json:"state"`
	Scope               string `json:"scope"`
	GenerationID        string `json:"generation_id,omitempty"`
	CandidateID         string `json:"candidate_id,omitempty"`
	ParametersID        string `json:"parameters_id,omitempty"`
	Issue               string `json:"issue,omitempty"`
	TechnicalReviewOnly bool   `json:"technical_review_only"`
	ValidatedOOS        bool   `json:"validated_oos"`
	ExecutionAuthorized bool   `json:"execution_authorized"`
	LiveApproved        bool   `json:"live_approved"`
}

func validSandboxScope(a SandboxAccountScope) bool {
	return a.Broker == "tinkoff" && dailyAttemptIdentity(a.Account)
}
func sandboxReleaseRoot(cfg Config, a SandboxAccountScope) string {
	return filepath.Join(cfg.BaseDir(), "model-admissions", a.Broker, a.Account)
}
func sandboxReleasePath(root string, n int) string {
	return filepath.Join(root, "events", fmt.Sprintf("%06d.json", n))
}
func readSandboxReleaseContext(ctx context.Context, cfg Config, scope SandboxAccountScope) (*sandboxModelGeneration, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if !validSandboxScope(scope) {
		return nil, fmt.Errorf("explicit supported sandbox account required")
	}
	root := sandboxReleaseRoot(cfg, scope)
	if err := dailySafeDirectory(root); err != nil {
		return nil, err
	}
	marker, me := trainingReadContext(ctx, filepath.Join(root, "activated.json"), 256)
	raw, he := trainingReadContext(ctx, filepath.Join(root, "current.json"), 1024)
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if os.IsNotExist(me) && os.IsNotExist(he) {
		entries, err := os.ReadDir(root)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, e := range entries {
			if e.Name() != "writer.lock" {
				return nil, fmt.Errorf("unexplained sandbox release artifacts")
			}
		}
		return nil, nil
	}
	if me != nil || he != nil || string(marker) != `{"version":1}` {
		return nil, fmt.Errorf("sandbox release head/activation unavailable")
	}
	var h sandboxReleaseHead
	if trainingJSON(raw, &h) != nil || h.Version != 1 || h.Sequence < 1 || h.Sequence > sandboxReleaseMax || !trainingDigest(h.ID) {
		return nil, fmt.Errorf("invalid sandbox release head")
	}
	if err := dailySafeDirectory(filepath.Join(root, "events")); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(root, "events"))
	if err != nil || len(entries) != h.Sequence {
		return nil, fmt.Errorf("sandbox release event index mismatch")
	}
	for _, e := range entries {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return nil, err
		}
		var n int
		if _, err := fmt.Sscanf(e.Name(), "%d.json", &n); err != nil || n < 1 || n > h.Sequence || e.Name() != fmt.Sprintf("%06d.json", n) || !e.Type().IsRegular() {
			return nil, fmt.Errorf("invalid sandbox release event index")
		}
	}
	expected := h.ID
	var latest sandboxRelease
	var nextAt time.Time
	for n := h.Sequence; n > 0; n-- {
		bytes, err := trainingReadContext(ctx, sandboxReleasePath(root, n), 4096)
		if err != nil || trainingHash(bytes) != expected {
			return nil, fmt.Errorf("sandbox release chain unavailable")
		}
		var release sandboxRelease
		if trainingJSON(bytes, &release) != nil || release.Schema != sandboxReleaseSchema || release.Scope != sandboxObservationScope || release.Storage != rawStorageID(cfg) || release.Account != scope || release.Sequence != n || release.At.IsZero() || release.At.After(time.Now()) || !nextAt.IsZero() && release.At.After(nextAt) || !trainingDigest(release.Candidate) || !trainingDigest(release.Parameters) || !trainingDigest(release.Review) || n == 1 && release.Previous != "" || n > 1 && !trainingDigest(release.Previous) {
			return nil, fmt.Errorf("invalid sandbox release identity or scope")
		}
		if n == h.Sequence {
			latest = release
		}
		expected, nextAt = release.Previous, release.At
	}
	doc, p, err := readSandboxCandidateContext(ctx, cfg, latest.Candidate)
	if err != nil || doc.Parameters != latest.Parameters {
		return nil, fmt.Errorf("released sandbox candidate unavailable")
	}
	reviewBytes, err := sandboxReadObject(ctx, cfg, latest.Review, 1<<20)
	if err != nil {
		return nil, err
	}
	var review SandboxTechnicalReview
	if trainingJSON(reviewBytes, &review) != nil || review.Schema != sandboxReviewSchema || review.Scope != sandboxObservationScope || review.CandidateID != latest.Candidate || review.ParametersID != latest.Parameters || !review.EligibleForObservation || review.At.After(latest.At) || review.ValidatedOOS || review.ExecutionAuthorized || review.LiveApproved {
		return nil, fmt.Errorf("sandbox technical review invalid")
	}
	// Recompute rather than trusting a saved passed=true assertion. Original
	// review time is retained, and all native input bindings are checked again.
	recomputed, err := reviewSandboxCandidateContext(ctx, cfg, latest.Candidate, review.At)
	if err != nil {
		return nil, err
	}
	bytes, _ := json.Marshal(recomputed)
	if string(bytes) != string(reviewBytes) {
		return nil, fmt.Errorf("sandbox review differs from independent recomputation")
	}
	return &sandboxModelGeneration{id: h.ID, release: latest, parameters: p, options: doc.Options}, nil
}

// SelectSandboxCandidateContext records only an explicit virtual-observation
// selection. It does not mutate a running model, limits, orders or LIVE mode.
// The trainer never invokes this writer. expected="NONE" is first selection;
// otherwise the caller must name the exact preceding immutable generation.
func (s *AIStrategy) SelectSandboxCandidateContext(parent context.Context, candidate, expected string, scope SandboxAccountScope) (SandboxAdmissionStatus, error) {
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return SandboxAdmissionStatus{}, err
	}
	defer cancel()
	ctx = withResearchCapture(ctx, nil)
	// The writer lock creates persistent directories. An already canceled
	// request must return before acquiring it or leaving any release state.
	if err := workCheck(ctx); err != nil {
		return SandboxAdmissionStatus{}, err
	}
	if !validSandboxScope(scope) || expected != "NONE" && !trainingDigest(expected) {
		return SandboxAdmissionStatus{}, fmt.Errorf("explicit sandbox scope and expected generation required")
	}
	root := sandboxReleaseRoot(s.cfg, scope)
	if err := dailySafeDirectory(root); err != nil {
		return SandboxAdmissionStatus{}, err
	}
	unlock, err := lockTrainingStore(root)
	if err != nil {
		return SandboxAdmissionStatus{}, err
	}
	defer unlock()
	previous, err := readSandboxReleaseContext(ctx, s.cfg, scope)
	if err != nil {
		return SandboxAdmissionStatus{}, err
	}
	sequence, prior := 1, ""
	if previous != nil {
		sequence, prior = previous.release.Sequence+1, previous.id
	}
	if expected == "NONE" && previous != nil || expected != "NONE" && prior != expected {
		return SandboxAdmissionStatus{}, fmt.Errorf("sandbox selection compare-and-swap conflict")
	}
	if sequence > sandboxReleaseMax {
		return SandboxAdmissionStatus{}, fmt.Errorf("sandbox selection history capacity reached")
	}
	at := time.Now().UTC()
	review, err := reviewSandboxCandidateContext(ctx, s.cfg, candidate, at)
	if err != nil {
		return SandboxAdmissionStatus{}, err
	}
	reviewBytes, err := json.Marshal(review)
	if err != nil {
		return SandboxAdmissionStatus{}, err
	}
	reviewID, err := sandboxPutObject(ctx, s.cfg, reviewBytes)
	if err != nil {
		return SandboxAdmissionStatus{}, err
	}
	if !review.EligibleForObservation {
		return SandboxAdmissionStatus{}, fmt.Errorf("sandbox candidate technical review rejected: %v", review.Rejections)
	}
	release := sandboxRelease{Schema: sandboxReleaseSchema, Scope: sandboxObservationScope, Storage: rawStorageID(s.cfg), Account: scope, Sequence: sequence, Previous: prior, Candidate: candidate, Parameters: review.ParametersID, Review: reviewID, At: at}
	raw, err := json.Marshal(release)
	if err != nil {
		return SandboxAdmissionStatus{}, err
	}
	id := trainingHash(raw)
	if err := trainingMkdir(filepath.Join(root, "events")); err != nil {
		return SandboxAdmissionStatus{}, err
	}
	path := sandboxReleasePath(root, sequence)
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return SandboxAdmissionStatus{}, fmt.Errorf("sandbox event slot already exists or unavailable")
	}
	if err := workCheck(ctx); err != nil {
		return SandboxAdmissionStatus{}, err
	}
	if err := durablefile.Write(path, raw, 0600); err != nil {
		return SandboxAdmissionStatus{}, err
	}
	if previous == nil {
		if err := durablefile.Write(filepath.Join(root, "activated.json"), []byte(`{"version":1}`), 0600); err != nil {
			return SandboxAdmissionStatus{}, err
		}
	}
	head, _ := json.Marshal(sandboxReleaseHead{Version: 1, Sequence: sequence, ID: id})
	if err := durablefile.Write(filepath.Join(root, "current.json"), head, 0600); err != nil {
		return SandboxAdmissionStatus{}, err
	}
	return SandboxAdmissionStatus{Schema: "ai-sandbox-admission-status-v1", State: "selected_for_next_start", Scope: sandboxObservationScope, GenerationID: id, CandidateID: candidate, ParametersID: review.ParametersID, TechnicalReviewOnly: true}, nil
}

// Call only from the broker-sandbox bootstrap with the actual selected account.
// A process binds at most one immutable generation; a later selection is staged
// for a separately controlled restart and cannot silently hot-swap trading.
func (s *AIStrategy) LoadSandboxAdmissionContext(parent context.Context, scope SandboxAccountScope) error {
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return err
	}
	defer cancel()
	ctx = withResearchCapture(ctx, nil)
	generation, err := readSandboxReleaseContext(ctx, s.cfg, scope)
	if err != nil {
		if workCheck(ctx) != nil {
			return workCheck(ctx)
		}
		return err
	}
	if generation == nil {
		return ErrSandboxModelNotAdmitted
	}
	actual, err := parameterConfigJSON(s.cfg)
	if err != nil || string(actual) != string(generation.parameters.document.Config) {
		return fmt.Errorf("sandbox generation configuration differs")
	}
	if err := catchUpLock(ctx, s.sandboxAdmissionMu.TryLock); err != nil {
		return err
	}
	defer s.sandboxAdmissionMu.Unlock()
	if s.sandboxAdmission != nil {
		if s.sandboxAdmission.id != generation.id || s.sandboxAdmission.release.Account != scope {
			return fmt.Errorf("sandbox generation already bound; controlled restart required")
		}
		return nil
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	generation.boundAt = time.Now()
	s.sandboxAdmission = generation
	return nil
}
func (s *AIStrategy) SandboxAdmissionStatus() SandboxAdmissionStatus {
	v := SandboxAdmissionStatus{Schema: "ai-sandbox-admission-status-v1", State: "not_selected", Scope: sandboxObservationScope, TechnicalReviewOnly: true}
	if s == nil {
		return v
	}
	if !s.sandboxAdmissionMu.TryRLock() {
		v.State, v.Issue = "unavailable", "admission_busy"
		return v
	}
	defer s.sandboxAdmissionMu.RUnlock()
	if g := s.sandboxAdmission; g != nil {
		v.State, v.GenerationID, v.CandidateID, v.ParametersID = "bound_for_sandbox_observation", g.id, g.release.Candidate, g.release.Parameters
	}
	return v
}
func (s *AIStrategy) sandboxGeneration() (*sandboxModelGeneration, error) {
	if s == nil {
		return nil, ErrSandboxModelNotAdmitted
	}
	if !s.sandboxAdmissionMu.TryRLock() {
		return nil, ErrTradeInputsBusy
	}
	defer s.sandboxAdmissionMu.RUnlock()
	if s.sandboxAdmission == nil {
		return nil, ErrSandboxModelNotAdmitted
	}
	return s.sandboxAdmission, nil
}
func (s *AIStrategy) SnapshotTradingParameters() (*ParametersSnapshot, error) {
	g, err := s.sandboxGeneration()
	if err != nil {
		return nil, err
	}
	return g.parameters, nil
}
