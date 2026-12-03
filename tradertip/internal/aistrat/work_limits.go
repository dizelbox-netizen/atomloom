package aistrat

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"
)

// Runtime resource policy, not a model hyperparameter or a financial limit.
type WorkLimits struct {
	TimeoutSeconds  int   `json:"timeout_seconds"`
	MaxInputBytes   int64 `json:"max_input_bytes"`
	MaxInputFiles   int   `json:"max_input_files"`
	MaxRows         int   `json:"max_rows"`
	MaxDays         int   `json:"max_days"`
	MaxPendingRows  int   `json:"max_pending_rows"`
	MaxPendingBytes int64 `json:"max_pending_bytes"`
}

func DefaultWorkLimits() WorkLimits {
	return WorkLimits{TimeoutSeconds: 120, MaxInputBytes: 128 << 20, MaxInputFiles: 5000, MaxRows: 250000, MaxDays: 7, MaxPendingRows: 10000, MaxPendingBytes: 16 << 20}
}

// Effective returns the same validated resource policy used by AI workers.
// Acquisition callers must not duplicate defaults or choose financial limits.
func (v WorkLimits) Effective() (WorkLimits, error) { return v.normalized() }
func (v WorkLimits) normalized() (WorkLimits, error) {
	d := DefaultWorkLimits()
	if v.TimeoutSeconds == 0 {
		v.TimeoutSeconds = d.TimeoutSeconds
	}
	if v.MaxInputBytes == 0 {
		v.MaxInputBytes = d.MaxInputBytes
	}
	if v.MaxInputFiles == 0 {
		v.MaxInputFiles = d.MaxInputFiles
	}
	if v.MaxRows == 0 {
		v.MaxRows = d.MaxRows
	}
	if v.MaxDays == 0 {
		v.MaxDays = d.MaxDays
	}
	if v.MaxPendingRows == 0 {
		v.MaxPendingRows = d.MaxPendingRows
	}
	if v.MaxPendingBytes == 0 {
		v.MaxPendingBytes = d.MaxPendingBytes
	}
	if v.TimeoutSeconds < 1 || v.TimeoutSeconds > 86400 || v.MaxInputBytes < 1 || v.MaxInputBytes > 64<<30 || v.MaxInputFiles < 1 || v.MaxInputFiles > 1000000 || v.MaxRows < 1 || v.MaxRows > 100000000 || v.MaxDays < 1 || v.MaxDays > 1000000 || v.MaxPendingRows < 1 || v.MaxPendingRows > 1000000 || v.MaxPendingBytes < 1 || v.MaxPendingBytes > 32<<20 {
		return WorkLimits{}, fmt.Errorf("invalid catch-up work limits")
	}
	return v, nil
}

var ErrWorkBudget = errors.New("AI work resource budget exceeded")

type workContextKey struct{}
type WorkUsage struct {
	Bytes int64 `json:"bytes"`
	Files int   `json:"files"`
	Rows  int   `json:"rows"`
}
type boundedAIWork struct {
	mu     sync.Mutex
	limits WorkLimits
	usage  WorkUsage
	files  map[string]bool
	issue  error
}

func newWorkContext(parent context.Context, limits WorkLimits) (context.Context, context.CancelFunc, *boundedAIWork, error) {
	if parent == nil {
		return nil, nil, nil, fmt.Errorf("AI work context required")
	}
	limits, err := limits.normalized()
	if err != nil {
		return nil, nil, nil, err
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(limits.TimeoutSeconds)*time.Second)
	w := &boundedAIWork{limits: limits, files: map[string]bool{}}
	return context.WithValue(ctx, workContextKey{}, w), cancel, w, nil
}
func workState(ctx context.Context) *boundedAIWork {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(workContextKey{}).(*boundedAIWork)
	return v
}
func workCheck(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("AI work context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if w := workState(ctx); w != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.issue
	}
	return nil
}
func workSpend(ctx context.Context, path string, size int64, rows int) error {
	if err := workCheck(ctx); err != nil {
		return err
	}
	w := workState(ctx)
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.issue != nil {
		return w.issue
	}
	newFile := path != "" && !w.files[filepath.Clean(path)]
	if size < 0 || rows < 0 || size > w.limits.MaxInputBytes-w.usage.Bytes || rows > w.limits.MaxRows-w.usage.Rows || newFile && w.usage.Files >= w.limits.MaxInputFiles {
		w.issue = ErrWorkBudget
		return w.issue
	}
	w.usage.Bytes += size
	w.usage.Rows += rows
	if newFile {
		w.files[filepath.Clean(path)] = true
		w.usage.Files++
	}
	return nil
}
func (w *boundedAIWork) snapshot() WorkUsage { w.mu.Lock(); defer w.mu.Unlock(); return w.usage }

func workRowsFit(ctx context.Context, rows int) bool {
	w := workState(ctx)
	if w == nil {
		return true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return rows <= w.limits.MaxRows-w.usage.Rows
}

type workReader struct {
	ctx  context.Context
	read interface{ Read([]byte) (int, error) }
}

func (r workReader) Read(p []byte) (int, error) {
	if err := workCheck(r.ctx); err != nil {
		return 0, err
	}
	if len(p) > 64<<10 {
		p = p[:64<<10]
	}
	return r.read.Read(p)
}
