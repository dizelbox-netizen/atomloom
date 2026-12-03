package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/durablefile"
)

const rawRecoveryMaxBytes = 64 << 20
const rawRecoveryAbsent = "absent"

type rawRecoveryWire struct {
	Version       int                 `json:"version"`
	StorageSHA256 string              `json:"storage_sha256"`
	Parent        string              `json:"parent"`
	SavedAt       time.Time           `json:"saved_at"`
	Rows          map[string][]string `json:"rows"`
}

type rawRecoveryView struct {
	id     string
	active bool
	rows   map[string][]BarRecord
	wire   rawRecoveryWire
}

func rawRecoveryRoot(cfg Config) string { return filepath.Join(cfg.BaseDir(), "raw-recovery") }
func rawRecoveryPath(cfg Config) string { return filepath.Join(rawRecoveryRoot(cfg), "pending.json") }

func rawStorageID(cfg Config) string {
	path, err := filepath.Abs(cfg.BaseDir())
	if err != nil {
		return ""
	}
	return trainingHash([]byte(filepath.Clean(path)))
}

func pendingWire(ctx context.Context, cfg Config, rows map[string][]BarRecord) (map[string][]string, error) {
	limits, err := cfg.CatchUpWork.normalized()
	if err != nil {
		return nil, err
	}
	count, size := 0, int64(0)
	out := map[string][]string{}
	for _, ticker := range pendingTickers(rows) {
		var previous time.Time
		for _, row := range rows[ticker] {
			if err := workCheck(ctx); err != nil {
				return nil, err
			}
			if !trainingTicker(ticker) || row.Ticker != ticker || row.Validate() != nil || !previous.IsZero() && !row.Bar.Time.After(previous) {
				return nil, fmt.Errorf("invalid pending raw row order or identity")
			}
			line := encodeLine(row)
			count++
			size += int64(len(line))
			if count > limits.MaxPendingRows || size > limits.MaxPendingBytes {
				return nil, fmt.Errorf("pending raw capacity exceeded")
			}
			out[ticker] = append(out[ticker], line)
			previous = row.Bar.Time
		}
	}
	return out, nil
}

