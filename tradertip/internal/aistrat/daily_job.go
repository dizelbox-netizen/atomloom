package aistrat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type dailySourceReceipt struct {
	Scope string            `json:"scope,omitempty"`
	Day   string            `json:"day"`
	Files map[string]string `json:"files"`
	Rows  int               `json:"rows"`
}

func (v dailySourceReceipt) id() string { raw, _ := json.Marshal(v); return trainingHash(raw) }

type dailyModelRefs struct {
	Observed          bool   `json:"observed"`
	Classifier        string `json:"classifier,omitempty"`
	Forecast          string `json:"forecast,omitempty"`
	ClassifierRaw     string `json:"classifier_raw,omitempty"`
	ClassifierDataset string `json:"classifier_dataset,omitempty"`
}

type dailyJobStart struct {
	ReviewID               string             `json:"review_id,omitempty"`
	InputCheckpointVersion int                `json:"input_checkpoint_version,omitempty"`
	Mode                   string             `json:"mode"`
	Configuration          json.RawMessage    `json:"configuration"`
	ConfigSHA256           string             `json:"config_sha256"`
	NamedBinarySHA256      string             `json:"named_binary_sha256"`
	RuntimeImageAttested   bool               `json:"runtime_image_attested"`
	Source                 dailySourceReceipt `json:"source"`
	Policy                 FinalizationPolicy `json:"policy"`
	Limits                 WorkLimits         `json:"limits"`
	Before                 dailyModelRefs     `json:"before"`
}

type dailyJobEnd struct {
	RelabelCompletedFiles int            `json:"relabel_completed_files,omitempty"`
	RelabelTotalFiles     int            `json:"relabel_total_files,omitempty"`
	RelabelStageID        string         `json:"relabel_stage_id,omitempty"`
	RelabelCompletedDays  int            `json:"relabel_completed_days,omitempty"`
	RelabelTotalDays      int            `json:"relabel_total_days,omitempty"`
	CalibrationPublished  string         `json:"calibration_published,omitempty"`
	SandboxCandidateID    string         `json:"sandbox_candidate_id,omitempty"`
	SandboxParametersID   string         `json:"sandbox_parameters_id,omitempty"`
	InputCheckpointSHA256 string         `json:"input_checkpoint_sha256,omitempty"`
	WorkerMode            string         `json:"worker_mode,omitempty"`
	WorkflowComplete      bool           `json:"workflow_complete,omitempty"`
	InputsSHA256          string         `json:"inputs_sha256,omitempty"`
	InputsComplete        bool           `json:"inputs_complete,omitempty"`
	InputReads            int            `json:"input_reads,omitempty"`
	InputEntries          int            `json:"input_entries,omitempty"`
	Status                string         `json:"status"`
	Phase                 string         `json:"phase"`
	Issue                 string         `json:"issue,omitempty"`
	Usage                 WorkUsage      `json:"usage"`
	RemainingDays         int            `json:"remaining_days"`
	Published             bool           `json:"classifier_published"`
	ModelTrained          bool           `json:"classifier_trained"`
	ForecastRetrained     bool           `json:"forecast_retrained"`
	ShapesRefreshed       bool           `json:"shapes_refreshed"`
	After                 dailyModelRefs `json:"after"`
	SourceRechecked       bool           `json:"source_rechecked"`
}

