package trades

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// SnapshotVersion reports only observed in-process state. External file edits
// are detected on a subsequent history read; this is not a filesystem watch,
// broker attestation, signature or trading permit.
func (s *Store) SnapshotVersion() (uint64, bool) {
	if s == nil {
		return 0, false
	}
	v := s.sourceVersion.Load()
	return v >> 1, v&1 != 0
}

func (s *Store) invalidateSnapshotLocked() error {
	if s.version >= (1<<63)-1 {
		s.sourceVersion.Store(0)
		return fmt.Errorf("history snapshot generation exhausted")
	}
	s.version++
	s.sourceDigest = ""
	s.sourceVersion.Store(s.version << 1)
	return nil
}

// Caller owns mu. All() and Snapshot() share the exact same loader and change
// detection, so a failed analytics read also invalidates an execution cache.
func (s *Store) loadAllLocked() ([]Trade, error) {
	rows, err := s.loadAllUnversionedLocked()
	if err != nil {
		_ = s.invalidateSnapshotLocked()
		return nil, err
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		_ = s.invalidateSnapshotLocked()
		return nil, err
	}
	hash := sha256.Sum256(raw)
	digest := hex.EncodeToString(hash[:])
	_, ready := s.SnapshotVersion()
	if !ready || digest != s.sourceDigest {
		if err := s.invalidateSnapshotLocked(); err != nil {
			return nil, err
		}
		s.sourceDigest = digest
		s.sourceVersion.Store(s.version<<1 | 1)
	}
	return rows, nil
}

// Snapshot returns records and their generation from one source lock. The
// caller performs admission after releasing it; no execution lock is involved.
func (s *Store) Snapshot() ([]Trade, uint64, error) {
	if s == nil {
		return nil, 0, fmt.Errorf("history store unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.loadAllLocked()
	return rows, s.version, err
}
