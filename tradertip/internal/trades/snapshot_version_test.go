package trades

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestKellySnapshotStableReadsAndMutationInvalidation(t *testing.T) {
	s := tmpStore(t)
	if v, ready := s.SnapshotVersion(); ready || v != 0 {
		t.Fatal("unread source ready", v, ready)
	}
	rows, v, err := s.Snapshot()
	if err != nil || len(rows) != 0 || v == 0 {
		t.Fatal(rows, v, err)
	}
	if _, err := s.All(); err != nil {
		t.Fatal(err)
	}
	if got, ready := s.SnapshotVersion(); got != v || !ready {
		t.Fatal("unchanged read changed source generation", got, ready)
	}
	tr := mkTrade("A", 1, 100, true, "2026-09-03T12:00:00+03:00")
	if err := s.Add(tr); err != nil {
		t.Fatal(err)
	}
	if got, ready := s.SnapshotVersion(); ready || got <= v {
		t.Fatal("mutation retained old ready source", got, ready)
	}
	rows, next, err := s.Snapshot()
	if err != nil || next <= v || len(rows) != 1 {
		t.Fatal(rows, next, err)
	}
	// Even an idempotent write attempt revokes an observed calibration. Only
	// the next complete read can certify the resulting unchanged content.
	if err := s.Add(tr); err != nil {
		t.Fatal(err)
	}
	if got, ready := s.SnapshotVersion(); ready || got <= next {
		t.Fatal("replay write retained ready generation", got, ready)
	}
}

func TestKellySnapshotExternalCorruptionDetectedByRead(t *testing.T) {
	s := tmpStore(t)
	tr := mkTrade("A", 1, 100, true, "2026-09-03T12:00:00+03:00")
	if err := s.Add(tr); err != nil {
		t.Fatal(err)
	}
	_, v, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.dir, "2026", "09", "03.json")
	if err := os.WriteFile(path, []byte("[broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, ready := s.SnapshotVersion(); got != v || !ready {
		t.Fatal("atomic observation claimed to watch external edits")
	}
	if _, err := s.All(); err == nil {
		t.Fatal("corrupt source accepted")
	}
	if got, ready := s.SnapshotVersion(); ready || got <= v {
		t.Fatal("failed analytics read left execution calibration ready")
	}
	if err := s.Add(tr); err == nil {
		t.Fatal("write into corrupt source succeeded")
	}
	if _, ready := s.SnapshotVersion(); ready {
		t.Fatal("failed write rearmed history")
	}
}

func TestKellySnapshotVersionNeverWaitsForSourceLock(t *testing.T) {
	s := tmpStore(t)
	if _, _, err := s.Snapshot(); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	done := make(chan bool, 1)
	go func() { _, ready := s.SnapshotVersion(); done <- ready }()
	select {
	case ready := <-done:
		s.mu.Unlock()
		if !ready {
			t.Fatal("positive control missing")
		}
	case <-time.After(time.Second):
		s.mu.Unlock()
		t.Fatal("final source observation waited for file I/O lock")
	}
}

func TestKellySnapshotConcurrentAppendAndRead(t *testing.T) {
	s := tmpStore(t)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			tr := mkTrade(fmt.Sprint("A", i), 1, 100, true, "2026-09-03T12:00:00+03:00")
			if err := s.Add(tr); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		prior := 0
		for i := 0; i < 20; i++ {
			rows, v, err := s.Snapshot()
			if err != nil || v == 0 || len(rows) < prior {
				t.Error("inconsistent snapshot", len(rows), v, err)
				return
			}
			prior = len(rows)
			_, _ = s.SnapshotVersion()
		}
	}()
	wg.Wait()
	rows, _, err := s.Snapshot()
	if err != nil || len(rows) != 20 {
		t.Fatal("concurrent records lost", len(rows), err)
	}
}

func TestKellySnapshotGenerationExhaustionCannotRearm(t *testing.T) {
	s := tmpStore(t)
	s.mu.Lock()
	s.version = (1 << 63) - 1
	s.mu.Unlock()
	for i := 0; i < 2; i++ {
		if _, _, err := s.Snapshot(); err == nil {
			t.Fatal("exhausted generation reused")
		}
		if _, ready := s.SnapshotVersion(); ready {
			t.Fatal("exhausted generation armed")
		}
	}
}