func validDailyRefs(v dailyModelRefs) bool {
	for _, id := range []string{v.Classifier, v.ClassifierRaw, v.ClassifierDataset} {
		if id != "" && !trainingDigest(id) {
			return false
		}
	}
	// Forecast's existing legacy reader uses a typed content identity even when
	// no committed forecast head exists. Preserve that namespace explicitly.
	if v.Forecast != "" && !trainingDigest(v.Forecast) && !(strings.HasPrefix(v.Forecast, "legacy:") && trainingDigest(strings.TrimPrefix(v.Forecast, "legacy:"))) {
		return false
	}
	return true
}
func validateDailyStart(v *dailyJobStart) error {
	if v.ReviewID != "" && !trainingDigest(v.ReviewID) {
		return fmt.Errorf("invalid explicit research review reference")
	}
	if v.InputCheckpointVersion != 0 && v.InputCheckpointVersion != 1 {
		return fmt.Errorf("unknown input checkpoint version")
	}
	if !dailyResearchMode(v.Mode) && !workerResearchMode(v.Mode) || !trainingDigest(v.ConfigSHA256) || trainingHash(v.Configuration) != v.ConfigSHA256 || !trainingDigest(v.NamedBinarySHA256) || v.RuntimeImageAttested || !v.Before.Observed || !validDailyRefs(v.Before) || v.Source.Files == nil || v.Source.Rows < 0 || len(v.Source.Files) > dailyRawFileLimit {
		return fmt.Errorf("invalid daily start bindings")
	}
	cfg, err := ParsePredictiveConfiguration(v.Configuration)
	if err != nil {
		return err
	}
	p, err := v.Policy.Normalized(cfg.AnalysisIntervalMin)
	if err != nil || p != v.Policy {
		return fmt.Errorf("invalid daily policy")
	}
	lim, err := v.Limits.normalized()
	if err != nil || lim != v.Limits {
		return fmt.Errorf("invalid daily limits")
	}
	day, err := time.ParseInLocation("2006-01-02", v.Source.Day, mskZone)
	if err != nil || day.Format("2006-01-02") != v.Source.Day {
		return fmt.Errorf("invalid daily source date")
	}
	if dailyResearchMode(v.Mode) && v.Source.Scope != "" || workerResearchMode(v.Mode) && (v.Source.Scope != "actual_context_reads" || len(v.Source.Files) != 0 || v.Source.Rows != 0) {
		return fmt.Errorf("research source scope incompatible with worker")
	}
	for name, id := range v.Source.Files {
		if !trainingKey(name) || !strings.HasPrefix(name, day.Format("2006/01/02/")) || !trainingDigest(id) {
			return fmt.Errorf("invalid daily source receipt")
		}
	}
	return nil
}
func validateDailyEnd(v *dailyJobEnd) error {
	if v.RelabelTotalFiles < 0 || v.RelabelCompletedFiles < 0 || v.RelabelCompletedFiles > v.RelabelTotalFiles || v.RelabelTotalFiles > 0 && (v.WorkerMode != "full_relabel" || v.RelabelStageID == "") {
		return fmt.Errorf("invalid full relabel file progress")
	}

	if v.RelabelStageID != "" && (!trainingDigest(v.RelabelStageID) || v.WorkerMode != "full_relabel" || v.RelabelCompletedDays < 0 || v.RelabelTotalDays < 1 || v.RelabelCompletedDays > v.RelabelTotalDays) || v.RelabelStageID == "" && (v.RelabelCompletedDays != 0 || v.RelabelTotalDays != 0) {
		return fmt.Errorf("invalid full relabel staging outcome")
	}

	if (v.SandboxCandidateID == "") != (v.SandboxParametersID == "") || v.SandboxCandidateID != "" && (!trainingDigest(v.SandboxCandidateID) || !trainingDigest(v.SandboxParametersID)) {
		return fmt.Errorf("invalid staged sandbox candidate reference")
	}
	if v.InputCheckpointSHA256 != "" && !trainingDigest(v.InputCheckpointSHA256) {
		return fmt.Errorf("invalid input checkpoint reference")
	}
	if v.InputsSHA256 != "" && !trainingDigest(v.InputsSHA256) || v.InputsComplete && v.InputsSHA256 == "" || v.InputReads < 0 || v.InputEntries < 0 || v.InputEntries > researchReceiptMaxEntries || v.Status == "completed" && v.InputsSHA256 != "" && !v.InputsComplete {
		return fmt.Errorf("invalid daily input evidence")
	}
	if v.Status != "completed" && v.Status != "failed" && v.Status != "canceled" && v.Status != "deferred" && v.Status != "review_required" || v.Usage.Bytes < 0 || v.Usage.Files < 0 || v.Usage.Rows < 0 || v.RemainingDays < 0 || len(v.Phase) > 64 || !validDailyRefs(v.After) {
		return fmt.Errorf("invalid daily outcome: status=%s phase=%s usage=%+v remaining=%d references_valid=%t", v.Status, v.Phase, v.Usage, v.RemainingDays, validDailyRefs(v.After))
	}
	if v.CalibrationPublished != "" && (v.CalibrationPublished != "network" && v.CalibrationPublished != "shape" || v.WorkerMode != "calibration_"+v.CalibrationPublished) {
		return fmt.Errorf("invalid calibration publication scope")
	}
	if v.WorkerMode != "" && !workerResearchMode(v.WorkerMode) {
		return fmt.Errorf("unknown terminal worker mode")
	}
	if v.Status == "completed" && (v.WorkerMode == "" && !v.SourceRechecked || v.WorkerMode != "" && (!v.InputsComplete || v.InputsSHA256 == "") || !v.After.Observed || v.Issue != "") {
		return fmt.Errorf("unverified completed daily outcome")
	}
	if v.Issue != "" && v.Issue != "workflow_failed" && v.Issue != "context_canceled" && v.Issue != "resource_deferred" && v.Issue != "evidence_incomplete" && v.Issue != "source_changed" {
		return fmt.Errorf("invalid daily issue code")
	}
	return nil
}

