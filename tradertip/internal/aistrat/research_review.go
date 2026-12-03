package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"tradertip/internal/durablefile"
)

type researchReviewModels struct {
	Training string `json:"training"`
	Model    string `json:"model,omitempty"`
	Forecast string `json:"forecast"`
}
type researchReviewEvidence struct {
	Schema             string               `json:"schema"`
	Storage            string               `json:"storage"`
	Before             dailyJobBarrier      `json:"before"`
	BeforeArtifact     string               `json:"before_artifact"`
	BarrierSHA256      string               `json:"barrier_sha256"`
	Day                string               `json:"day"`
	Attempt            string               `json:"attempt"`
	DayHead            dailyJobHead         `json:"day_head"`
	StartID            string               `json:"start_id"`
	CheckpointID       string               `json:"checkpoint_id"`
	PrefixSHA256       string               `json:"prefix_sha256"`
	Reads              int                  `json:"acknowledged_reads"`
	PrefixComplete     bool                 `json:"prefix_complete"`
	CheckpointSealed   bool                 `json:"checkpoint_sealed"`
	ConfigurationID    string               `json:"configuration_id"`
	NamedBinaryID      string               `json:"named_binary_id"`
	CurrentModels      researchReviewModels `json:"current_saved_models"`
	OriginallyDeclared dailyModelRefs       `json:"original_declared_models"`
}

type ResearchReviewReport struct {
	Schema                  string                 `json:"schema"`
	State                   string                 `json:"state"`
	ID                      string                 `json:"proposal_id,omitempty"`
	Evidence                researchReviewEvidence `json:"evidence"`
	EligibleForAbandonment  bool                   `json:"eligible_for_abandonment"`
	PendingDecisionID       string                 `json:"pending_decision_id,omitempty"`
	PendingReason           string                 `json:"pending_reason,omitempty"`
	OriginalSuccessInferred bool                   `json:"original_success_inferred"`
	WorkerLivenessAttested  bool                   `json:"worker_liveness_attested"`
	OwnerAuthenticated      bool                   `json:"owner_authenticated"`
	ExecutionAuthorized     bool                   `json:"execution_authorized"`
	LiveApproved            bool                   `json:"live_approved"`
}

func validResearchReviewReason(reason string) bool {
	if len(reason) == 0 || len(reason) > 512 || strings.TrimSpace(reason) != reason || !utf8.ValidString(reason) {
		return false
	}
	for _, c := range reason {
		if c < 32 || c == 127 {
			return false
		}
	}
	return true
}
func validateResearchReviewEvidence(v researchReviewEvidence) error {
	for _, id := range []string{v.Storage, v.BarrierSHA256, v.StartID, v.CheckpointID, v.PrefixSHA256, v.ConfigurationID, v.NamedBinaryID} {
		if !trainingDigest(id) {
			return fmt.Errorf("invalid review evidence identity")
		}
	}
	day, err := time.ParseInLocation("2006-01-02", v.Day, mskZone)
	var original dailyJobBarrier
	if err != nil || day.Format("2006-01-02") != v.Day || v.Schema != "research-review-evidence-v1" || !dailyAttemptIdentity(v.Attempt) || v.DayHead.Day != v.Day || v.DayHead.Storage != v.Storage || v.DayHead.Version != 1 || v.DayHead.Count < 1 || v.DayHead.Count > dailyJobMaxEvents || !trainingDigest(v.DayHead.Last) || v.Reads < 0 || !validDailyRefs(v.OriginallyDeclared) || v.Before.Day != v.Day || len(v.BeforeArtifact) > 2048 || trainingJSON([]byte(v.BeforeArtifact), &original) != nil || original != v.Before || v.Before.Version != 1 || v.Before.Storage != v.Storage || trainingHash([]byte(v.BeforeArtifact)) != v.BarrierSHA256 || v.Before.State != "active" && v.Before.State != "checking" && v.Before.State != "review" {
		return fmt.Errorf("invalid review evidence boundary")
	}
	for _, id := range []string{v.CurrentModels.Training, v.CurrentModels.Forecast} {
		if !trainingDigest(strings.TrimPrefix(id, "legacy:")) {
			return fmt.Errorf("invalid current saved-model reference")
		}
	}
	if v.CurrentModels.Model != "" && !trainingDigest(v.CurrentModels.Model) {
		return fmt.Errorf("invalid current saved classifier")
	}
	return nil
}

