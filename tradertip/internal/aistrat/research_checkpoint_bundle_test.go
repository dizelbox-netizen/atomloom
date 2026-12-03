package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func checkpointBundleFixture(t *testing.T, count int, pending int64) (*AIStrategy, Config, *dailyJobView, researchInputReceipt, researchCheckpointHead) {
	t.Helper()
	s, cfg := catchUpAtomicFixture(t)
	if pending != 0 {
		cfg.CatchUpWork.MaxPendingBytes = pending
		s = NewAIStrategy(cfg, nil)
	}
	_, err := checkpointRun(t, s, func(ctx context.Context, _ *CatchUpReport) error {
		for i := 0; i < count; i++ {
			path := filepath.Join(cfg.BaseDir(), "models", fmt.Sprintf("bundle-%04d.txt", i))
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(fmt.Sprintf("owned-%d", i)), 0600); err != nil {
				return err
			}
			if _, err := trainingReadContext(ctx, path, 100); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view, receipt, head := checkpointTerminal(t, cfg)
	return s, cfg, view, receipt, head
}

func TestResearchCheckpointBundleExactLegacyReplayAndBoundedPaths(t *testing.T) {
	_, cfg, view, expected, head := checkpointBundleFixture(t, 64, 0)
	if head.Version != 2 || !trainingDigest(head.Bundle) || head.Count != 64 {
		t.Fatal("acknowledged events were not compacted", head)
	}
	packed, err := readResearchCheckpointBundleContext(context.Background(), cfg, head)
	if err != nil {
		t.Fatal(err)
	}
	day := forecastDate(time.Now())
	for i, raw := range packed {
		archived, err := os.ReadFile(researchCheckpointNodePath(researchCheckpointRoot(cfg, day, head.Attempt), i+1))
		if err != nil || string(archived) != string(raw) {
			t.Fatal("bundle changed or discarded original acknowledged bytes", i, err)
		}
	}
	limits := cfg.CatchUpWork
	limits.MaxInputFiles = 12
	ctx, cancel, work, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	actual, _, _, err := readResearchCheckpointContext(ctx, cfg, day, head.Attempt, dailyEventID(view.start))
	if err != nil || !reflect.DeepEqual(actual, expected) || work.snapshot().Files > 3 {
		t.Fatal("canonical replay differs or reopens per-event paths", err, work.snapshot())
	}
	headPath := filepath.Join(researchCheckpointRoot(cfg, day, head.Attempt), "current.json")
	canonical, err := os.ReadFile(headPath)
	if err != nil {
		t.Fatal(err)
	}
	legacy := head
	legacy.Version, legacy.Bundle = 1, ""
	raw, _ := json.Marshal(legacy)
	if err := os.WriteFile(headPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	old, oldHead, _, err := readResearchCheckpointContext(context.Background(), cfg, day, head.Attempt, dailyEventID(view.start))
	if err != nil || oldHead.Version != 1 || !reflect.DeepEqual(old, expected) {
		t.Fatal("legacy reader compatibility or exact logical receipt lost", err)
	}
	limited, stop, _, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, _, _, err := readResearchCheckpointContext(limited, cfg, day, head.Attempt, dailyEventID(view.start)); !errors.Is(err, ErrWorkBudget) {
		t.Fatal("control did not reproduce the old per-event file cost", err)
	}
	if err := os.WriteFile(headPath, canonical, 0600); err != nil {
		t.Fatal(err)
	}
	checkpointTerminal(t, cfg)
}

func TestResearchCheckpointBundleSmallPendingAllowanceKeepsLegacy(t *testing.T) {
	_, cfg, view, expected, head := checkpointBundleFixture(t, 4, 64)
	if head.Version != 1 || head.Bundle != "" {
		t.Fatal("compaction exceeded the configured pending allowance", head)
	}
	actual, _, _, err := readResearchCheckpointContext(context.Background(), cfg, forecastDate(time.Now()), head.Attempt, dailyEventID(view.start))
	if err != nil || !reflect.DeepEqual(expected, actual) {
		t.Fatal("fallback discarded acknowledged events", err)
	}
}

func TestResearchCheckpointBundleCanonicalTamperAndTailRefuseNewWorker(t *testing.T) {
	for _, scenario := range []string{"bundle_bytes", "missing_bundle", "linked_bundle", "extra_node", "missing_node", "head_binding"} {
		t.Run(scenario, func(t *testing.T) {
			s, cfg, _, _, head := checkpointBundleFixture(t, 4, 0)
			path := researchCheckpointBundlePath(cfg, head)
			root := researchCheckpointRoot(cfg, forecastDate(time.Now()), head.Attempt)
			var err error
			switch scenario {
			case "bundle_bytes":
				err = os.WriteFile(path, []byte(`{"version":1}`), 0600)
			case "missing_bundle":
				err = os.Remove(path)
			case "linked_bundle":
				raw, readErr := os.ReadFile(path)
				if readErr != nil {
					t.Fatal(readErr)
				}
				other := filepath.Join(t.TempDir(), "bundle-copy.json")
				if err = os.WriteFile(other, raw, 0600); err == nil {
					err = os.Remove(path)
				}
				if err == nil {
					err = os.Symlink(other, path)
				}
			case "extra_node":
				err = os.WriteFile(researchCheckpointNodePath(root, head.Count+1), []byte("unknown"), 0600)
			case "missing_node":
				err = os.Remove(researchCheckpointNodePath(root, 1))
			case "head_binding":
				head.Reads++
				raw, _ := json.Marshal(head)
				err = os.WriteFile(filepath.Join(root, "current.json"), raw, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			called := false
			_, err = checkpointRun(t, s, func(context.Context, *CatchUpReport) error { called = true; return nil })
			if called || !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("altered checkpoint admitted another worker", called, err)
			}
		})
	}
}

func TestResearchCheckpointBundleFailedSealKeepsAcknowledgedPrefix(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	_, err := checkpointRun(t, s, func(ctx context.Context, _ *CatchUpReport) error {
		_, missing := trainingReadContext(ctx, filepath.Join(cfg.BaseDir(), "models", "missing-bundle-source"), 100)
		if !os.IsNotExist(missing) {
			return fmt.Errorf("expected recorded absence: %v", missing)
		}
		c := researchCapture(ctx)
		c.mu.Lock()
		w := c.checkpoint
		raw, encodeErr := json.Marshal(researchCheckpointBundle{Version: 1, Start: w.head.Start, Seed: w.head.Seed, Nodes: w.nodes})
		h := w.head
		h.Version, h.Bundle = 2, trainingHash(raw)
		c.mu.Unlock()
		if encodeErr != nil {
			return encodeErr
		}
		// The real finalization path must refuse an occupied immutable bundle,
		// leaving the already durable unsealed v1 prefix available for review.
		return os.Mkdir(researchCheckpointBundlePath(cfg, h), 0700)
	})
	if !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("uncertain seal did not require review", err)
	}
	day := forecastDate(time.Now())
	view, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || view == nil || view.last.Kind != "start" {
		t.Fatal("failed seal fabricated terminal evidence", err)
	}
	prefix, head, _, err := readResearchCheckpointContext(context.Background(), cfg, day, view.last.Attempt, dailyEventID(view.start))
	if err != nil || head.Version != 1 || head.Receipt != "" || head.Count != 1 || prefix.Reads != 2 {
		t.Fatal("failed seal lost or upgraded its durable prefix", head, err)
	}
	checkpointImportAbsenceSeed(t, cfg, head)
	called := false
	if _, err := checkpointRun(t, NewAIStrategy(cfg, nil), func(context.Context, *CatchUpReport) error { called = true; return nil }); called || !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("failed seal admitted more work", called, err)
	}
}

func TestResearchCheckpointBundleSealedWithoutTerminalStillRequiresReview(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	startID := ""
	_, err := checkpointRun(t, s, func(ctx context.Context, _ *CatchUpReport) error {
		_, missing := trainingReadContext(ctx, filepath.Join(cfg.BaseDir(), "models", "missing-bundle-source"), 100)
		if !os.IsNotExist(missing) {
			return fmt.Errorf("expected recorded absence: %v", missing)
		}
		view, err := readDailyJob(context.Background(), cfg, forecastDate(time.Now()), true)
		if err != nil {
			return err
		}
		startID = dailyEventID(view.start)
		// Prevent the real terminal index commit after the checkpoint seal.
		path := dailyJobIndex(dailyJobRoot(cfg, forecastDate(time.Now())), view.head.Count+1)
		return os.Mkdir(path, 0700)
	})
	if err == nil {
		t.Fatal("occupied terminal index was accepted")
	}
	barrier, err := readDailyBarrier(context.Background(), cfg)
	if err != nil || barrier == nil || barrier.State != "active" {
		t.Fatal("uncommitted terminal cleared the barrier", barrier, err)
	}
	day, err := time.ParseInLocation("2006-01-02", barrier.Day, mskZone)
	if err != nil {
		t.Fatal(err)
	}
	start, err := readDailyJobObject(context.Background(), dailyJobRoot(cfg, day), startID)
	if err != nil || start.Start == nil {
		t.Fatal("start binding unavailable", err)
	}
	head, _, err := researchCheckpointHeadContext(context.Background(), cfg, day, barrier.Attempt, dailyEventID(start))
	if err != nil || head.Version != 2 || head.Receipt == "" {
		t.Fatal("finalization did not reach the sealed boundary", head, err)
	}
	called := false
	if _, err := checkpointRun(t, NewAIStrategy(cfg, nil), func(context.Context, *CatchUpReport) error { called = true; return nil }); called || !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("sealed checkpoint substituted for a journal terminal", called, err)
	}
}
