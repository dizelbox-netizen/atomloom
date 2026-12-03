package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
)

func TestColdRestartRejectsReplayedSchedule(t *testing.T) {
	accountDir := t.TempDir()
	path := filepath.Join(accountDir, "current.json")
	s := openAccountSessionSchedule(path, accountDir)
	now := scheduleTestDay(13, 0)
	until := scheduleTestDay(18, 45)
	board := scheduleTestRecord("", until)
	open := scheduleTestRecord("A", until)
	old := scheduleTestPublish(t, path, scheduleTestDay(9, 0), until, board, open)
	session := intraday.New(intraday.DefaultConfig())
	s.refreshAt(now)
	if w := s.decision(session, "A", now); !w.EntryAllowed {
		t.Fatal("initial open session", w)
	}
	halt := open
	halt.KnownAt, halt.PublishedAt = now, now
	halt.Phases = []sessioncalendar.Phase{{From: now, Until: until, Mode: sessioncalendar.Halt}}
	scheduleTestPublish(t, path, now, until, board, halt)
	s.refreshAt(now)
	if w := s.decision(session, "A", now); w.EntryAllowed || !w.HardExit {
		t.Fatal("halt", w)
	}
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	restarted := openAccountSessionSchedule(path, accountDir)
	restarted.refreshAt(now)
	if w := restarted.decision(session, "A", now); w.Reason != "calendar_rollback" || w.EntryAllowed || !w.HardExit {
		t.Fatalf("replayed publication after restart: entry=%t hardExit=%t reason=%q", w.EntryAllowed, w.HardExit, w.Reason)
	}
}

func TestScheduleCheckpointConflictAndRecovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "current.json")
	now, until := scheduleTestDay(12, 0), scheduleTestDay(18, 45)
	board := scheduleTestRecord("", until)
	early := scheduleTestRecord("A", scheduleTestDay(12, 4))
	original := scheduleTestPublish(t, path, now, until, board, early)
	s := openAccountSessionSchedule(path, dir)
	s.refreshAt(now)
	open := scheduleTestRecord("A", until)
	scheduleTestPublish(t, path, now, until, board, open)
	s.refreshAt(now)
	if s.issue != "calendar_conflict" {
		t.Fatal(s.issue)
	}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	session := intraday.New(intraday.DefaultConfig())
	s = openAccountSessionSchedule(path, dir)
	s.refreshAt(now)
	if w := s.decision(session, "A", now); w.Reason != "calendar_conflict" || w.EntryAllowed || !w.HardExit {
		t.Fatal(w)
	}
	now = now.Add(time.Minute)
	scheduleTestPublish(t, path, now, until, board, open)
	s.refreshAt(now)
	s = openAccountSessionSchedule(path, dir)
	s.refreshAt(now.Add(time.Minute))
	if w := s.decision(session, "A", now.Add(time.Minute)); !w.EntryAllowed || w.HardExit || !w.ReceivedAt.Equal(now) {
		t.Fatal(w)
	}
}

func TestScheduleCheckpointRechecksPublicationAndSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "current.json")
	now, until := scheduleTestDay(12, 0), scheduleTestDay(18, 45)
	board := scheduleTestRecord("", until)
	open := scheduleTestRecord("A", scheduleTestDay(12, 4))
	good := scheduleTestPublish(t, path, now, until, board, open)
	s := openAccountSessionSchedule(path, dir)
	s.refreshAt(now)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s = openAccountSessionSchedule(path, dir)
	s.refreshAt(now)
	session := intraday.New(intraday.DefaultConfig())
	if w := s.decision(session, "A", now); w.EntryAllowed || !w.HardExit || w.Reason != "calendar_unavailable" {
		t.Fatal(w)
	}
	if err := os.WriteFile(path, good, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, open.SourceSHA256+".source"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	s = openAccountSessionSchedule(path, dir)
	s.refreshAt(now)
	if w := s.decision(session, "A", now); w.EntryAllowed || !w.HardExit || w.Reason != "calendar_unverified_source" {
		t.Fatal(w)
	}
}