func reviewSavedModels(ctx context.Context, cfg Config) (researchReviewModels, error) {
	var out researchReviewModels
	t, err := readTrainingSnapshotContext(ctx, cfg)
	if err != nil {
		return out, err
	}
	keys := make([]string, 0, len(t.Files))
	for key := range t.Files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if _, err := t.fileContext(ctx, key); err != nil {
			return out, err
		}
	}
	if t.Model != "" {
		raw, err := t.modelContext(ctx)
		if err != nil {
			return out, err
		}
		m := NewTradingModel(cfg.Model, FeatureDim(cfg))
		if err := m.loadModelBytes(raw); err != nil {
			return out, err
		}
	}
	f, err := readForecastSnapshotContext(ctx, cfg)
	if err != nil {
		return out, err
	}
	return researchReviewModels{Training: t.id, Model: t.Model, Forecast: f.id}, nil
}

// Inspect is a bounded read-only forensic view. It never infers a dead worker
// from a PID/age, alters a barrier, fits a model or grants trading authority.
func (s *AIStrategy) InspectResearchReviewContext(parent context.Context) (ResearchReviewReport, error) {
	if s == nil {
		return ResearchReviewReport{}, fmt.Errorf("research strategy required")
	}
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return ResearchReviewReport{}, err
	}
	defer cancel()
	report, err := inspectResearchReviewContext(withResearchCapture(ctx, nil), s.cfg)
	if err != nil {
		if cause := workCheck(ctx); cause != nil {
			return report, cause
		}
	}
	return report, err
}