func (s *AIStrategy) dailyModelReferences() dailyModelRefs {
	var v dailyModelRefs
	if !s.mu.TryRLock() {
		return v
	}
	defer s.mu.RUnlock()
	if !s.forecastMu.TryRLock() {
		return v
	}
	defer s.forecastMu.RUnlock()
	if !s.mdl.mu.TryRLock() {
		return v
	}
	defer s.mdl.mu.RUnlock()
	v.Observed, v.Classifier, v.Forecast = true, s.modelStorageID, s.forecastStoreID
	if s.mdl.fit != nil {
		v.ClassifierRaw, v.ClassifierDataset = s.mdl.fit.RawInputsSHA256, s.mdl.fit.DatasetSHA256
	}
	return v
}

func dailySourceContext(ctx context.Context, cfg Config, day time.Time) (dailySourceReceipt, error) {
	v := dailySourceReceipt{Day: forecastDate(day).Format("2006-01-02"), Files: map[string]string{}}
	root := filepath.Join(cfg.BaseDir(), "raw", forecastDate(day).Format("2006/01/02"))
	for p := root; ; p = filepath.Dir(p) {
		if err := workCheck(ctx); err != nil {
			return v, err
		}
		st, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return v, err
		}
		if err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
			return v, fmt.Errorf("daily raw path is nonregular")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	for _, entry := range entries {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return v, err
		}
		if strings.HasPrefix(entry.Name(), ".") || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
			continue
		}
		ticker := strings.TrimSuffix(entry.Name(), ".txt")
		inputs := map[string]string{}
		rows, err := readCatchUpTicker(ctx, cfg, day, ticker, inputs)
		if err != nil {
			return v, err
		}
		digest := inputs[filepath.Join(root, entry.Name())]
		if !trainingDigest(digest) {
			return v, fmt.Errorf("daily source disappeared during capture")
		}
		v.Files[forecastDate(day).Format("2006/01/02/")+entry.Name()] = digest
		v.Rows += len(rows)
		if len(v.Files) > dailyRawFileLimit {
			return v, fmt.Errorf("daily source file capacity reached")
		}
	}
	return v, nil
}

// An interrupted attempt can take the next archive revision when it published
// no research results and each revised file extends its previously read bytes.
func canRetryDailySourceAppend(ctx context.Context, cfg Config, old *dailyJobStart, end *dailyJobEnd, next *dailyJobStart) (bool, error) {
	if end.Status != "canceled" || !end.InputsComplete || end.InputCheckpointSHA256 == "" ||
		end.WorkflowComplete || end.Published || end.ModelTrained || end.ForecastRetrained || end.ShapesRefreshed ||
		end.CalibrationPublished != "" || end.SandboxCandidateID != "" ||
		!end.After.Observed || end.After != old.Before || end.After != next.Before ||
		old.ConfigSHA256 != next.ConfigSHA256 || old.Mode != next.Mode ||
		len(old.Source.Files) == 0 || next.Source.Rows <= old.Source.Rows {
		return false, nil
	}
	for name, previous := range old.Source.Files {
		current := next.Source.Files[name]
		if current == previous {
			continue
		}
		if !trainingDigest(current) {
			return false, nil
		}
		prefix, err := trainingReadContext(ctx, researchInputObject(cfg, previous), trainingMaxBytes)
		if err != nil || trainingHash(prefix) != previous {
			return false, workCheck(ctx)
		}
		updated, err := trainingReadContext(ctx, researchInputObject(cfg, current), trainingMaxBytes)
		if err != nil || trainingHash(updated) != current {
			return false, workCheck(ctx)
		}
		if len(prefix) >= len(updated) || !bytes.HasSuffix(prefix, []byte{'\n'}) || !bytes.HasPrefix(updated, prefix) {
			return false, nil
		}
	}
	return true, workCheck(ctx)
}

