package aistrat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
)

// ArchiveUnacknowledgedResearchEvent preserves the exact event written before
// the interrupted head update. The acknowledged prefix and its head stay
// intact, and the separate explicit review is still required.
func (s *AIStrategy) ArchiveUnacknowledgedResearchEvent(parent context.Context, expected string) (string, error) {
	if s == nil || !trainingDigest(expected) {
		return "", fmt.Errorf("exact unacknowledged event SHA256 required")
	}
	ctx, cancel, _, err := s.workerContext(parent)
	if err != nil {
		return "", err
	}
	defer cancel()
	ctx = withResearchCapture(ctx, nil)
	cfg := s.cfg
	if err := dailySafeDirectory(dailyBarrierRoot(cfg)); err != nil {
		return "", err
	}
	unlock, err := lockTrainingStore(dailyBarrierRoot(cfg))
	if err != nil {
		return "", err
	}
	defer unlock()

	barrier, err := readDailyBarrier(ctx, cfg)
	if err != nil || barrier == nil || barrier.State != "review" {
		return "", errors.Join(err, fmt.Errorf("interrupted research attempt under review required"))
	}
	day, err := time.ParseInLocation(time.DateOnly, barrier.Day, mskZone)
	if err != nil {
		return "", err
	}
	view, err := readDailyJob(ctx, cfg, day, true)
	if err != nil || view == nil || view.start == nil || view.start.Attempt != barrier.Attempt ||
		view.start.Start.InputCheckpointVersion != 1 || view.last.Kind == "terminal" {
		return "", errors.Join(err, fmt.Errorf("unfinished checkpoint history unavailable"))
	}

	startID := dailyEventID(view.start)
	prefix, head, headID, err := readResearchCheckpointPrefix(ctx, cfg, day, barrier.Attempt, startID, true)
	if err != nil {
		return "", err
	}
	root := researchCheckpointRoot(cfg, day, barrier.Attempt)
	source := researchCheckpointNodePath(root, head.Count+1)
	raw, err := trainingReadContext(ctx, source, researchCheckpointNodeBytes)
	var event researchCheckpointNode
	if err != nil || trainingHash(raw) != expected || trainingJSON(raw, &event) != nil ||
		event.Version != 1 || event.Start != startID || event.Sequence != head.Count+1 ||
		event.Parent != head.Last || event.Read.Reads != 1 || !validResearchVersion(event.Read) {
		return "", errors.Join(err, fmt.Errorf("unacknowledged event does not match the checkpoint"))
	}
	index := make(map[string]int, len(prefix.Entries))
	for i, entry := range prefix.Entries {
		index[entry.Kind+":"+entry.Path] = i
	}
	if err := mergeCheckpointRead(cfg, &prefix, index, event); err != nil {
		return "", err
	}
	if err := verifyResearchCopiesContext(ctx, cfg, prefix); err != nil {
		return "", err
	}

	archive := filepath.Join(root, "unacknowledged-"+expected+".json")
	if err := os.Link(source, archive); err != nil && !os.IsExist(err) {
		return "", fmt.Errorf("archive unacknowledged event: %w", err)
	}
	saved, err := trainingReadContext(ctx, archive, researchCheckpointNodeBytes)
	if err != nil || trainingHash(saved) != expected {
		return "", errors.Join(err, fmt.Errorf("archived event identity differs"))
	}
	if err := durablefile.SyncDir(root); err != nil {
		return "", err
	}
	_, currentID, err := researchCheckpointHeadContext(ctx, cfg, day, barrier.Attempt, startID)
	if err != nil || currentID != headID {
		return "", errors.Join(err, fmt.Errorf("research checkpoint changed during recovery"))
	}
	current, err := readDailyBarrier(ctx, cfg)
	if err != nil || current == nil || *current != *barrier {
		return "", errors.Join(err, fmt.Errorf("research barrier changed during recovery"))
	}
	raw, err = trainingReadContext(ctx, source, researchCheckpointNodeBytes)
	if err != nil || trainingHash(raw) != expected {
		return "", errors.Join(err, fmt.Errorf("unacknowledged event changed during recovery"))
	}
	if err := os.Remove(source); err != nil {
		return "", err
	}
	if err := durablefile.SyncDir(filepath.Dir(source)); err != nil {
		return "", err
	}
	return archive, nil
}