func inspectResearchReviewContext(ctx context.Context, cfg Config) (ResearchReviewReport, error) {
	out := ResearchReviewReport{Schema: "research-review-proposal-v1", State: "not_required"}
	if err := workCheck(ctx); err != nil {
		return out, err
	}
	b, err := readDailyBarrier(ctx, cfg)
	if err != nil {
		return out, err
	}
	decisions, ids, err := readResearchReviewLog(ctx, cfg, b, true)
	if err != nil {
		return out, err
	}
	if b == nil || b.State == "idle" || b.State == "terminal" || b.State == "reviewed" {
		if b != nil && len(decisions) != b.ReviewSequence {
			return out, fmt.Errorf("pending review not bound to a reviewable barrier")
		}
		return out, nil
	}
	barrierBytes, err := trainingReadContext(ctx, filepath.Join(dailyBarrierRoot(cfg), "current.json"), 2048)
	if err != nil {
		return out, err
	}
	var original dailyJobBarrier
	if trainingJSON(barrierBytes, &original) != nil || original != *b {
		return out, fmt.Errorf("research barrier changed before its exact-byte capture")
	}
	day, _ := time.ParseInLocation("2006-01-02", b.Day, mskZone)
	view, err := readDailyJob(ctx, cfg, day, true)
	if err != nil || view == nil || view.start == nil {
		return out, errors.Join(err, fmt.Errorf("declared attempt history unavailable; cannot abandon by inference"))
	}
	if view.last.Kind == "terminal" && view.last.End.Status != "review_required" {
		return out, fmt.Errorf("terminal/global mismatch requires separate reconciliation")
	}
	if view.start.Start.InputCheckpointVersion != 1 {
		return out, fmt.Errorf("legacy attempt has no acknowledged input checkpoint")
	}
	prefix, head, checkpoint, err := readResearchCheckpointContext(ctx, cfg, day, view.start.Attempt, dailyEventID(view.start))
	if err != nil {
		return out, err
	}
	if err := verifyResearchCopiesContext(ctx, cfg, prefix); err != nil {
		return out, err
	}
	if view.last.Kind == "terminal" && (view.last.End.InputCheckpointSHA256 != checkpoint || view.last.End.InputsSHA256 != head.Receipt) {
		return out, fmt.Errorf("terminal checkpoint binding unavailable")
	}
	models, err := reviewSavedModels(ctx, cfg)
	if err != nil {
		return out, err
	}
	config, err := parameterConfigJSON(cfg)
	if err != nil {
		return out, err
	}
	binary, err := dailyBinaryIdentity(ctx)
	if err != nil {
		return out, err
	}
	input, _ := json.Marshal(prefix)
	e := researchReviewEvidence{Schema: "research-review-evidence-v1", Storage: rawStorageID(cfg), Before: *b, BeforeArtifact: string(barrierBytes), BarrierSHA256: trainingHash(barrierBytes), Day: view.head.Day, Attempt: view.start.Attempt, DayHead: view.head, StartID: dailyEventID(view.start), CheckpointID: checkpoint, PrefixSHA256: trainingHash(input), Reads: prefix.Reads, PrefixComplete: prefix.Complete, CheckpointSealed: head.Receipt != "", ConfigurationID: trainingHash(config), NamedBinaryID: binary, CurrentModels: models, OriginallyDeclared: view.start.Start.Before}
	if err := validateResearchReviewEvidence(e); err != nil {
		return out, err
	}
	// A proposal never silently combines different versions observed during IO.
	current, err := readDailyBarrier(ctx, cfg)
	if err != nil || current == nil || *current != *b {
		return out, fmt.Errorf("research barrier changed during inspection")
	}
	currentBytes, err := trainingReadContext(ctx, filepath.Join(dailyBarrierRoot(cfg), "current.json"), 2048)
	if err != nil || !bytes.Equal(currentBytes, barrierBytes) {
		return out, fmt.Errorf("research barrier bytes changed during inspection")
	}
	currentDay, err := readDailyJob(ctx, cfg, day, false)
	if err != nil || currentDay == nil || currentDay.head != view.head {
		return out, fmt.Errorf("research day changed during inspection")
	}
	_, id, err := researchCheckpointHeadContext(ctx, cfg, day, e.Attempt, e.StartID)
	if err != nil || id != checkpoint {
		return out, fmt.Errorf("research checkpoint changed during inspection")
	}
	currentModels, err := reviewSavedModels(ctx, cfg)
	if err != nil {
		return out, err
	}
	if currentModels != models {
		return out, fmt.Errorf("saved models changed during inspection")
	}
	if err := workCheck(ctx); err != nil {
		return out, err
	}
	out.ID, out.Evidence, out.EligibleForAbandonment, out.State = researchReviewProposalID(e), e, true, "ready_for_explicit_abandonment"
	if len(decisions) > b.ReviewSequence {
		pending := decisions[len(decisions)-1]
		if pending.ID != out.ID || pending.Previous != b.ReviewID {
			return out, fmt.Errorf("pending research decision no longer matches inspected state")
		}
		out.PendingDecisionID, out.PendingReason, out.State = ids[len(ids)-1], pending.Reason, "commit_pending"
	}
	return out, nil
}