// Identity of the named executable file, not an attestation of a loaded image
// or complete source/dependency archive. No path/secret is recorded. A process
// caches one successful bounded read; canceled reads never populate the cache.
var dailyBinaryCache struct {
	sync.Mutex
	id string
}

func dailyBinaryIdentity(ctx context.Context) (string, error) {
	if err := catchUpLock(ctx, dailyBinaryCache.TryLock); err != nil {
		return "", err
	}
	defer dailyBinaryCache.Unlock()
	if dailyBinaryCache.id != "" {
		return dailyBinaryCache.id, nil
	}
	name, err := os.Executable()
	if err != nil {
		return "", err
	}
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 256<<20 {
		return "", fmt.Errorf("named executable outside metadata budget")
	}
	h := sha256.New()
	n, err := io.CopyBuffer(h, workReader{ctx: ctx, read: io.LimitReader(f, st.Size()+1)}, make([]byte, 64<<10))
	if err != nil {
		return "", err
	}
	after, se := f.Stat()
	named, ne := os.Lstat(name)
	if se != nil || ne != nil || n != st.Size() || !os.SameFile(st, named) || !after.ModTime().Equal(st.ModTime()) || after.Size() != st.Size() {
		return "", fmt.Errorf("named executable changed")
	}
	if err := workCheck(ctx); err != nil {
		return "", err
	}
	dailyBinaryCache.id = hex.EncodeToString(h.Sum(nil))
	return dailyBinaryCache.id, nil
}

type dailyJobAttempt struct {
	sandboxCandidate  string
	sandboxParameters string
	cfg               Config
	day               time.Time
	view              *dailyJobView
	release           func()
	currentRefs       func() dailyModelRefs
}