func pendingTickers(rows map[string][]BarRecord) []string {
	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func copyPending(rows map[string][]BarRecord) map[string][]BarRecord {
	out := make(map[string][]BarRecord, len(rows))
	for k, v := range rows {
		if len(v) > 0 {
			out[k] = v // Rows are owned immutable observations after admission.
		}
	}
	return out
}

func readRawRecoveryContext(ctx context.Context, cfg Config) (*rawRecoveryView, error) {
	marker, err := trainingReadContext(ctx, filepath.Join(rawRecoveryRoot(cfg), "activated.json"), 4096)
	active := err == nil
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("raw recovery activation unavailable: %w", err)
	}
	if active && !bytes.Equal(marker, []byte(`{"version":1}`)) {
		return nil, fmt.Errorf("raw recovery activation is unavailable or invalid")
	}
	raw, err := trainingReadContext(ctx, rawRecoveryPath(cfg), rawRecoveryMaxBytes)
	if os.IsNotExist(err) && !active {
		return &rawRecoveryView{id: rawRecoveryAbsent, rows: map[string][]BarRecord{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("raw recovery head unavailable; empty fallback forbidden: %w", err)
	}
	var wire rawRecoveryWire
	if trainingJSON(raw, &wire) != nil || wire.Version != 1 || !trainingDigest(wire.StorageSHA256) || wire.StorageSHA256 != rawStorageID(cfg) || wire.Rows == nil || wire.Parent != rawRecoveryAbsent && !trainingDigest(wire.Parent) || wire.SavedAt.IsZero() || wire.SavedAt.After(time.Now().UTC()) {
		return nil, fmt.Errorf("invalid raw recovery head")
	}
	canonical, err := json.Marshal(wire)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, fmt.Errorf("noncanonical raw recovery head")
	}
	rows := map[string][]BarRecord{}
	for ticker, lines := range wire.Rows {
		if !trainingTicker(ticker) || len(lines) == 0 {
			return nil, fmt.Errorf("invalid pending raw ticker")
		}
		for _, line := range lines {
			if err := workSpend(ctx, "", 0, 1); err != nil {
				return nil, err
			}
			at, ok := barTimeKey(line)
			if !ok || !strings.HasSuffix(line, "\n") || strings.Count(line, "\n") != 1 {
				return nil, fmt.Errorf("invalid pending raw line")
			}
			row, err := trainingRaw(ticker, strings.TrimSuffix(line, "\n"), at)
			if err != nil || encodeLine(row) != line {
				return nil, fmt.Errorf("invalid or noncanonical pending raw observation")
			}
			rows[ticker] = append(rows[ticker], row)
		}
	}
	if _, err := pendingWire(ctx, cfg, rows); err != nil {
		return nil, err
	}
	return &rawRecoveryView{id: trainingHash(raw), active: active, rows: rows, wire: wire}, nil
}

func ensureRawRecoveryActivation(cfg Config) error {
	return durablefile.Write(filepath.Join(rawRecoveryRoot(cfg), "activated.json"), []byte(`{"version":1}`), 0600)
}

// The lease covers collection, recovery, and cooperating archive replacement.
// Kernel release on process exit is authoritative; a filename is not liveness.
func (r *DataRecorder) ensureRawWriterLocked(ctx context.Context) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	freshLease := r.rawWriterRelease == nil
	if freshLease {
		release, err := lockTrainingStore(rawRecoveryRoot(r.cfg))
		if err != nil {
			return fmt.Errorf("raw archive writer unavailable: %w", err)
		}
		r.rawWriterRelease = release
	}
	view, err := readRawRecoveryContext(ctx, r.cfg)
	if err != nil {
		if freshLease {
			r.releaseRawWriterLocked()
		}
		return err
	}
	loadedNow := !r.rawRecoveryLoaded
	if r.rawRecoveryLoaded {
		if view.id != r.rawRecoveryID {
			if freshLease {
				r.releaseRawWriterLocked()
			}
			return fmt.Errorf("raw recovery changed outside this writer; explicit reload required")
		}
	} else {
		if len(r.pend) != 0 {
			return fmt.Errorf("unbound pending memory cannot replace raw recovery")
		}
		r.pend, r.rawRecoveryID, r.rawRecoveryLoaded, r.rawPendingPersisted = view.rows, view.id, true, false
	}
	if view.id != rawRecoveryAbsent && (freshLease || loadedNow || !r.rawPendingPersisted) {
		// Visibility after an earlier rename/Sync error is not a durable receipt.
		// A restarted writer confirms the recovery file before any raw replay.
		if err := workCheck(ctx); err != nil {
			return err
		}
		if err := syncRawPath(rawRecoveryPath(r.cfg)); err != nil {
			return err
		}
	}
	if view.id != rawRecoveryAbsent && !view.active {
		if err := workCheck(ctx); err != nil {
			return err
		}
		if err := ensureRawRecoveryActivation(r.cfg); err != nil {
			return err
		}
	}
	if loadedNow {
		r.rawPendingPersisted = true
	}
	return nil
}

func (r *DataRecorder) releaseRawWriterLocked() {
	if r.rawWriterRelease != nil {
		r.rawWriterRelease()
		r.rawWriterRelease = nil
	}
}

func (r *DataRecorder) finishRawWriterLocked() {
	if !r.running && (r.rawPendingPersisted || !r.rawRecoveryLoaded && len(r.pend) == 0) {
		r.releaseRawWriterLocked()
	}
}

