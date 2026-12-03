package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
)

func validRelabelHead(h relabelStageHead) bool {
	switch h.Version {
	case 1, 2:
		if h.LegacyCount != 0 || h.Sequence > relabelLegacyIndexLimit {
			return false
		}
	case 3:
		if h.LegacyCount < 0 || h.LegacyCount > relabelLegacyIndexLimit || h.Sequence <= h.LegacyCount || h.Sequence-h.LegacyCount > relabelIndexPageSize*researchReceiptMaxEntries {
			return false
		}
	default:
		return false
	}
	day, err := time.ParseInLocation("2006-01-02", h.Origin.Day, mskZone)
	return trainingDigest(h.Storage) && h.Sequence > 0 && trainingDigest(h.Stage) && h.ReadSequence > 0 && h.ReadSequence <= researchCheckpointMaxEvents && trainingDigest(h.ReadSHA256) && err == nil && day.Format("2006-01-02") == h.Origin.Day && dailyAttemptIdentity(h.Origin.Attempt) && trainingDigest(h.Origin.Start) && h.Origin.Sequence > 0 && h.Origin.Sequence <= dailyJobMaxEvents
}

func validRelabelIntent(h relabelStageHead, s *fullRelabelStage) bool {
	if h.Version != 2 && h.Version != 3 || s.IntentVersion != 1 {
		return false
	}
	if s.PreviousHead == nil {
		return h.Sequence == 1 && h.LegacyCount == 0
	}
	previous := *s.PreviousHead
	if !validRelabelHead(previous) || previous.Storage != h.Storage || previous.Sequence+1 != h.Sequence {
		return false
	}
	if h.Version == 2 {
		return previous.Version < 3
	}
	if previous.Version < 3 {
		return h.LegacyCount == previous.Sequence
	}
	return h.LegacyCount == previous.LegacyCount
}

// A failed call may have written the private cursor before its error was
// returned. Its exact input checkpoint binds both that cursor and its prior
// pointer. This proves private staging progress, never a successful model fit
// or a trading release. A completed/published outcome cannot use this exception.
func relabelUnacknowledgedIntent(h relabelStageHead, s *fullRelabelStage, end *dailyJobEnd) bool {
	if !validRelabelIntent(h, s) || end == nil || end.Published || end.ModelTrained || end.Status == "completed" || !end.InputsComplete {
		return false
	}
	prior := ""
	if s.PreviousHead != nil {
		prior = s.PreviousHead.Stage
	}
	return end.RelabelStageID == prior
}

func relabelStageTerminalContext(ctx context.Context, cfg Config, h relabelStageHead) (*dailyJobEnd, error) {
	day, err := time.ParseInLocation("2006-01-02", h.Origin.Day, mskZone)
	if err != nil {
		return nil, err
	}
	view, err := readDailyJob(ctx, cfg, day, true)
	if err != nil || view == nil {
		return nil, fmt.Errorf("relabel journal unavailable: %w", err)
	}
	if h.Origin.Sequence >= view.head.Count {
		return nil, nil
	}
	raw, err := trainingReadContext(ctx, dailyJobIndex(dailyJobRoot(cfg, day), h.Origin.Sequence+1), 128)
	if err != nil {
		return nil, err
	}
	next, err := readDailyJobObject(ctx, dailyJobRoot(cfg, day), string(bytes.TrimSpace(raw)))
	if err != nil || next.Attempt != h.Origin.Attempt {
		return nil, fmt.Errorf("relabel terminal identity changed")
	}
	if next.Kind != "terminal" {
		return nil, nil // Crash review has no invented successful outcome.
	}
	return next.End, nil
}

func relabelStageWasPublishedContext(ctx context.Context, cfg Config, h *relabelStageHead, s *fullRelabelStage) (bool, error) {
	if h == nil || !s.Ready || s.Done != len(s.Days) {
		return false, nil
	}
	end, err := relabelStageTerminalContext(ctx, cfg, *h)
	return err == nil && end != nil && end.Published && end.InputsComplete && end.RelabelStageID == h.Stage && end.RelabelCompletedDays == len(s.Days), err
}

