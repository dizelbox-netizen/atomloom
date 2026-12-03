package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"tradertip/internal/durablefile"
)

type relabelRetirementFile struct {
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

type relabelRetirementEvidence struct {
	Schema        string                           `json:"schema"`
	Storage       string                           `json:"storage"`
	Configuration string                           `json:"configuration"`
	CurrentBinary string                           `json:"current_binary"`
	Models        researchReviewModels             `json:"saved_models"`
	Files         map[string]relabelRetirementFile `json:"files"`
	ProducerIDs   []string                         `json:"producer_ids"`
}

type relabelRetirementIntent struct {
	Schema     string                    `json:"schema"`
	Action     string                    `json:"action"`
	ProposalID string                    `json:"proposal_id"`
	Reason     string                    `json:"reason"`
	Evidence   relabelRetirementEvidence `json:"evidence"`
}

// Retirement never certifies a legacy cursor or reuses its unpublished rows.
// It preserves the complete private directory so a new versioned experiment
// can rebuild from raw without claiming that the interrupted attempt succeeded.
type RelabelRetirementReport struct {
	Schema                  string                    `json:"schema"`
	ReadOnly                bool                      `json:"read_only"`
	State                   string                    `json:"state"`
	ID                      string                    `json:"proposal_id,omitempty"`
	Evidence                relabelRetirementEvidence `json:"evidence"`
	Eligible                bool                      `json:"eligible"`
	Archive                 string                    `json:"archive,omitempty"`
	Archived                bool                      `json:"archived"`
	Durable                 bool                      `json:"durable"`
	Committed               bool                      `json:"committed"`
	OriginalSuccessInferred bool                      `json:"original_success_inferred"`
	OldProgressResumed      bool                      `json:"old_progress_resumed"`
	WorkerLivenessAttested  bool                      `json:"worker_liveness_attested"`
	OwnerAuthenticated      bool                      `json:"owner_authenticated"`
	ExecutionAuthorized     bool                      `json:"execution_authorized"`
	LiveApproved            bool                      `json:"live_approved"`
}

func (s *AIStrategy) InspectRelabelRetirementContext(parent context.Context) (RelabelRetirementReport, error) {
	if s == nil {
		return RelabelRetirementReport{}, fmt.Errorf("research strategy required")
	}
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return RelabelRetirementReport{}, err
	}
	defer cancel()
	return inspectRelabelRetirement(withResearchCapture(ctx, nil), s.cfg, relabelStageRoot(s.cfg), true)
}

