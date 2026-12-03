package aistrat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchivedDayObservationDeterminesReadinessFromStoredFiles(t *testing.T) {
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	ctx := context.Background()
	if err := s.ReopenDayContext(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(ctx)
	today := forecastTrainingDay()
	day := today.AddDate(0, 0, -1)
	if got := s.ObserveArchivedDay(ctx, day); got.ArchiveReady() || got.ArchiveIssue != "raw_archive_empty" {
		t.Fatal("empty day became ready", got)
	}
	root := filepath.Join(cfg.BaseDir(), "raw")
	path := forecastTrainingFile(t, root, day, "FESH", 5, -1)
	original := s.ObserveArchivedDay(ctx, day)
	if !original.ArchiveReady() || original.ArchiveFiles != 1 {
		t.Fatal("stored data was ignored", original)
	}
	forecastTrainingFile(t, root, today, "FESH", 5, -1)
	if next := s.ObserveArchivedDay(ctx, day); next != original {
		t.Fatal("current-day input changed the archive observation", next, original)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stamp, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] = ' '
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, stamp.ModTime(), stamp.ModTime()); err != nil {
		t.Fatal(err)
	}
	if next := s.ObserveArchivedDay(ctx, day); !next.ChangedSince(original) || next.Revision != original.Revision {
		t.Fatal("external edit with restored mtime was treated as stable", next)
	}
}

func TestResearchObservedDayRejectsArchiveChangedAfterScheduling(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	ctx := context.Background()
	if err := s.ReopenDayContext(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(ctx)
	day := forecastTrainingDay().AddDate(0, 0, -1)
	previous := s.ObserveArchivedDay(ctx, day)
	root := filepath.Join(cfg.BaseDir(), "raw")
	writeWSDay(t, root, day, "SBER", vsDay(201))
	before := catchUpView(t, cfg).id
	if err := s.ResearchObservedDayContext(ctx, day, previous); err == nil || !strings.Contains(err.Error(), "stored day changed") {
		t.Fatal("research accepted different input from the scheduler", err)
	}
	if v := catchUpView(t, cfg); v.id != before || s.Trained() {
		t.Fatal("stale observation changed classifier state")
	}
	if err := s.ResearchObservedDayContext(ctx, day, s.ObserveArchivedDay(ctx, day)); err != nil {
		t.Fatal("current archive observation could not be processed", err)
	}
}
