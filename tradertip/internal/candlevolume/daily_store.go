package candlevolume

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// DailyStore keeps dedicated receipts and storage budgets for each Moscow
// observation date. Closed journals remain available as ordinary Stores.
type DailyStore struct {
	gate    chan struct{}
	root    string
	limits  StoreLimits
	release func()
	day     string
	active  *Store
}

func OpenDailyStore(ctx context.Context, root string, limits StoreLimits) (*DailyStore, error) {
	if err := validateStoreLimits(ctx, limits); err != nil {
		return nil, err
	}
	if err := storePath(root); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	today := time.Now().In(lotCalendarZone).Format(time.DateOnly)
	hasToday := false
	for _, entry := range entries {
		if entry.Name() == "owner.lock" && entry.Type().IsRegular() {
			continue
		}
		at, err := time.Parse(time.DateOnly, entry.Name())
		if err != nil || at.Format(time.DateOnly) != entry.Name() || !entry.IsDir() {
			return nil, fmt.Errorf("daily volume store directory contains foreign entries")
		}
		hasToday = hasToday || entry.Name() == today
	}
	if err := syncStoreDir(filepath.Dir(root)); err != nil {
		return nil, err
	}
	release, err := lockStore(root)
	if err != nil {
		return nil, err
	}
	s := &DailyStore{root: root, limits: limits, release: release, gate: make(chan struct{}, 1)}
	if hasToday {
		s.active, err = OpenStore(ctx, filepath.Join(root, today), limits)
		if err != nil {
			release()
			return nil, err
		}
		s.day = today
	}
	return s, nil
}

func (s *DailyStore) Record(ctx context.Context, raw []byte) (string, error) {
	if s == nil || s.gate == nil {
		return "", fmt.Errorf("daily volume store unavailable")
	}
	r, err := parseStoreReceipt(ctx, raw)
	if err != nil {
		return "", err
	}
	if r.ReceivedAt.IsZero() {
		return "", fmt.Errorf("daily volume receipt requires an observation time")
	}
	day := r.ReceivedAt.In(lotCalendarZone).Format(time.DateOnly)
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.release == nil {
		return "", fmt.Errorf("daily volume store closed")
	}
	if day != s.day {
		next, err := OpenStore(ctx, filepath.Join(s.root, day), s.limits)
		if err != nil {
			return "", err
		}
		previous := s.active
		s.active, s.day = next, day
		if err := previous.Close(); err != nil {
			return "", err
		}
	}
	return s.active.recordReceipt(ctx, raw, r)
}

func (s *DailyStore) Close() error {
	if s == nil || s.gate == nil {
		return nil
	}
	s.gate <- struct{}{}
	defer func() { <-s.gate }()
	if s.release == nil {
		return nil
	}
	err := s.active.Close()
	s.release()
	s.release = nil
	return err
}
