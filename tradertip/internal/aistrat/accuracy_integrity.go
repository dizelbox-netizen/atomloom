package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"tradertip/internal/durablefile"
)

const accuracyMaxBytes = 4 << 20
const accuracyMaxTickers = 10000

var ErrAccuracyIntegrity = errors.New("AI accuracy storage integrity failure")
var ErrAccuracyBusy = errors.New("AI accuracy changed during load")

func validAccuracyStat(s TickerAccStat) bool { return s.Hits >= 0 && s.Total >= 0 && s.Hits <= s.Total }
func validateAccuracyMap(stats map[string]TickerAccStat) error {
	if stats == nil || len(stats) > accuracyMaxTickers {
		return ErrAccuracyIntegrity
	}
	for ticker, stat := range stats {
		if shapeTicker(ticker) == "" || !validAccuracyStat(stat) {
			return ErrAccuracyIntegrity
		}
	}
	return nil
}

// A failed read must not be treated as an empty/unknown accuracy sample.
// Preserve last-good memory for explicit recovery, but refuse its use.
func (ts *TickerAccuracyStore) failAccuracy(code string) error {
	ts.mu.Lock()
	ts.issue = code
	ts.mu.Unlock()
	return ErrAccuracyIntegrity
}
func (ts *TickerAccuracyStore) IntegrityIssue() string {
	if ts == nil {
		return "accuracy_store_unavailable"
	}
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.issue
}

func (ts *TickerAccuracyStore) loadAccuracy() error {
	return ts.LoadContext(context.Background())
}

// Cancellation/resource refusal leaves the prior view unchanged. Actual
// unreadable or malformed storage still latches the existing integrity hold.
func (ts *TickerAccuracyStore) LoadContext(ctx context.Context) error {
	if err := catchUpLock(ctx, ts.persistMu.TryLock); err != nil {
		return err
	}
	defer ts.persistMu.Unlock()
	if err := catchUpLock(ctx, ts.mu.TryRLock); err != nil {
		return err
	}
	generation := ts.generation
	virgin := !ts.seen && ts.issue == "" && len(ts.stats) == 0
	ts.mu.RUnlock()
	raw, err := trainingReadContext(ctx, ts.path, accuracyMaxBytes)
	if err != nil {
		if workCheck(ctx) != nil {
			return err
		}
		if os.IsNotExist(err) && virgin {
			return nil
		}
		return ts.failAccuracy("accuracy_load_failed")
	}
	var wire map[string]struct {
		Hits  *int `json:"hits"`
		Total *int `json:"total"`
	}
	if trainingJSON(raw, &wire) != nil || wire == nil || len(wire) > accuracyMaxTickers {
		return ts.failAccuracy("accuracy_file_invalid")
	}
	stats := make(map[string]TickerAccStat, len(wire))
	for ticker, entry := range wire {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		if entry.Hits == nil || entry.Total == nil {
			return ts.failAccuracy("accuracy_file_invalid")
		}
		stats[ticker] = TickerAccStat{Hits: *entry.Hits, Total: *entry.Total}
	}
	if validateAccuracyMap(stats) != nil {
		return ts.failAccuracy("accuracy_file_invalid")
	}
	if err := catchUpLock(ctx, ts.mu.TryLock); err != nil {
		return err
	}
	defer ts.mu.Unlock()
	if ts.generation != generation {
		return ErrAccuracyBusy
	}
	ts.stats, ts.issue, ts.seen = stats, "", true
	ts.generation++
	return nil
}

// Initial construction has no previously verified view to preserve. Expose a
// deferred read separately from malformed storage instead of claiming health.
func (ts *TickerAccuracyStore) markInitialAccuracyDeferred() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if !ts.seen && len(ts.stats) == 0 && ts.issue == "" {
		ts.issue = "accuracy_load_deferred"
	}
}

func accuracySafePath(path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for p := absolute; ; p = filepath.Dir(p) {
		st, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && (st.Mode()&os.ModeSymlink != 0 || p != absolute && !st.IsDir() || p == absolute && !st.Mode().IsRegular()) {
			return ErrAccuracyIntegrity
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

func (ts *TickerAccuracyStore) saveAccuracy() error {
	ts.persistMu.Lock()
	defer ts.persistMu.Unlock()
	ts.mu.RLock()
	if ts.issue != "" && ts.issue != "accuracy_save_failed" {
		ts.mu.RUnlock()
		return ErrAccuracyIntegrity
	}
	if validateAccuracyMap(ts.stats) != nil {
		ts.mu.RUnlock()
		return ts.failAccuracy("accuracy_counter_invalid")
	}
	raw, err := json.MarshalIndent(ts.stats, "", " ")
	generation := ts.generation
	ts.mu.RUnlock()
	if err != nil || len(raw) > accuracyMaxBytes {
		return ts.failAccuracy("accuracy_counter_invalid")
	}
	if err = accuracySafePath(ts.path); err != nil {
		return ts.failAccuracy("accuracy_save_failed")
	}
	if err = durablefile.Write(ts.path, raw, 0600); err != nil {
		return ts.failAccuracy("accuracy_save_failed")
	}
	ts.mu.Lock()
	ts.seen = true
	if ts.generation == generation && ts.issue == "accuracy_save_failed" {
		ts.issue = ""
	}
	ts.mu.Unlock()
	return nil
}

// Merge is transactional in memory: reject an invalid batch or overflow before
// changing any counter. A latched failed load cannot be cleared by new training.
func (ts *TickerAccuracyStore) MergeChecked(fresh map[string]TickerAccStat, decay float64) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.issue != "" {
		return ErrAccuracyIntegrity
	}
	fail := func() error { ts.issue = "accuracy_counter_invalid"; return ErrAccuracyIntegrity }
	if math.IsNaN(decay) || math.IsInf(decay, 0) {
		return fail()
	}
	if decay <= 0 || decay >= 1 {
		decay = .7
	}
	if ts.stats == nil {
		ts.stats = map[string]TickerAccStat{}
	}
	if validateAccuracyMap(ts.stats) != nil || len(fresh) > accuracyMaxTickers {
		return fail()
	}
	next := make(map[string]TickerAccStat, len(ts.stats)+len(fresh))
	for ticker, stat := range ts.stats {
		next[ticker] = stat
	}
	maxInt := int(^uint(0) >> 1)
	for ticker, stat := range fresh {
		if shapeTicker(ticker) == "" || !validAccuracyStat(stat) {
			return fail()
		}
		old := next[ticker]
		hits, total := int(float64(old.Hits)*decay), int(float64(old.Total)*decay)
		if hits < 0 || total < 0 || stat.Hits > maxInt-hits || stat.Total > maxInt-total {
			return fail()
		}
		next[ticker] = TickerAccStat{Hits: hits + stat.Hits, Total: total + stat.Total}
	}
	if validateAccuracyMap(next) != nil {
		return fail()
	}
	ts.stats = next
	ts.generation++
	return nil
}

func (ts *TickerAccuracyStore) integrityError() error {
	if ts.issue != "" {
		return fmt.Errorf("%w: %s", ErrAccuracyIntegrity, ts.issue)
	}
	return nil
}