// Writes are serialized by the lifetime writer lease and bind the prior head.
// No memory acknowledgement is allowed until this head is durably committed.
func (r *DataRecorder) persistRawPendingLocked(ctx context.Context, proposed map[string][]BarRecord) error {
	if r.rawWriterRelease == nil || !r.rawRecoveryLoaded {
		return fmt.Errorf("raw recovery writer lease required")
	}
	current, err := readRawRecoveryContext(ctx, r.cfg)
	if err != nil {
		return fmt.Errorf("raw recovery head unavailable: %w", err)
	}
	if current.id != r.rawRecoveryID {
		return fmt.Errorf("raw recovery head changed or unavailable")
	}
	lines, err := pendingWire(ctx, r.cfg, proposed)
	if err != nil {
		return err
	}
	if current.id == rawRecoveryAbsent && len(lines) == 0 {
		r.rawPendingPersisted = true
		return nil
	}
	raw, err := json.Marshal(rawRecoveryWire{Version: 1, StorageSHA256: rawStorageID(r.cfg), Parent: current.id, SavedAt: time.Now().UTC(), Rows: lines})
	if err != nil || len(raw) > rawRecoveryMaxBytes {
		return fmt.Errorf("raw recovery checkpoint exceeds document boundary")
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	id := trainingHash(raw)
	r.log(fmt.Sprintf("[aistrat] raw recovery committing head=%s", id))
	if err := workCheck(ctx); err != nil {
		return err
	}
	if err := durablefile.Write(rawRecoveryPath(r.cfg), raw, 0600); err != nil {
		// A final directory Sync may fail after rename. Reconcile only identity;
		// retain pending memory and the error until a fresh durable retry.
		if observed, readErr := readRawRecoveryContext(context.Background(), r.cfg); readErr == nil && (observed.id == current.id || observed.id == id) {
			r.rawRecoveryID = observed.id
		}
		r.rawPendingPersisted = false
		return err
	}
	r.rawRecoveryID = id
	if err := ensureRawRecoveryActivation(r.cfg); err != nil {
		r.rawPendingPersisted = false
		return err
	}
	r.rawPendingPersisted = true
	count := 0
	for _, v := range lines {
		count += len(v)
	}
	r.log(fmt.Sprintf("[aistrat] raw recovery saved rows=%d head=%s", count, id))
	return nil
}

func lockRawArchive(cfg Config) (func(), error) {
	ctx, cancel, _, err := newWorkContext(context.Background(), cfg.CatchUpWork)
	if err != nil {
		return nil, err
	}
	defer cancel()
	return lockRawArchiveContext(ctx, cfg)
}

func lockRawArchiveContext(ctx context.Context, cfg Config) (func(), error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	release, err := lockTrainingStore(rawRecoveryRoot(cfg))
	if err != nil {
		return nil, err
	}
	view, err := readRawRecoveryContext(ctx, cfg)
	if err != nil {
		release()
		return nil, err
	}
	if len(view.rows) != 0 {
		release()
		return nil, fmt.Errorf("raw recovery must finish before archive replacement")
	}
	return release, nil
}

func checkRawRecoveryClearContext(ctx context.Context, cfg Config) error {
	view, err := readRawRecoveryContext(ctx, cfg)
	if err != nil {
		return err
	}
	if len(view.rows) != 0 {
		return fmt.Errorf("pending raw recovery prohibits new historical training")
	}
	return nil
}

func (s *AIStrategy) rawHistoryReadyContext(ctx context.Context) error {
	if s.rec == nil {
		return fmt.Errorf("raw recorder unavailable")
	}
	if err := catchUpLock(ctx, s.rec.mu.TryLock); err != nil {
		return err
	}
	pending := len(s.rec.pend) != 0 || s.rec.rawRecoveryLoaded && !s.rec.rawPendingPersisted
	s.rec.mu.Unlock()
	if pending {
		return fmt.Errorf("unacknowledged local raw prohibits new historical training")
	}
	return checkRawRecoveryClearContext(ctx, s.cfg)
}

type RawRecordingStatus struct {
	ReadOnly     bool   `json:"read_only"`
	Available    bool   `json:"available"`
	Running      bool   `json:"running"`
	PendingRows  int    `json:"pending_rows"`
	PendingBytes int64  `json:"pending_bytes"`
	Persisted    bool   `json:"persisted"`
	Issue        string `json:"issue,omitempty"`
}

// Status observes local memory only, never acquires a writer lease or scans raw.
func (r *DataRecorder) RecordingStatus() RawRecordingStatus {
	v := RawRecordingStatus{ReadOnly: true, Issue: "raw_recording_busy"}
	if r == nil {
		v.Issue = "raw_recording_unavailable"
		return v
	}
	if !r.mu.TryLock() {
		return v
	}
	defer r.mu.Unlock()
	if !r.rawRecoveryLoaded {
		v.Issue = "raw_recovery_not_loaded"
		return v
	}
	v.Available, v.Running, v.Persisted, v.Issue = true, r.running, r.rawPendingPersisted, r.rawRecordingIssue
	for _, rows := range r.pend {
		v.PendingRows += len(rows)
		for _, row := range rows {
			v.PendingBytes += int64(len(encodeLine(row)))
		}
	}
	return v
}