func (s *AIStrategy) beginDailyJob(ctx context.Context, day time.Time, mode string, preflight ...func(context.Context)) (attempt *dailyJobAttempt, acknowledged bool, err error) {
	if err = workCheck(ctx); err != nil {
		return nil, false, err
	}
	if err = forecastSafeRoot(s.cfg); err != nil {
		return nil, false, err
	}
	if err = dailySafeDirectory(dailyJobRoot(s.cfg, day)); err != nil {
		return nil, false, fmt.Errorf("%w: daily journal path unavailable", ErrDailyResearchReview)
	}
	unlock, err := lockTrainingStore(dailyBarrierRoot(s.cfg))
	if err != nil {
		return nil, false, err
	}
	var once sync.Once
	release := func() { once.Do(unlock) }
	keep := false
	defer func() {
		if !keep {
			release()
		}
	}()
	barrier, err := readDailyBarrier(ctx, s.cfg)
	if err != nil {
		if deferred := workCheck(ctx); deferred != nil {
			return nil, false, deferred
		}
		return nil, false, fmt.Errorf("%w: global daily evidence unavailable", ErrDailyResearchReview)
	}
	if err := checkDailyBarrier(ctx, s.cfg, barrier); err != nil {
		return nil, false, err
	}
	if err := archiveGuard(ctx, s.cfg, mode); err != nil {
		return nil, false, err
	}
	prior := dailyJobBarrier{Version: 1, Storage: rawStorageID(s.cfg), State: "idle"}
	if barrier != nil {
		prior = *barrier
	}
	pending := dailyJobBarrier{Mode: mode, State: "checking", Day: forecastDate(day).Format("2006-01-02"), Attempt: uuid.NewString()}
	if err := saveDailyBarrier(s.cfg, barrier, pending); err != nil {
		return nil, false, fmt.Errorf("%w: daily preflight acknowledgement failed", ErrDailyResearchReview)
	}
	restore := true
	defer func() {
		if restore && errors.Is(err, ErrDailyResearchReview) {
			restore = false
			pending.State, pending.Issue = "review", "input_evidence_unavailable"
			if saveErr := saveDailyBarrier(s.cfg, &pending, pending); saveErr != nil {
				err = errors.Join(err, saveErr)
			}
		}
		if restore {
			if saveErr := saveDailyBarrier(s.cfg, &pending, prior); saveErr != nil {
				err = errors.Join(err, fmt.Errorf("%w: daily preflight cleanup failed", ErrDailyResearchReview))
			}
		}
	}()
	view, err := readDailyJob(ctx, s.cfg, day, true)
	if err != nil {
		if deferred := workCheck(ctx); deferred != nil {
			return nil, false, deferred
		}
		restore = false
		pending.State, pending.Issue = "review", "journal_unavailable"
		_ = saveDailyBarrier(s.cfg, &pending, pending)
		return nil, false, fmt.Errorf("%w: daily journal unavailable", ErrDailyResearchReview)
	}
	hold := func(issue string) (*dailyJobAttempt, bool, error) {
		restore = false
		pending.State, pending.Issue = "review", issue
		if saveErr := saveDailyBarrier(s.cfg, &pending, pending); saveErr != nil {
			return nil, false, fmt.Errorf("%w: global review persistence failed", ErrDailyResearchReview)
		}
		if view != nil && view.last != nil && view.last.Kind != "review" {
			_, saveErr := appendDailyJob(s.cfg, day, view, dailyJobEvent{Kind: "review", Attempt: view.last.Attempt, Issue: issue})
			if saveErr != nil {
				return nil, false, fmt.Errorf("%w: review persistence failed", ErrDailyResearchReview)
			}
		}
		return nil, false, fmt.Errorf("%w: %s", ErrDailyResearchReview, issue)
	}
	reviewedFrom := ""
	if view != nil && view.last != nil {
		if view.last.Kind == "review" || view.last.Kind == "start" || view.last.End != nil && view.last.End.Status == "review_required" {
			reviewedFrom, err = researchReviewedBoundary(ctx, s.cfg, view)
			if err != nil {
				return nil, false, err
			}
		}
		if reviewedFrom == "" && view.last.Kind == "review" {
			return hold(view.last.Issue)
		}
		if reviewedFrom == "" && view.last.Kind == "start" {
			return hold("unfinished_attempt")
		}
		if reviewedFrom == "" && view.last.End != nil && view.last.End.Status == "review_required" {
			return hold("source_changed")
		}
	}
	source := dailySourceReceipt{Day: forecastDate(day).Format("2006-01-02"), Files: map[string]string{}, Scope: "actual_context_reads"}
	if dailyResearchMode(mode) {
		source, err = dailySourceContext(ctx, s.cfg, day)
	}
	if err != nil {
		return nil, false, err
	}
	config, err := parameterConfigJSON(s.cfg)
	if err != nil {
		return nil, false, err
	}
	binary, err := dailyBinaryIdentity(ctx)
	if err != nil {
		return nil, false, err
	}
	policy, err := s.cfg.Finalization.Normalized(s.cfg.AnalysisIntervalMin)
	if err != nil {
		return nil, false, err
	}
	limits, err := s.cfg.CatchUpWork.normalized()
	if err != nil {
		return nil, false, err
	}
	before := s.dailyModelReferences()
	if workerResearchMode(mode) {
		before, err = s.workerModelReferencesContext(ctx)
		if err != nil {
			return nil, false, err
		}
	}
	if !before.Observed {
		return nil, false, fmt.Errorf("daily model references busy")
	}
	start := &dailyJobStart{ReviewID: reviewedFrom, Mode: mode, Configuration: config, ConfigSHA256: trainingHash(config), NamedBinarySHA256: binary, Source: source, Policy: policy, Limits: limits, Before: before}
	if researchCapture(ctx) != nil {
		start.InputCheckpointVersion = 1
	}
	if err := validateDailyStart(start); err != nil {
		return nil, false, err
	}
	if reviewedFrom == "" && view != nil && view.start != nil && dailyResearchMode(mode) && dailyResearchMode(view.start.Start.Mode) {
		old := view.start.Start
		if old.Source.id() != source.id() {
			appendOnly, err := canRetryDailySourceAppend(ctx, s.cfg, old, view.last.End, start)
			if err != nil {
				return nil, false, err
			}
			if !appendOnly {
				return hold("source_changed")
			}
		}
		if view.last.End.Status == "completed" {
			end := view.last.End
			if inputID := end.InputsSHA256; inputID != "" {
				if err := verifyResearchReceipt(ctx, s.cfg, inputID); err != nil {
					if deferred := workCheck(ctx); deferred != nil {
						return nil, false, deferred
					}
					return hold("input_evidence_unavailable")
				}
			}
			// A sealed historical completion remains evidence about its original
			// executable. A later build must record its own identity on new work.
			sealed := old.InputCheckpointVersion == 1 && end.InputCheckpointSHA256 != "" &&
				end.InputsComplete && end.InputsSHA256 != "" && end.SourceRechecked
			if old.ConfigSHA256 != start.ConfigSHA256 || old.NamedBinarySHA256 != binary && !sealed {
				return hold("configuration_or_artifact_changed")
			}
			if old.NamedBinarySHA256 != binary {
				prefix, head, id, err := readResearchCheckpointContext(ctx, s.cfg, day, view.start.Attempt, dailyEventID(view.start))
				if err != nil || id != end.InputCheckpointSHA256 || !prefix.Complete || head.Receipt != end.InputsSHA256 {
					if deferred := workCheck(ctx); deferred != nil {
						return nil, false, deferred
					}
					return hold("input_evidence_unavailable")
				}
			}
			if end.After != before {
				return hold("model_reference_changed")
			}
			return nil, true, nil
		}
	}
	for _, read := range preflight {
		if read != nil {
			read(ctx)
		}
	}
	restore = false // Ambiguous start/head writes keep the checking barrier.
	view, err = appendDailyJob(s.cfg, day, view, dailyJobEvent{Kind: "start", Attempt: pending.Attempt, Start: start})
	if err != nil {
		return nil, false, err
	}
	pending.State = "active"
	if saveErr := saveDailyBarrier(s.cfg, &pending, pending); saveErr != nil {
		return nil, false, fmt.Errorf("%w: daily active acknowledgement failed", ErrDailyResearchReview)
	}
	if capture := researchCapture(ctx); capture != nil {
		if err := capture.attachCheckpoint(ctx, day, view.start); err != nil {
			return nil, false, fmt.Errorf("%w: input checkpoint bootstrap failed", ErrDailyResearchReview)
		}
	}
	if err = workCheck(ctx); err != nil {
		attempt = &dailyJobAttempt{cfg: s.cfg, day: day, view: view, release: release, currentRefs: s.dailyModelReferences}
		keep = true
		endErr := attempt.finish(ctx, &CatchUpReport{Phase: "queued"}, err)
		return nil, false, errors.Join(err, endErr)
	}
	keep = true
	return &dailyJobAttempt{cfg: s.cfg, day: day, view: view, release: release, currentRefs: s.dailyModelReferences}, false, nil
}