func inspectRelabelRetirement(ctx context.Context, cfg Config, root string, barrierCheck bool) (out RelabelRetirementReport, cause error) {
	defer func() {
		if cause != nil {
			if err := workCheck(ctx); err != nil {
				cause = errors.Join(cause, err)
			}
		}
	}()
	out.Schema, out.State, out.ReadOnly = "legacy-relabel-retirement-v1", "not_required", barrierCheck
	if err := dailySafeDirectory(root); err != nil {
		return out, err
	}
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return out, nil
	} else if err != nil {
		return out, err
	}
	if _, err := os.Lstat(filepath.Join(root, "pending.json")); err == nil || !os.IsNotExist(err) {
		return out, fmt.Errorf("modern relabel intent is not eligible for legacy retirement")
	}
	files := map[string]relabelRetirementFile{}
	contents := map[string][]byte{}
	err := researchWalkDirContext(ctx, root, func(path string, e fs.DirEntry, cause error) error {
		if cause != nil {
			return cause
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if e.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("legacy staging contains a link")
		}
		if rel == "." || rel == "versions" {
			if !e.IsDir() {
				return fmt.Errorf("invalid legacy staging directory")
			}
			return workSpend(ctx, path, 0, 1)
		}
		if e.IsDir() || !e.Type().IsRegular() {
			return fmt.Errorf("unexpected legacy staging entry")
		}
		allowed := rel == "activated.json" || rel == "current.json"
		if filepath.Dir(rel) == "versions" {
			var n int
			_, parseErr := fmt.Sscanf(filepath.Base(rel), "%d.json", &n)
			allowed = parseErr == nil && n > 0 && n <= 100000 && filepath.Base(rel) == fmt.Sprintf("%06d.json", n)
		}
		if !allowed {
			return fmt.Errorf("unexpected legacy staging filename")
		}
		raw, err := trainingReadContext(ctx, path, 4096)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		files[name] = relabelRetirementFile{trainingHash(raw), len(raw)}
		contents[name] = raw
		return workSpend(ctx, "", 0, 1)
	})
	if err != nil {
		return out, err
	}
	if string(contents["activated.json"]) != `{"version":1}` {
		return out, fmt.Errorf("legacy staging marker is missing or changed")
	}
	count := len(files) - 1
	if _, ok := files["current.json"]; ok {
		count--
	}
	if count < 1 {
		return out, fmt.Errorf("no indexed legacy progress to preserve")
	}
	producers := []string{}
	seen := map[string]bool{}
	for n := 1; n <= count; n++ {
		name := fmt.Sprintf("versions/%06d.json", n)
		raw, ok := contents[name]
		if !ok {
			return out, fmt.Errorf("legacy staging index has a gap")
		}
		var h relabelStageHead
		if trainingJSON(raw, &h) != nil || !validRelabelHead(h) || h.Version != 1 || h.Sequence != n || h.Storage != rawStorageID(cfg) {
			return out, fmt.Errorf("legacy staging index is not a verified v1 header")
		}
		data, err := trainingBlobContext(ctx, cfg, h.Stage)
		if err != nil {
			return out, err
		}
		var stage fullRelabelStage
		if trainingJSON(data, &stage) != nil || !validRelabelStage(cfg, &stage) || stage.IntentVersion != 0 || stage.PreviousHead != nil || stage.Origin != h.Origin {
			return out, fmt.Errorf("unverified legacy staging content")
		}
		day, err := time.ParseInLocation("2006-01-02", h.Origin.Day, mskZone)
		if err != nil {
			return out, err
		}
		start, err := readDailyJobObject(ctx, dailyJobRoot(cfg, day), h.Origin.Start)
		if err != nil || start.Start == nil || start.Start.Mode != "full_relabel" || start.Attempt != h.Origin.Attempt || start.Sequence != h.Origin.Sequence || start.Start.ConfigSHA256 != stage.Config || start.Start.NamedBinarySHA256 != stage.Binary {
			return out, fmt.Errorf("legacy producer origin unavailable")
		}
		view, err := readDailyJob(ctx, cfg, day, true)
		if err != nil || view == nil || h.Origin.Sequence > view.head.Count {
			return out, fmt.Errorf("legacy producer journal unavailable: %w", err)
		}
		indexed, err := trainingReadContext(ctx, dailyJobIndex(dailyJobRoot(cfg, day), h.Origin.Sequence), 128)
		if err != nil || string(indexed) != h.Origin.Start+"\n" {
			return out, fmt.Errorf("legacy producer start is not indexed")
		}
		prefix, head, _, err := readResearchCheckpointContext(ctx, cfg, day, h.Origin.Attempt, h.Origin.Start)
		if err != nil || head.Count < h.ReadSequence {
			return out, fmt.Errorf("legacy acknowledged prefix unavailable: %w", err)
		}
		if err := verifyResearchCopiesContext(ctx, cfg, prefix); err != nil {
			return out, err
		}
		nodeBytes, err := trainingReadContext(ctx, researchCheckpointNodePath(researchCheckpointRoot(cfg, day, h.Origin.Attempt), h.ReadSequence), researchCheckpointNodeBytes)
		var node researchCheckpointNode
		rel, _ := filepath.Rel(cfg.BaseDir(), trainingObject(cfg, h.Stage))
		if err != nil || trainingHash(nodeBytes) != h.ReadSHA256 || trainingJSON(nodeBytes, &node) != nil || node.Start != h.Origin.Start || node.Sequence != h.ReadSequence || node.Kind != "file" || node.Path != filepath.ToSlash(rel) || node.Read.State != "read" || node.Read.SHA256 != h.Stage {
			return out, fmt.Errorf("legacy stage read was not acknowledged")
		}
		if !seen[stage.Binary] {
			producers = append(producers, stage.Binary)
			seen[stage.Binary] = true
		}
	}
	if raw, ok := contents["current.json"]; ok {
		var h relabelStageHead
		if trainingJSON(raw, &h) != nil || h.Version != 1 || h.Sequence != count && h.Sequence != count-1 || !bytes.Equal(raw, contents[fmt.Sprintf("versions/%06d.json", h.Sequence)]) {
			return out, fmt.Errorf("legacy current pointer is not an indexed write-order prefix")
		}
	} else if count != 1 {
		return out, fmt.Errorf("legacy missing initial pointer with unexplained index history")
	}
	configuration, err := parameterConfigJSON(cfg)
	if err != nil {
		return out, err
	}
	binary, err := dailyBinaryIdentity(ctx)
	if err != nil {
		return out, err
	}
	training, err := readTrainingSnapshotContext(ctx, cfg)
	if err != nil {
		return out, err
	}
	forecast, err := readForecastSnapshotContext(ctx, cfg)
	if err != nil {
		return out, err
	}
	out.Evidence = relabelRetirementEvidence{Schema: "legacy-relabel-retirement-evidence-v1", Storage: rawStorageID(cfg), Configuration: trainingHash(configuration), CurrentBinary: binary, Models: researchReviewModels{Training: training.id, Model: training.Model, Forecast: forecast.id}, Files: files, ProducerIDs: producers}
	encoded, _ := json.Marshal(out.Evidence)
	out.ID = trainingHash(encoded)
	out.Eligible, out.State = true, "ready_for_explicit_retirement"
	if barrierCheck {
		barrier, err := readDailyBarrier(ctx, cfg)
		if err != nil {
			return out, err
		}
		if barrier == nil || barrier.State == "active" || barrier.State == "checking" || barrier.State == "review" {
			out.Eligible, out.State = false, "research_review_required"
		}
	}
	return out, nil
}

