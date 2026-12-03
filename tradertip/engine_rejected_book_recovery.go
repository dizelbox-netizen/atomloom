package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/researchstore"
)

type rejectedBookCheckpoint struct {
	Segment     string                  `json:"segment"`
	Origin      rejectedBookOrigin      `json:"origin"`
	Replay      *rejectedDecisionReplay `json:"replay,omitempty"`
	FirstReplay *rejectedDecisionReplay `json:"firstReplay,omitempty"`
}

func rejectedBookAuditRoot(auditDir string) string {
	parent := filepath.Dir(auditDir)
	// The supervised Sandbox creates a new session directory on every launch.
	if filepath.Base(auditDir) == "decisions" && strings.HasPrefix(filepath.Base(parent), "session-") {
		return filepath.Dir(parent)
	}
	return parent
}

func (s *candidateBookSampler) checkpointRejectedBook(origin rejectedBookOrigin, replay, first *rejectedDecisionReplay) string {
	if s.rejectedRecoveryDir == "" || s.ctx.Err() != nil {
		return ""
	}
	segment, err := filepath.Rel(s.rejectedAuditRoot, filepath.Dir(s.dir))
	if err != nil || segment == "." || !filepath.IsLocal(segment) {
		log.Printf("[rejected-book] %s %s: сегмент вне каталога восстановления", origin.Cycle, origin.Ticker)
		return ""
	}
	name := strconv.FormatInt(origin.BarBegin.Unix(), 10) + ".json"
	if first != nil {
		name = "breadth-" + name
	}
	path := filepath.Join(s.rejectedRecoveryDir, name)
	raw, err := json.Marshal(rejectedBookCheckpoint{Segment: segment, Origin: origin, Replay: replay, FirstReplay: first})
	if err == nil {
		err = researchstore.WriteNew(path, append(raw, '\n'))
	}
	if err != nil {
		log.Printf("[rejected-book] %s %s: замер не удастся восстановить: %v", origin.Cycle, origin.Ticker, err)
		return ""
	}
	return path
}

func removeRejectedBookCheckpoint(path string) {
	if path == "" {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("[rejected-book] не удалось снять отметку о незавершённом замере: %v", err)
	}
}

func readRejectedBookEvidence(path string, dst any) error {
	raw, err := researchstore.ReadFile(path, 32<<10)
	if err != nil {
		return err
	}
	return decisionStrictJSON(raw, dst)
}

func (s *candidateBookSampler) readRejectedBookSample(folder string, origin rejectedBookOrigin, horizon time.Duration, target time.Time) (*rejectedBookSample, error) {
	seconds := int(horizon / time.Second)
	name := rejectedBookID(origin) + "-" + strconv.Itoa(seconds) + ".json"
	path := filepath.Join(filepath.Dir(s.dir), folder, name)
	var row rejectedBookSample
	if err := readRejectedBookEvidence(path, &row); err != nil {
		return nil, err
	}
	if row.Origin != origin || row.Schema != rejectedBookSchemaFor(origin.Tag) || row.Horizon != seconds ||
		!row.TargetAt.Equal(target) || row.FinishedAt.Before(target) || row.FinishedAt.After(time.Now()) ||
		(row.Book != nil) != (row.Status == "received") {
		return nil, fmt.Errorf("rejected book receipt differs from the scheduled observation")
	}
	return &row, nil
}

func (s *candidateBookSampler) rejectedExitObservation(folder string, entry *rejectedBookSample, horizon time.Duration) *rejectedBookSample {
	target := entry.Book.Document.ReceivedAt.Add(horizon)
	saved, err := s.readRejectedBookSample(folder, entry.Origin, horizon, target)
	if err == nil {
		return saved
	}
	if !errors.Is(err, os.ErrNotExist) {
		log.Printf("[rejected-book] %s %s: сохранённый стакан недоступен: %v", entry.Origin.Cycle, entry.Origin.Ticker, err)
		return nil
	}
	// A missed first slot may still lead to an observation in the original
	// follow-up window. Never write a late first record after that target.
	now := time.Now()
	if !now.Before(target.Add(candidateBookTimeout)) &&
		(horizon == rejectedFollowupHorizon || !now.Before(entry.Book.Document.ReceivedAt.Add(rejectedFollowupHorizon))) {
		return nil
	}
	return s.awaitRejectedExitIn(folder, entry, horizon)
}