func (a *dailyJobAttempt) finish(ctx context.Context, report *CatchUpReport, cause error) error {
	defer a.release()
	end := &dailyJobEnd{CalibrationPublished: report.CalibrationPublished, SandboxCandidateID: a.sandboxCandidate, SandboxParametersID: a.sandboxParameters, WorkflowComplete: report.WorkflowComplete, Status: "failed", Issue: "workflow_failed", Phase: report.Phase, Usage: report.Usage, RemainingDays: report.RemainingDays, Published: report.Published, ModelTrained: report.ModelTrained, ForecastRetrained: report.ForecastRetrained, ShapesRefreshed: report.ShapesRefreshed}
	if report.RelabelStageID != "" {
		end.RelabelStageID = report.RelabelStageID
		end.RelabelCompletedDays = report.Days
		end.RelabelTotalDays = report.PlannedDays
		end.RelabelCompletedFiles, end.RelabelTotalFiles = report.RelabelCompletedFiles, report.RelabelTotalFiles
	}
	if workerResearchMode(a.view.start.Start.Mode) {
		end.WorkerMode = a.view.start.Start.Mode
	}
	if cause == nil && end.WorkerMode != "" {
		end.Status, end.Issue = "completed", ""
	}
	if cause == nil && end.WorkerMode == "" {
		source, err := dailySourceContext(ctx, a.cfg, a.day)
		switch {
		case err != nil:
			cause = err
			end.Issue = "evidence_incomplete"
		case source.id() != a.view.start.Start.Source.id():
			cause = ErrDailyResearchReview
			end.Status, end.Issue = "review_required", "source_changed"
		default:
			end.SourceRechecked = true
			end.Status, end.Issue = "completed", ""
		}
	}
	// Small final metadata transaction, like the existing phase acknowledgement.
	// It does not rescan raw history or start work after cancellation.
	if errors.Is(cause, context.Canceled) {
		end.Status, end.Issue = "canceled", "context_canceled"
	} else if errors.Is(cause, ErrWorkBudget) || errors.Is(cause, context.DeadlineExceeded) {
		end.Status, end.Issue = "deferred", "resource_deferred"
	}
	end.After = a.view.start.Start.Before // Replaced by the owner below when observed.
	if refs := a.currentRefs; refs != nil {
		end.After = refs()
	}
	if work := workState(ctx); work != nil {
		end.Usage = work.snapshot()
	}
	if end.Status == "completed" && !end.After.Observed {
		end.Status, end.Issue = "failed", "evidence_incomplete"
		cause = fmt.Errorf("daily final model references busy")
	}
	if capture := researchCapture(ctx); capture != nil {
		receipt := capture.snapshot()
		id, err := saveResearchReceipt(a.cfg, receipt)
		if err != nil {
			return errors.Join(cause, fmt.Errorf("%w: daily input receipt acknowledgement failed", ErrDailyResearchReview))
		}
		end.InputsSHA256, end.InputsComplete, end.InputReads, end.InputEntries = id, receipt.Complete, receipt.Reads, len(receipt.Entries)
		if a.view.start.Start.InputCheckpointVersion == 1 {
			end.InputCheckpointSHA256, err = capture.sealCheckpoint(id)
			if err != nil {
				return errors.Join(cause, fmt.Errorf("%w: input checkpoint closure failed", ErrDailyResearchReview))
			}
		}
		if !receipt.Complete && end.Status == "completed" {
			end.Status, end.Issue = "failed", "evidence_incomplete"
			cause = fmt.Errorf("daily research input capture incomplete")
		}
	}
	if a.view.start.Start.InputCheckpointVersion == 1 && end.InputCheckpointSHA256 == "" {
		return errors.Join(cause, fmt.Errorf("%w: expected input checkpoint capture absent", ErrDailyResearchReview))
	}
	if err := validateDailyEnd(end); err != nil {
		return errors.Join(cause, err)
	}
	terminal, err := appendDailyJob(a.cfg, a.day, a.view, dailyJobEvent{Kind: "terminal", Attempt: a.view.last.Attempt, End: end})
	if err != nil {
		return errors.Join(cause, fmt.Errorf("%w: daily outcome acknowledgement failed", ErrDailyResearchReview))
	}
	barrier := dailyJobBarrier{Mode: a.view.start.Start.Mode, State: "terminal", Day: a.view.head.Day, Attempt: a.view.last.Attempt, Event: terminal.head.Last, Outcome: end.Status}
	if end.Status == "review_required" {
		barrier.State, barrier.Issue = "review", end.Issue
	}
	if err := saveDailyBarrier(a.cfg, &barrier, barrier); err != nil {
		return errors.Join(cause, fmt.Errorf("%w: global daily outcome acknowledgement failed", ErrDailyResearchReview))
	}
	return cause
}