func TestScheduleCheckpointReattestsCurrentPublicationSources(t *testing.T) {
	for _, change := range []string{"removed", "same size and timestamp", "symlink to matching bytes"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "current.json")
			now, until := scheduleTestDay(12, 0), scheduleTestDay(18, 45)
			board := scheduleTestRecord("", until)
			open := scheduleTestRecord("A", scheduleTestDay(12, 40))
			scheduleTestPublish(t, path, now, until, board, open)
			s := openAccountSessionSchedule(path, dir)
			session := intraday.New(intraday.DefaultConfig())
			s.refreshAt(now)
			before := s.decision(session, "A", now)
			if !before.EntryAllowed {
				t.Fatal(before)
			}
			checkpoint, digest, err := s.store.read()
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(dir, open.SourceSHA256+".source")
			raw, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "removed":
				err = os.Remove(source)
			case "same size and timestamp":
				info, statErr := os.Stat(source)
				if statErr != nil {
					t.Fatal(statErr)
				}
				if err := os.WriteFile(source, bytes.Repeat([]byte{'x'}, len(raw)), 0600); err != nil {
					t.Fatal(err)
				}
				err = os.Chtimes(source, info.ModTime(), info.ModTime())
			case "symlink to matching bytes":
				target := filepath.Join(dir, "other-document")
				if err := os.Rename(source, target); err != nil {
					t.Fatal(err)
				}
				err = os.Symlink(target, source)
			}
			if err != nil {
				t.Fatal(err)
			}
			s.refreshAt(now.Add(time.Second))
			denied := s.decision(session, "A", now.Add(time.Second))
			if denied.EntryAllowed || denied.Reason != "calendar_unverified_source" || denied.RecordID != before.RecordID {
				t.Fatal("source recheck must revoke entry and retain the accepted record", denied)
			}
			if protective := s.decision(session, "A", scheduleTestDay(12, 36)); !protective.HardExit {
				t.Fatal("source loss erased the protective clock", protective)
			}
			if err := os.Remove(source); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, raw, 0600); err != nil {
				t.Fatal(err)
			}
			recoveredAt := now.Add(2 * time.Second)
			s.refreshAt(recoveredAt)
			if v := s.decision(session, "A", recoveredAt); !v.EntryAllowed || !v.ReceivedAt.Equal(before.ReceivedAt) {
				t.Fatal("original source did not restore the original clock", v)
			}
			after, finalDigest, err := s.store.read()
			if err != nil || finalDigest != digest || !bytes.Equal(after, checkpoint) {
				t.Fatal("unchanged publication rewrote the checkpoint", err)
			}
		})
	}
}

func TestScheduleCheckpointDamageBlocksAdmission(t *testing.T) {
	for _, failure := range []string{"body missing", "head missing", "both missing", "wrong digest", "incomplete commit", "invalid schema", "missing conflict"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "current.json")
			now, until := scheduleTestDay(12, 0), scheduleTestDay(18, 45)
			scheduleTestPublish(t, path, now, until, scheduleTestRecord("", until), scheduleTestRecord("A", until))
			s := openAccountSessionSchedule(path, dir)
			s.refreshAt(now)
			if s.issue != "" {
				t.Fatal(s.issue)
			}
			store := s.store
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			switch failure {
			case "body missing":
				check(os.Remove(store.path))
			case "head missing":
				check(os.Remove(store.head))
			case "both missing":
				check(os.Remove(store.path))
				check(os.Remove(store.head))
			case "wrong digest":
				check(os.WriteFile(store.path, []byte("{}"), 0600))
			case "incomplete commit":
				check(os.WriteFile(store.head, []byte(researchstore.Hash([]byte("new record"))), 0600))
			case "invalid schema", "missing conflict":
				raw := []byte("{}")
				if failure == "missing conflict" {
					original, err := os.ReadFile(store.path)
					check(err)
					raw = bytes.Replace(original, []byte(`,"Conflict":false`), nil, 1)
					if bytes.Equal(original, raw) {
						t.Fatal("fixture missing field")
					}
				}
				check(os.WriteFile(store.path, raw, 0600))
				check(os.WriteFile(store.head, []byte(researchstore.Hash(raw)), 0600))
			}
			for _, trial := range []*runtimeSessionSchedule{s, openAccountSessionSchedule(path, dir)} {
				trial.refreshAt(now)
				w := trial.decision(intraday.New(intraday.DefaultConfig()), "A", now)
				if w.EntryAllowed || w.Reason != "calendar_checkpoint_unavailable" {
					t.Fatal(w)
				}
			}
		})
	}
}

func TestScheduleCheckpointUnwritableAccount(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "current.json")
	now, until := scheduleTestDay(12, 0), scheduleTestDay(18, 45)
	scheduleTestPublish(t, path, now, until, scheduleTestRecord("", until), scheduleTestRecord("A", until))
	// The lease would normally provide this parent. ENOENT at mkdir makes
	// the failure deterministic even for a privileged test process.
	s := openAccountSessionSchedule(path, filepath.Join(dir, "lost-account"))
	s.refreshAt(now)
	if w := s.decision(intraday.New(intraday.DefaultConfig()), "A", now); w.EntryAllowed || w.Reason != "calendar_checkpoint_unavailable" {
		t.Fatal(w)
	}
}
