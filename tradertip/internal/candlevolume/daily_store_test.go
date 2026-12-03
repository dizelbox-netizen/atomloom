package candlevolume

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type firstJournalContextCheck struct {
	context.Context
	checked chan struct{}
	once    sync.Once
}

func (c *firstJournalContextCheck) Err() error {
	err := c.Context.Err()
	c.once.Do(func() { close(c.checked) })
	return err
}

func TestDailyStoreCancelsWaitingRecordWhileCurrentAppendIsBlocked(t *testing.T) {
	root := filepath.Join(t.TempDir(), "daily")
	store, err := OpenDailyStore(context.Background(), root, storeLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Record(context.Background(), receiptFixture(t, 0)); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	store.active.fault = func(stage string) error {
		if stage == "before-frame" {
			close(entered)
			<-release
		}
		return nil
	}
	var releaseOnce sync.Once
	finishWrite := func() { releaseOnce.Do(func() { close(release) }) }
	defer finishWrite()
	first, second := receiptFixture(t, 1), receiptFixture(t, 2)
	writeDone := make(chan error, 1)
	go func() {
		_, err := store.Record(context.Background(), first)
		writeDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first writer did not reach the journal")
	}
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &firstJournalContextCheck{Context: parent, checked: make(chan struct{})}
	waitDone := make(chan error, 1)
	go func() {
		_, err := store.Record(ctx, second)
		waitDone <- err
	}()
	select {
	case <-ctx.checked:
	case <-time.After(time.Second):
		t.Fatal("second writer did not begin")
	}
	cancel()
	select {
	case err := <-waitDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waiting record returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled record waited for the active writer")
	}
	finishWrite()
	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}
	if stats := store.active.Stats(); stats.Records != 2 {
		t.Fatalf("cancelled record changed the journal: %+v", stats)
	}
	got, err := store.active.Read(context.Background(), hash(first))
	if err != nil || !bytes.Equal(got, first) {
		t.Fatalf("active record was lost: %v", err)
	}
}

func TestDailyStoreKeepsIndependentMoscowObservationDays(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "daily")
	limits := storeLimits()
	limits.MaxRecords = 1
	store, err := OpenDailyStore(ctx, root, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if another, err := OpenDailyStore(ctx, root, limits); err == nil {
		another.Close()
		t.Fatal("daily store admitted a second writer")
	}
	var r Receipt
	if err := storeJSON(receiptFixture(t, 0), &r); err != nil {
		t.Fatal(err)
	}
	receive := func(at time.Time) []byte {
		t.Helper()
		r.ReceivedAt = at
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	midnight := time.Date(2026, 11, 20, 0, 0, 0, 0, lotCalendarZone)
	first := receive(midnight.Add(-time.Second).UTC())
	second := receive(midnight.UTC())
	for _, raw := range [][]byte{first, second} {
		if id, err := store.Record(ctx, raw); err != nil || id != hash(raw) {
			t.Fatalf("receipt id %s, error %v", id, err)
		}
	}
	// A delayed observation for the previous date cannot spend the new
	// date's quota or move its acknowledged receipts.
	late := receive(midnight.Add(-time.Millisecond).UTC())
	if _, err := store.Record(ctx, late); err == nil {
		t.Fatal("previous observation day accepted beyond capacity")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for i, day := range []string{"2026-11-19", "2026-11-20"} {
		raw := [][]byte{first, second}[i]
		shard, err := OpenStore(ctx, filepath.Join(root, day), limits)
		if err != nil {
			t.Fatal(err)
		}
		got, err := shard.Read(ctx, hash(raw))
		if err != nil || !bytes.Equal(raw, got) || shard.Stats().Records != 1 {
			t.Fatalf("%s receipt replay differs: %v", day, err)
		}
		if err := shard.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDailyStoreRejectsLegacyDirectoryWithoutChangingIt(t *testing.T) {
	root := filepath.Join(t.TempDir(), "legacy")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("existing receipt bytes")
	file := filepath.Join(root, "receipts.log")
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := OpenDailyStore(context.Background(), root, storeLimits()); err == nil {
		s.Close()
		t.Fatal("daily store admitted a non-daily journal")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != "receipts.log" {
		t.Fatalf("legacy directory changed: %v, %v", entries, err)
	}
	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("legacy journal bytes changed: %v", err)
	}
}