// Abandon records an explicit local decision, never success or authentication
// of an owner. No training, Sandbox selection, financial limits or LIVE writes.
// An indexed-but-uncommitted exact decision may be retried with the same ID
// and reason; all other stale or conflicting proposals are rejected.
func (s *AIStrategy) AbandonResearchReviewContext(parent context.Context, expected, reason string) (out ResearchReviewReport, cause error) {
	if s == nil || !trainingDigest(expected) || !validResearchReviewReason(reason) {
		return ResearchReviewReport{}, fmt.Errorf("explicit proposal SHA256 and bounded reason required")
	}
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return ResearchReviewReport{}, err
	}
	defer cancel()
	defer func() {
		if cause != nil {
			if actual := workCheck(ctx); actual != nil {
				cause = actual
			}
		}
	}()
	ctx = withResearchCapture(ctx, nil)
	if err := workCheck(ctx); err != nil {
		return ResearchReviewReport{}, err
	}
	b, err := readDailyBarrier(ctx, s.cfg)
	if err != nil || b == nil {
		return ResearchReviewReport{}, errors.Join(err, fmt.Errorf("existing research barrier required"))
	}
	if err := dailySafeDirectory(dailyBarrierRoot(s.cfg)); err != nil {
		return ResearchReviewReport{}, err
	}
	unlock, err := lockTrainingStore(dailyBarrierRoot(s.cfg))
	if err != nil {
		return ResearchReviewReport{}, err
	}
	defer unlock()
	report, err := inspectResearchReviewContext(ctx, s.cfg)
	if err != nil {
		return report, err
	}
	if !report.EligibleForAbandonment || report.ID != expected {
		return report, fmt.Errorf("research review proposal is stale or not eligible")
	}
	if report.Evidence.Before.ReviewSequence >= dailyJobMaxEvents {
		return report, fmt.Errorf("research review history capacity reached")
	}
	var d *researchReviewDecision
	var id string
	if report.PendingDecisionID != "" {
		id = report.PendingDecisionID
		d, err = readResearchReviewDecision(ctx, s.cfg, id)
		if err != nil || d.Reason != reason {
			return report, fmt.Errorf("pending research decision requires its exact original reason")
		}
	} else {
		d = &researchReviewDecision{Schema: researchReviewSchema, Sequence: report.Evidence.Before.ReviewSequence + 1, Previous: report.Evidence.Before.ReviewID, Proposal: report.Evidence, ID: expected, At: time.Now().UTC(), Reason: reason, Action: "abandon_without_success"}
		raw, err := json.Marshal(d)
		if err != nil || len(raw) > researchReviewBytes {
			return report, fmt.Errorf("research decision outside byte boundary")
		}
		id = trainingHash(raw)
		path := researchReviewObject(s.cfg, id)
		if err := dailySafeDirectory(filepath.Dir(path)); err != nil {
			return report, err
		}
		if err := workCheck(ctx); err != nil {
			return report, err
		}
		if err := trainingMkdir(filepath.Dir(path)); err != nil {
			return report, err
		}
		old, err := trainingReadContext(ctx, path, researchReviewBytes)
		if err == nil && !bytes.Equal(old, raw) || err != nil && !os.IsNotExist(err) {
			return report, fmt.Errorf("research decision object unavailable")
		}
		if os.IsNotExist(err) {
			if err := durablefile.Write(path, raw, 0600); err != nil {
				return report, err
			}
		}
		s.log("[aistrat] research review object retained")
		index := researchReviewIndex(s.cfg, d.Sequence)
		if err := trainingMkdir(filepath.Dir(index)); err != nil {
			return report, err
		}
		if _, err := os.Lstat(index); !os.IsNotExist(err) {
			return report, fmt.Errorf("research decision index unavailable or already occupied")
		}
		if err := workCheck(ctx); err != nil {
			return report, err
		}
		if err := durablefile.Write(index, []byte(id+"\n"), 0600); err != nil {
			return report, err
		}
		s.log("[aistrat] research review decision indexed")
	}
	if err := workCheck(ctx); err != nil {
		return report, err
	}
	// Recheck the exact evidence after indexing, before the barrier commit.
	// Cooperative workers are excluded by the kernel lease; an unexpected
	// external change must still leave this decision pending, not certify it.
	confirmed, err := inspectResearchReviewContext(ctx, s.cfg)
	if err != nil {
		return report, err
	}
	if confirmed.ID != report.ID || confirmed.PendingDecisionID != id {
		return report, fmt.Errorf("research evidence changed before explicit commit")
	}
	current, err := readDailyBarrier(ctx, s.cfg)
	if err != nil || current == nil || *current != report.Evidence.Before {
		return report, fmt.Errorf("research review predecessor changed before commit")
	}
	next := dailyJobBarrier{Mode: current.Mode, State: "reviewed", Day: report.Evidence.Day, Attempt: report.Evidence.Attempt, Event: report.Evidence.DayHead.Last, Outcome: "abandoned_without_success", ReviewSequence: d.Sequence, ReviewID: id}
	if err := saveDailyBarrier(s.cfg, current, next); err != nil {
		return report, err
	}
	s.log("[aistrat] research review abandonment committed")
	report.State, report.PendingDecisionID, report.EligibleForAbandonment = "abandoned_without_success", id, false
	return report, nil
}
