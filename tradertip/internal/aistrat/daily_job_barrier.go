package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/durablefile"
)

type dailyJobBarrier struct {
	ReviewSequence int    `json:"review_sequence,omitempty"`
	ReviewID       string `json:"review_id,omitempty"`
	Mode           string `json:"mode,omitempty"`
	Version        int    `json:"version"`
	Storage        string `json:"storage"`
	State          string `json:"state"`
	Day            string `json:"day,omitempty"`
	Attempt        string `json:"attempt,omitempty"`
	Event          string `json:"event,omitempty"`
	Outcome        string `json:"outcome,omitempty"`
	Issue          string `json:"issue,omitempty"`
}

func dailyBarrierRoot(cfg Config) string { return filepath.Join(cfg.BaseDir(), "research-jobs") }
func readDailyBarrier(ctx context.Context, cfg Config) (*dailyJobBarrier, error) {
	root := dailyBarrierRoot(cfg)
	if err := dailySafeDirectory(root); err != nil {
		return nil, err
	}
	marker, me := trainingReadContext(ctx, filepath.Join(root, "activated.json"), 256)
	raw, he := trainingReadContext(ctx, filepath.Join(root, "current.json"), 2048)
	if os.IsNotExist(me) && os.IsNotExist(he) {
		entries, err := os.ReadDir(root)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Name() != "writer.lock" {
				return nil, fmt.Errorf("daily global barrier absent with existing evidence")
			}
		}
		return nil, nil
	}
	if me != nil || he != nil || string(marker) != `{"version":1}` {
		return nil, fmt.Errorf("daily global barrier unavailable")
	}
	var v dailyJobBarrier
	if trainingJSON(raw, &v) != nil || v.Version != 1 || v.Storage != rawStorageID(cfg) {
		return nil, fmt.Errorf("invalid/foreign daily global barrier")
	}
	if v.ReviewSequence < 0 || v.ReviewSequence > dailyJobMaxEvents || (v.ReviewSequence == 0) != (v.ReviewID == "") || v.ReviewID != "" && !trainingDigest(v.ReviewID) {
		return nil, fmt.Errorf("invalid research review reference")
	}
	switch v.State {
	case "idle":
		if v.Mode != "" || v.Day != "" || v.Attempt != "" || v.Event != "" || v.Outcome != "" || v.Issue != "" || v.ReviewSequence != 0 {
			return nil, fmt.Errorf("invalid idle daily barrier")
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Name() != "activated.json" && entry.Name() != "current.json" && entry.Name() != "writer.lock" {
				return nil, fmt.Errorf("idle daily barrier has unexplained historical evidence")
			}
		}
		return &v, nil
	case "checking", "active", "terminal", "review", "reviewed":
	default:
		return nil, fmt.Errorf("invalid daily barrier state")
	}
	day, err := time.ParseInLocation("2006-01-02", v.Day, mskZone)
	id, ie := uuid.Parse(v.Attempt)
	if err != nil || day.Format("2006-01-02") != v.Day || ie != nil || id.String() != v.Attempt {
		return nil, fmt.Errorf("invalid daily barrier identity")
	}
	if v.Mode != "" && !dailyResearchMode(v.Mode) && !workerResearchMode(v.Mode) {
		return nil, fmt.Errorf("unknown research barrier mode")
	}
	if v.Event != "" && !trainingDigest(v.Event) {
		return nil, fmt.Errorf("invalid daily barrier event")
	}
	if v.State == "terminal" && (!trainingDigest(v.Event) || v.Outcome != "completed" && v.Outcome != "failed" && v.Outcome != "canceled" && v.Outcome != "deferred") {
		return nil, fmt.Errorf("invalid daily barrier outcome")
	}
	if v.State == "review" && v.Issue == "" {
		return nil, fmt.Errorf("daily review reason absent")
	}
	if v.State == "reviewed" && (v.ReviewSequence == 0 || !trainingDigest(v.Event) || v.Outcome != "abandoned_without_success" || v.Issue != "") {
		return nil, fmt.Errorf("invalid reviewed research barrier")
	}
	return &v, nil
}
func saveDailyBarrier(cfg Config, prior *dailyJobBarrier, next dailyJobBarrier) error {
	root := dailyBarrierRoot(cfg)
	if err := inheritResearchReview(cfg, &next, prior != nil); err != nil {
		return err
	}
	if prior == nil {
		if err := durablefile.Write(filepath.Join(root, "activated.json"), []byte(`{"version":1}`), 0600); err != nil {
			return err
		}
	}
	next.Version, next.Storage = 1, rawStorageID(cfg)
	raw, err := json.Marshal(next)
	if err != nil || len(raw) > 2048 {
		return fmt.Errorf("daily barrier outside metadata budget")
	}
	return durablefile.Write(filepath.Join(root, "current.json"), raw, 0600)
}