func (s *AIStrategy) InspectRetiredRelabelContext(parent context.Context, id string) (RelabelRetirementReport, error) {
	if s == nil || !trainingDigest(id) {
		return RelabelRetirementReport{}, fmt.Errorf("exact archived proposal SHA256 required")
	}
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return RelabelRetirementReport{}, err
	}
	defer cancel()
	return readRetiredRelabelContext(withResearchCapture(ctx, nil), s.cfg, id)
}

// Verify the preserved evidence even after a different version/model has been
// installed. This is forensic evidence of an archive, never permission to reuse
// old progress or proof that the original research completed successfully.
func readRetiredRelabelContext(ctx context.Context, cfg Config, id string) (out RelabelRetirementReport, cause error) {
	defer func() {
		if cause != nil {
			if err := workCheck(ctx); err != nil {
				cause = errors.Join(cause, err)
			}
		}
	}()
	root := legacyRetirementPath(cfg, id)
	raw, err := trainingReadContext(ctx, filepath.Join(filepath.Dir(root), "intent.json"), trainingMaxBytes)
	if err != nil {
		return out, err
	}
	var intent relabelRetirementIntent
	if trainingJSON(raw, &intent) != nil || intent.Schema != "legacy-relabel-retirement-intent-v1" || intent.Action != "archive_without_success" || intent.ProposalID != id || !validResearchReviewReason(intent.Reason) || intent.Evidence.Storage != rawStorageID(cfg) {
		return out, fmt.Errorf("invalid archived retirement intent")
	}
	encoded, err := json.Marshal(intent.Evidence)
	if err != nil || trainingHash(encoded) != id {
		return out, fmt.Errorf("archived retirement identity changed")
	}
	entries, err := researchReadDirContext(ctx, filepath.Dir(root))
	if err != nil {
		return out, err
	}
	if len(entries) != 2 || entries[0].Name() != "intent.json" || !entries[0].Type().IsRegular() || entries[1].Name() != "stage" || !entries[1].IsDir() {
		return out, fmt.Errorf("unexpected retirement archive entries")
	}
	out, err = inspectRelabelRetirement(ctx, cfg, root, false)
	if err != nil {
		return out, err
	}
	if !out.Eligible || !reflect.DeepEqual(out.Evidence.Files, intent.Evidence.Files) || !reflect.DeepEqual(out.Evidence.ProducerIDs, intent.Evidence.ProducerIDs) {
		return out, fmt.Errorf("retired legacy stage changed")
	}
	out.Evidence, out.ID, out.ReadOnly = intent.Evidence, id, true
	out.Archive = filepath.ToSlash(filepath.Join("models", "relabel-retired", id, "stage"))
	out.Archived, out.Eligible, out.State = true, false, "archived_without_success"
	return out, nil
}

