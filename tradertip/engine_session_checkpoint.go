package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
)

// The last accepted calendar supplies exit boundaries even when the publisher
// is unavailable. Admission also requires a freshly verified publication on boot.
type scheduleCheckpoint struct {
	Calendar                           *sessioncalendar.Calendar
	ObservedAt, ReceivedAt, ValidUntil time.Time
	Conflict                           bool
}

type scheduleCheckpointStore struct {
	head   string
	path   string
	digest string
}

var errScheduleCheckpoint = errors.New("inconsistent schedule checkpoint")

// Called only by the owner of the account directory, before broker initialization.
func openAccountSessionSchedule(publication, accountDir string) *runtimeSessionSchedule {
	s := newRuntimeSessionSchedule(publication)
	dir := filepath.Join(accountDir, "session-calendar-v1")
	s.store = &scheduleCheckpointStore{path: filepath.Join(dir, "accepted.json"), head: dir + ".sha256"}
	raw, digest, err := s.store.read()
	if err == nil && raw != nil {
		s.scheduleCheckpoint, err = decodeScheduleCheckpoint(raw)
		s.store.digest = digest
	}
	if err != nil {
		s.storeFailed, s.issue = true, "calendar_checkpoint_unavailable"
	}
	return s
}

func decodeScheduleCheckpoint(raw []byte) (scheduleCheckpoint, error) {
	var saved scheduleCheckpoint
	if json.Unmarshal(raw, &saved) != nil || saved.Calendar == nil || saved.ObservedAt.IsZero() ||
		saved.ReceivedAt.Before(saved.ObservedAt) || !saved.ValidUntil.After(saved.ObservedAt) ||
		saved.ValidUntil.Sub(saved.ObservedAt) > 24*time.Hour {
		return scheduleCheckpoint{}, errScheduleCheckpoint
	}
	// The writer uses a single canonical encoding. Reject missing, duplicate,
	// null or unknown fields, including a missing conflict latch.
	canonical, err := json.Marshal(saved)
	if err != nil || !bytes.Equal(raw, canonical) {
		return scheduleCheckpoint{}, errScheduleCheckpoint
	}
	return saved, nil
}

// Only a pair that has never existed can bootstrap. Losing either file or
// interrupting a two-file commit leaves a detectable mismatch.
func (f *scheduleCheckpointStore) read() ([]byte, string, error) {
	raw, bodyErr := researchstore.ReadFile(f.path, 2<<20)
	head, headErr := researchstore.ReadFile(f.head, 64)
	if errors.Is(bodyErr, os.ErrNotExist) && errors.Is(headErr, os.ErrNotExist) {
		if _, err := os.Lstat(filepath.Dir(f.path)); errors.Is(err, os.ErrNotExist) {
			return nil, "", nil
		}
		return nil, "", errScheduleCheckpoint
	}
	if bodyErr != nil || headErr != nil {
		return nil, "", errScheduleCheckpoint
	}
	digest := researchstore.Hash(raw)
	if string(head) != digest {
		return nil, "", errScheduleCheckpoint
	}
	return raw, digest, nil
}

func (f *scheduleCheckpointStore) intact() bool {
	_, digest, err := f.read()
	return err == nil && digest == f.digest
}

func (f *scheduleCheckpointStore) save(next scheduleCheckpoint) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	digest := researchstore.Hash(raw)
	// Publish the new expected hash first. A failure replacing the body
	// must not make the previous version appear committed on the next boot.
	if f.digest == "" {
		// The directory witnesses first use even if both files are later lost.
		// Writing the sibling head below also syncs its parent directory.
		if err := os.Mkdir(filepath.Dir(f.path), 0700); err != nil {
			return err
		}
	}
	if err := durablefile.Write(f.head, []byte(digest), 0600); err != nil {
		return err
	}
	if err := durablefile.Write(f.path, raw, 0600); err != nil {
		return err
	}
	f.digest = digest
	return nil
}