func checkDailyBarrier(ctx context.Context, cfg Config, v *dailyJobBarrier) (cause error) {
	defer func() {
		if cause != nil {
			if actual := workCheck(ctx); actual != nil {
				cause = actual
			}
		}
	}()
	if err := workCheck(ctx); err != nil {
		return err
	}
	if _, _, err := readResearchReviewLog(ctx, cfg, v, false); err != nil {
		if cause := workCheck(ctx); cause != nil {
			return cause
		}
		return fmt.Errorf("%w: research review history unavailable", ErrDailyResearchReview)
	}
	if v == nil || v.State == "idle" {
		return nil
	}
	if v.State == "review" {
		return ErrDailyResearchReview
	}
	if v.State == "reviewed" {
		day, _ := time.ParseInLocation("2006-01-02", v.Day, mskZone)
		view, err := readDailyJob(ctx, cfg, day, true)
		if err != nil || view == nil || view.head.Last != v.Event || view.start.Attempt != v.Attempt {
			return fmt.Errorf("%w: reviewed day differs from the recorded boundary", ErrDailyResearchReview)
		}
		d, err := committedResearchReview(ctx, cfg, v.Day, v.Attempt, v.Event, v.ReviewID, view.head.Count)
		if err != nil {
			return fmt.Errorf("%w: explicit research decision unavailable", ErrDailyResearchReview)
		}
		prefix, head, id, err := readResearchCheckpointContext(ctx, cfg, day, v.Attempt, d.Proposal.StartID)
		if err == nil {
			err = verifyResearchCheckpointInputsContext(ctx, cfg, prefix, head.Receipt)
		}
		if err != nil || id != d.Proposal.CheckpointID {
			return fmt.Errorf("%w: reviewed input evidence changed", ErrDailyResearchReview)
		}
		return nil
	}
	if v.State == "active" || v.State == "checking" {
		next := *v
		next.State, next.Issue = "review", "unfinished_attempt"
		if err := saveDailyBarrier(cfg, v, next); err != nil {
			return fmt.Errorf("%w: unresolved daily barrier", ErrDailyResearchReview)
		}
		day, _ := time.ParseInLocation("2006-01-02", v.Day, mskZone)
		if view, err := readDailyJob(ctx, cfg, day, true); err == nil && view != nil && view.last != nil && view.last.Kind != "review" {
			_, _ = appendDailyJob(cfg, day, view, dailyJobEvent{Kind: "review", Attempt: view.last.Attempt, Issue: "unfinished_attempt"})
		}
		return ErrDailyResearchReview
	}
	// The global terminal cannot bypass a missing, rolled-back or altered day.
	day, _ := time.ParseInLocation("2006-01-02", v.Day, mskZone)
	view, err := readDailyJob(ctx, cfg, day, true)
	if err != nil {
		if deferred := workCheck(ctx); deferred != nil {
			return deferred
		}
		return fmt.Errorf("%w: prior daily evidence unavailable", ErrDailyResearchReview)
	}
	if view == nil || view.last == nil || view.head.Last != v.Event || view.last.Kind != "terminal" || view.last.Attempt != v.Attempt || view.last.End.Status != v.Outcome || v.Mode != "" && v.Mode != view.start.Start.Mode {
		return fmt.Errorf("%w: daily global/day mismatch", ErrDailyResearchReview)
	}
	verifiedReceipt := ""
	if view.start.Start.InputCheckpointVersion == 1 {
		prefix, head, id, err := readResearchCheckpointContext(ctx, cfg, day, view.last.Attempt, dailyEventID(view.start))
		if err == nil {
			err = verifyResearchCheckpointInputsContext(ctx, cfg, prefix, head.Receipt)
		}
		if err != nil || id != view.last.End.InputCheckpointSHA256 || head.Receipt != view.last.End.InputsSHA256 {
			if deferred := workCheck(ctx); deferred != nil {
				return deferred
			}
			hold := *v
			hold.State, hold.Issue = "review", "input_evidence_unavailable"
			_ = saveDailyBarrier(cfg, v, hold)
			return fmt.Errorf("%w: prior input checkpoint unavailable", ErrDailyResearchReview)
		}
		if prefix.Complete {
			verifiedReceipt = head.Receipt
		}
	}
	if id := view.last.End.InputsSHA256; id != "" && view.last.End.InputsComplete && id != verifiedReceipt {
		if err := verifyResearchReceipt(ctx, cfg, id); err != nil {
			if deferred := workCheck(ctx); deferred != nil {
				return deferred
			}
			hold := *v
			hold.State, hold.Issue = "review", "input_evidence_unavailable"
			_ = saveDailyBarrier(cfg, v, hold)
			return fmt.Errorf("%w: prior research inputs unavailable", ErrDailyResearchReview)
		}
	}
	return nil
}