func (s *AIStrategy) RetireRelabelStageContext(parent context.Context, expected, reason string) (out RelabelRetirementReport, cause error) {
	if s == nil || !trainingDigest(expected) || !validResearchReviewReason(reason) {
		return out, fmt.Errorf("exact proposal SHA256 and bounded explicit reason required")
	}
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return out, err
	}
	defer cancel()
	_, cause = s.runWorkerResearch(ctx, work, "relabel_retire", func(ctx context.Context, report *CatchUpReport) error {
		var err error
		out, err = inspectRelabelRetirement(ctx, s.cfg, relabelStageRoot(s.cfg), false)
		if err != nil {
			return err
		}
		if out.State == "not_required" {
			// A crash after the atomic move must pass the ordinary global review
			// first. A retry verifies the archive; it does not move another stage.
			out, err = readRetiredRelabelContext(ctx, s.cfg, expected)
			if err != nil {
				return err
			}
			raw, err := trainingReadContext(ctx, filepath.Join(filepath.Dir(legacyRetirementPath(s.cfg, expected)), "intent.json"), trainingMaxBytes)
			if err != nil {
				return err
			}
			var prior relabelRetirementIntent
			if trainingJSON(raw, &prior) != nil || prior.Reason != reason {
				return fmt.Errorf("archived retirement requires its original explicit reason")
			}
			out.ReadOnly = false
			report.WorkflowComplete = true
			report.Phase = "legacy_archive_verified"
			return nil
		}
		if !out.Eligible || out.ID != expected {
			return fmt.Errorf("legacy retirement proposal is stale or ineligible")
		}
		out.Archive = filepath.ToSlash(filepath.Join("models", "relabel-retired", expected, "stage"))
		destination := filepath.Join(s.cfg.BaseDir(), filepath.FromSlash(out.Archive))
		if _, err := os.Lstat(destination); !os.IsNotExist(err) {
			return fmt.Errorf("legacy retirement archive already exists or is unavailable")
		}
		intent := relabelRetirementIntent{"legacy-relabel-retirement-intent-v1", "archive_without_success", expected, reason, out.Evidence}
		raw, err := json.Marshal(intent)
		if err != nil {
			return err
		}
		if _, err := offlineInputContext(ctx, s.cfg, raw); err != nil {
			return err
		}
		intentPath := filepath.Join(filepath.Dir(destination), "intent.json")
		if err := dailySafeDirectory(filepath.Dir(intentPath)); err != nil {
			return err
		}
		prior, err := trainingReadContext(ctx, intentPath, trainingMaxBytes)
		if err == nil && !bytes.Equal(prior, raw) || err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("pending retirement requires its exact proposal and original reason")
		}
		if os.IsNotExist(err) {
			if err := workCheck(ctx); err != nil {
				return err
			}
			if err := durablefile.Write(intentPath, raw, 0600); err != nil {
				return err
			}
		}
		owned, err := trainingReadContext(ctx, intentPath, trainingMaxBytes)
		if err != nil || !bytes.Equal(owned, raw) {
			return fmt.Errorf("legacy retirement intent was not captured")
		}
		s.log("[aistrat] legacy relabel retirement intent retained")
		confirmed, err := inspectRelabelRetirement(ctx, s.cfg, relabelStageRoot(s.cfg), false)
		if err != nil || confirmed.ID != expected {
			return fmt.Errorf("legacy retirement evidence changed before move: %w", err)
		}
		if err := workCheck(ctx); err != nil {
			return err
		}
		if err := os.Rename(relabelStageRoot(s.cfg), destination); err != nil {
			return err
		}
		out.Committed, out.Archived, out.Eligible, out.State = true, true, false, "archived_without_success"
		// Complete only the small metadata durability step after a committed move.
		for _, dir := range []string{filepath.Dir(relabelStageRoot(s.cfg)), filepath.Dir(destination)} {
			f, err := os.Open(dir)
			if err != nil {
				return err
			}
			syncErr := f.Sync()
			closeErr := f.Close()
			if syncErr != nil {
				return syncErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
		out.Durable = true
		report.Phase = "legacy_stage_archived"
		s.log("[aistrat] legacy relabel retirement archive committed")
		observed, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if _, err := offlineInputContext(ctx, s.cfg, observed); err != nil {
			return err
		}
		report.WorkflowComplete = true
		return nil
	})
	return out, cause
}

// The archive is deterministic and never restored, overwritten or deleted by
// research workers. Old progress stays available for separate forensic review.
func legacyRetirementPath(cfg Config, id string) string {
	return filepath.Join(cfg.BaseDir(), "models", "relabel-retired", id, "stage")
}