func (s *candidateBookSampler) restoreRejectedBookObservations(accountDir string) {
	s.rejectedAuditRoot = rejectedBookAuditRoot(filepath.Dir(s.dir))
	s.rejectedRecoveryDir = filepath.Join(accountDir, "rejected-entry-pending-v1")
	s.breadthHistoryDir = filepath.Join(accountDir, "rejected-breadth-history-v1")
	s.loadRejectedBreadthHistory(time.Now())
	entries, err := os.ReadDir(s.rejectedRecoveryDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("[rejected-book] незавершённые замеры недоступны: %v", err)
		}
		return
	}
	for _, file := range entries {
		name, jsonFile := strings.CutSuffix(file.Name(), ".json")
		name, breadth := strings.CutPrefix(name, "breadth-")
		bar, err := strconv.ParseInt(name, 10, 64)
		if !jsonFile || err != nil || bar <= 0 || bar%300 != 0 || strconv.FormatInt(bar, 10) != name {
			continue
		}
		path := filepath.Join(s.rejectedRecoveryDir, file.Name())
		if err := s.restoreRejectedBookObservation(path, bar, breadth); err != nil {
			log.Printf("[rejected-book] замер %s не восстановлен: %v", file.Name(), err)
		}
	}
}

func (s *candidateBookSampler) restoreRejectedBookObservation(path string, bar int64, breadth bool) error {
	var checkpoint rejectedBookCheckpoint
	if err := readRejectedBookEvidence(path, &checkpoint); err != nil {
		return err
	}
	origin := checkpoint.Origin
	if checkpoint.Segment == "." || !filepath.IsLocal(checkpoint.Segment) || filepath.Clean(checkpoint.Segment) != checkpoint.Segment ||
		origin.BarBegin.Unix() != bar || !s.allowed[origin.Ticker] || rejectedBookSchemaFor(origin.Tag) == "" ||
		!decisionValidHash(origin.CycleEndDigest) || origin.CandidateIndex < 0 || origin.DecisionAt.After(time.Now()) ||
		origin.SampleAt.Before(origin.DecisionAt) || !origin.SampleAt.Before(origin.EntryDeadline) || !origin.EntryDeadline.Before(origin.PhaseEnd) {
		return fmt.Errorf("invalid rejected book checkpoint")
	}
	if breadth != (checkpoint.FirstReplay != nil) ||
		breadth && !validRejectedBreadthReplays(origin, checkpoint.FirstReplay, checkpoint.Replay) {
		return fmt.Errorf("invalid paired rejection checkpoint")
	}
	if !breadth && s.rejectedLearning.hasObservation(bar) {
		removeRejectedBookCheckpoint(path)
		return nil
	}
	prior := *s
	prior.dir = filepath.Join(s.rejectedAuditRoot, checkpoint.Segment, "candidate-books")
	folder := rejectedBookDirectory(origin)
	if breadth {
		folder = rejectedBreadthBookDirectory
	}
	entry, err := prior.readRejectedBookSample(folder, origin, 0, origin.SampleAt)
	if errors.Is(err, os.ErrNotExist) {
		// The process stopped before the entry observation was written.
		removeRejectedBookCheckpoint(path)
		return nil
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if breadth {
		s.lastBreadthBar = max(s.lastBreadthBar, bar)
		if s.ctx.Err() != nil || s.breadthPending >= rejectedBookPendingLimit {
			return fmt.Errorf("paired rejection recovery queue is unavailable")
		}
		s.runRejectedBreadth(func() {
			prior.finishRejectedBreadth(path, entry, checkpoint.FirstReplay, checkpoint.Replay)
		})
		return nil
	}
	if s.ctx.Err() != nil || s.rejectedPending[bar] || len(s.rejectedPending) >= rejectedBookPendingLimit {
		return fmt.Errorf("rejected book recovery queue is unavailable")
	}
	s.lastRejectedBar = max(s.lastRejectedBar, bar)
	s.rejectedPending[bar] = true
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer func() {
			s.mu.Lock()
			delete(s.rejectedPending, bar)
			s.mu.Unlock()
		}()
		prior.finishRejectedBookObservation(path, entry, checkpoint.Replay)
	}()
	return nil
}