// Resolve only an explicitly recorded, checkpoint-bound write-ahead intent.
// The exclusive worker lease and global crash-review barrier are acquired by
// runWorkerResearch before this is called. This touches private indexes only.
func resolveRelabelIntentContext(ctx context.Context, cfg Config) error {
	root := relabelStageRoot(cfg)
	raw, err := trainingReadContext(ctx, filepath.Join(root, "pending.json"), 4096)
	if os.IsNotExist(err) {
		current, readErr := trainingReadContext(ctx, filepath.Join(root, "current.json"), 4096)
		var h relabelStageHead
		if readErr == nil && trainingJSON(current, &h) == nil && (h.Version == 2 || h.Version == 3) {
			return fmt.Errorf("relabel transaction intent missing")
		}
		return nil // Existing v1 stores keep their original strict reader.
	}
	if err != nil {
		return err
	}
	var next relabelStageHead
	if trainingJSON(raw, &next) != nil || !validRelabelHead(next) || next.Version == 1 || next.Storage != rawStorageID(cfg) {
		return fmt.Errorf("invalid relabel transaction intent")
	}
	stage, err := loadRelabelStageContext(ctx, cfg, next.Stage)
	if err != nil {
		return fmt.Errorf("invalid relabel transaction stage: %w", err)
	}
	if !validRelabelIntent(next, stage) {
		return fmt.Errorf("invalid relabel transaction stage")
	}
	if err := verifyRelabelStageAnchor(ctx, cfg, next, stage); err != nil {
		return err
	}
	current, ce := trainingReadContext(ctx, filepath.Join(root, "current.json"), 4096)
	marker, me := trainingReadContext(ctx, filepath.Join(root, "activated.json"), 256)
	index := relabelIndexPath(root, next)
	indexed, ie := trainingReadContext(ctx, index, 4096)
	if ce == nil && me == nil && ie == nil && bytes.Equal(raw, current) && bytes.Equal(raw, indexed) && string(marker) == `{"version":1}` {
		return nil
	}
	end, err := relabelStageTerminalContext(ctx, cfg, next)
	if err != nil {
		return err
	}
	// An already acknowledged pointer cannot disappear as an interrupted write.
	if end != nil && (!relabelUnacknowledgedIntent(next, stage, end) || end.RelabelStageID == next.Stage) {
		return fmt.Errorf("acknowledged relabel indexes missing or changed")
	}
	if stage.PreviousHead == nil {
		if !os.IsNotExist(ce) || me != nil && !os.IsNotExist(me) || me == nil && string(marker) != `{"version":1}` {
			return fmt.Errorf("initial relabel transaction conflicts with current state")
		}
	} else {
		prior, err := json.Marshal(stage.PreviousHead)
		if err != nil || ce != nil || me != nil || !bytes.Equal(prior, current) || string(marker) != `{"version":1}` {
			return fmt.Errorf("relabel transaction previous pointer changed")
		}
		if err := verifyRelabelIndexCopy(ctx, root, *stage.PreviousHead, prior); err != nil {
			return fmt.Errorf("relabel transaction previous index changed: %w", err)
		}
	}
	if ie != nil && !os.IsNotExist(ie) || ie == nil && !bytes.Equal(indexed, raw) {
		return fmt.Errorf("relabel pending index changed")
	}
	if err := verifyRelabelIndexLayout(ctx, root, next, os.IsNotExist(ie)); err != nil {
		return err
	}
	if researchCapture(ctx) == nil {
		return fmt.Errorf("relabel transaction recovery requires owned research worker")
	}
	if _, _, err := relabelCurrentOrigin(ctx, cfg); err != nil {
		return err
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	if err := durablefile.Write(filepath.Join(root, "activated.json"), []byte(`{"version":1}`), 0600); err != nil {
		return err
	}
	if os.IsNotExist(ie) {
		if err := trainingMkdir(filepath.Dir(index)); err != nil {
			return err
		}
		if err := durablefile.Write(index, raw, 0600); err != nil {
			return err
		}
	}
	return durablefile.Write(filepath.Join(root, "current.json"), raw, 0600)
}
