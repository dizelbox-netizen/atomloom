package candlevolume

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
)

func storeLimits() StoreLimits {
	return StoreLimits{MaxBytes: 64 << 20, MaxRecords: 10000, CacheBytes: 2 << 20}
}
func storeFixture(t *testing.T, root string) *Store {
	t.Helper()
	s, err := OpenStore(context.Background(), root, storeLimits())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func receiptFixture(t *testing.T, iteration int) []byte {
	t.Helper()
	input := bars()
	input[0].Volume += iteration
	input[1].Close += float64(iteration) / 100
	canonical, audit, err := marketmeta.NormalizeVolumes("A", 1, input, baseMetadata(t))
	if err != nil {
		t.Fatal(err)
	}
	r := Receipt{Schema: Schema, Scope: "declared_sandbox_conversion_not_source_or_trading_approval", CodeID: strings.Repeat("c", 64), PolicyID: strings.Repeat("d", 64), Environment: "SANDBOX", Status: "NORMALIZED", Ticker: "A", IntervalMinutes: 1, From: at, Through: at.Add(2 * time.Minute), RequestedAt: at.AddDate(0, 0, 1).Add(time.Duration(iteration)), ReceivedAt: at.AddDate(0, 0, 1).Add(time.Duration(iteration) + time.Second), Original: input, Canonical: canonical, Metadata: []json.RawMessage{baseMetadata(t)[0].Artifact()}, Normalization: &audit}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestVolumeStoreRoundtripDeltaCheckpointAndRestart(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	s := storeFixture(t, root)
	var latestID string
	var latest []byte
	for i := 0; i < 70; i++ {
		raw := receiptFixture(t, i)
		id, err := s.Record(ctx, raw)
		if err != nil || id != hash(raw) {
			t.Fatal(i, id, err)
		}
		if i%17 == 0 || i == 69 {
			got, err := s.Read(ctx, id)
			if err != nil || !bytes.Equal(got, raw) {
				t.Fatal("exact receipt replay differs", i, err)
			}
		}
		latestID, latest = id, raw
	}
	before := s.Stats()
	if _, err := s.Record(ctx, latest); err != nil || s.Stats().Records != before.Records {
		t.Fatal("identical receipt not idempotent", err)
	}
	if before.CacheBytes > s.limits.CacheBytes || before.CachedStreams != 1 || before.RetainedBytes > s.limits.MaxBytes {
		t.Fatal(before)
	}
	s.Close()
	again := storeFixture(t, root)
	got, err := again.Read(ctx, latestID)
	if err != nil || !bytes.Equal(got, latest) {
		t.Fatal("restart lost committed receipt", err)
	}
	if _, err = again.Record(ctx, receiptFixture(t, 71)); err != nil {
		t.Fatal("restart failed to start owned full checkpoint", err)
	}
}

func TestVisitCommittedPinsHeadAndLeavesUncommittedFrameUntouched(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	s := storeFixture(t, root)
	first, second, tail := receiptFixture(t, 0), receiptFixture(t, 1), receiptFixture(t, 2)
	for _, raw := range [][]byte{first, second} {
		if _, err := s.Record(ctx, raw); err != nil {
			t.Fatal(err)
		}
	}
	s.fault = func(stage string) error {
		if stage == "before-head" {
			return errors.New("interrupted publication")
		}
		return nil
	}
	if _, err := s.Record(ctx, tail); err == nil {
		t.Fatal("expected an uncommitted frame")
	}
	path := filepath.Join(root, "receipts.log")
	before, err := os.ReadFile(path)
	if err != nil || int64(len(before)) <= s.head.Offset {
		t.Fatal("missing uncommitted tail", err)
	}
	var selected [][]byte
	save := func(_ string, r Receipt) error {
		raw, err := json.Marshal(r)
		selected = append(selected, raw)
		return err
	}
	if err := VisitCommitted(ctx, root, storeLimits(), []string{hash(second), hash(first)}, save); err != nil ||
		len(selected) != 2 || !bytes.Equal(selected[0], second) || !bytes.Equal(selected[1], first) {
		t.Fatalf("live journal lookup differs: %v", err)
	}
	if err := VisitCommitted(ctx, root, storeLimits(), []string{hash(first), hash(tail)}, save); err == nil || len(selected) != 2 {
		t.Fatal("unpublished receipt was treated as committed")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("read-only replay touched the active journal", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before[s.head.Offset-1] ^= 1
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	if err := VisitCommitted(ctx, root, storeLimits(), []string{hash(first)}, save); err == nil || len(selected) != 2 {
		t.Fatal("receipt escaped before the rest of the committed chain was checked")
	}
}

func TestVolumeStoreAbruptExitHelper(t *testing.T) {
	root := os.Getenv("TRADERTIP_VOLUME_CRASH_DIRECTORY")
	if root == "" {
		t.Skip("explicit isolated process-death helper")
	}
	s, err := OpenStore(context.Background(), root, storeLimits())
	if err != nil {
		t.Fatal(err)
	}
	s.fault = func(stage string) error {
		if stage == "before-head" {
			os.Exit(77)
		}
		return nil
	}
	_, _ = s.Record(context.Background(), receiptFixture(t, 1))
	t.Fatal("process-death fixture did not exit")
}

func TestVolumeStoreActualProcessDeathPreservesAcknowledgedPrefix(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root := filepath.Join(t.TempDir(), "store")
	s := storeFixture(t, root)
	original := receiptFixture(t, 0)
	id, err := s.Record(ctx, original)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestVolumeStoreAbruptExitHelper$", "-test.timeout=20s")
	command.Env = append(os.Environ(), "TRADERTIP_VOLUME_CRASH_DIRECTORY="+root)
	output, err := command.CombinedOutput()
	failure, ok := err.(*exec.ExitError)
	if !ok || failure.ExitCode() != 77 {
		t.Fatal("actual abrupt exit not reproduced", err, string(output))
	}
	again := storeFixture(t, root)
	if again.Stats().Records != 1 || again.Stats().RecoveredTailBytes == 0 {
		t.Fatal("unacknowledged frame treated as committed", again.Stats())
	}
	raw, err := again.Read(ctx, id)
	if err != nil || !bytes.Equal(raw, original) {
		t.Fatal("acknowledged prefix lost after process death", err)
	}
}

func TestVolumeStoreRetainsUncommittedTailAndRefusesCommittedCorruption(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"tail", "checksum", "short", "head-missing"} {
		t.Run(kind, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "store")
			s := storeFixture(t, root)
			raw := receiptFixture(t, 0)
			id, err := s.Record(ctx, raw)
			if err != nil {
				t.Fatal(err)
			}
			committed := s.Stats().Bytes
			s.Close()
			path := filepath.Join(root, "receipts.log")
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			changed := append([]byte(nil), original...)
			switch kind {
			case "tail":
				changed = append(changed, []byte("incomplete-unacknowledged-frame")...)
			case "checksum":
				changed[6] ^= 0xff
			case "short":
				changed = changed[:len(changed)-1]
			case "head-missing":
				if err = os.Remove(filepath.Join(root, "head.json")); err != nil {
					t.Fatal(err)
				}
			}
			if err = os.WriteFile(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
			again, err := OpenStore(ctx, root, storeLimits())
			if kind == "tail" {
				if err != nil {
					t.Fatal(err)
				}
				defer again.Close()
				if again.Stats().Bytes != committed || again.Stats().RecoveredTailBytes == 0 {
					t.Fatal("tail not explicitly recovered", again.Stats())
				}
				retained, err := os.ReadFile(filepath.Join(root, "uncommitted-"+hash(changed[len(original):])+".bin"))
				if err != nil || !bytes.Equal(retained, changed[len(original):]) {
					t.Fatal("uncommitted bytes discarded", err)
				}
				got, err := again.Read(ctx, id)
				if err != nil || !bytes.Equal(got, raw) {
					t.Fatal("valid prefix changed", err)
				}
			} else {
				if err == nil {
					again.Close()
					t.Fatal("committed corruption admitted")
				}
				actual, _ := os.ReadFile(path)
				if !bytes.Equal(actual, changed) {
					t.Fatal("corrupt committed bytes modified")
				}
			}
		})
	}
}

func TestVolumeStoreReceiptFailureStopsActualAdapterAndRecovers(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	s := storeFixture(t, root)
	s.fault = func(stage string) error {
		if stage == "before-head" {
			return errors.New("synthetic head persistence failure")
		}
		return nil
	}
	a := setup(t, &fixtureSource{bars: bars()}, baseMetadata(t), s.Record)
	if got, err := fetch(a); err == nil || got != nil {
		t.Fatal("uncommitted receipt released candles", got, err)
	}
	if _, err := s.Record(ctx, receiptFixture(t, 1)); err == nil {
		t.Fatal("uncertain writer resumed automatically")
	}
	s.Close()
	again := storeFixture(t, root)
	if again.Stats().Records != 0 || again.Stats().RecoveredTailBytes == 0 {
		t.Fatal("unacknowledged observation promoted", again.Stats())
	}
	a = setup(t, &fixtureSource{bars: bars()}, baseMetadata(t), again.Record)
	batch, err := a.ReadBatch(ctx, "A", 1, at, at.Add(2*time.Minute))
	if err != nil || len(batch.Candles) != 2 {
		t.Fatal(batch, err)
	}
	raw, err := again.Read(ctx, batch.ReceiptID)
	if err != nil {
		t.Fatal(err)
	}
	var r Receipt
	json.Unmarshal(raw, &r)
	if !reflect.DeepEqual(r.Canonical, batch.Candles) || r.Original[0].VolumeUnit != moex.VolumeLots {
		t.Fatal("stored source units or batch binding lost")
	}
}

func TestVolumeStoreBudgetsLocksCancellationAndLayout(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	limits := storeLimits()
	limits.MaxRecords = 1
	limits.CacheBytes = 100
	s, err := OpenStore(ctx, root, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if another, err := OpenStore(ctx, root, limits); err == nil {
		another.Close()
		t.Fatal("two writers admitted")
	}
	if _, err = s.Record(ctx, receiptFixture(t, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Record(ctx, receiptFixture(t, 1)); !errors.Is(err, ErrStoreCapacity) || s.Stats().Records != 1 {
		t.Fatal("record budget bypassed")
	}
	if s.Stats().CacheBytes != 0 {
		t.Fatal("cache budget bypassed")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.Record(cancelled, receiptFixture(t, 2)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	s.Close()
	if err = os.WriteFile(filepath.Join(root, "foreign.txt"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if another, err := OpenStore(ctx, root, storeLimits()); err == nil {
		another.Close()
		t.Fatal("foreign storage layout accepted")
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err = os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if another, err := OpenStore(ctx, alias, storeLimits()); err == nil {
		another.Close()
		t.Fatal("linked store accepted")
	}
}

func TestVolumeStoreReopensFullJournalWithMoreRecordCapacity(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	limits := storeLimits()
	limits.MaxRecords = 1
	store, err := OpenStore(ctx, root, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	first := receiptFixture(t, 0)
	id, err := store.Record(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Record(ctx, receiptFixture(t, 1)); !errors.Is(err, ErrStoreCapacity) {
		t.Fatalf("expected capacity refusal, got %v", err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	limits.MaxRecords = 2
	reopened, err := OpenStore(ctx, root, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err = reopened.Record(ctx, receiptFixture(t, 1)); err != nil {
		t.Fatal(err)
	}
	stored, err := reopened.Read(ctx, id)
	if err != nil || !bytes.Equal(stored, first) || reopened.Stats().Records != 2 {
		t.Fatalf("capacity recovery lost committed history: %v", err)
	}
}

func TestVolumeStoreCancellingAfterAppendKeepsTheNextQuoteWorking(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	s, err := OpenStore(ctx, root, storeLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Record(ctx, receiptFixture(t, 0)); err != nil {
		t.Fatal(err)
	}
	expired := receiptFixture(t, 1)
	deadline, cancel := context.WithCancel(ctx)
	defer cancel()
	s.fault = func(stage string) error {
		if stage == "before-head" {
			cancel()
		}
		return nil
	}
	if id, err := s.Record(deadline, expired); id != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("expired quote received a receipt: %s, %v", id, err)
	}
	s.fault = nil
	if id, err := s.Record(ctx, expired); err != nil || id != hash(expired) || s.Stats().Records != 2 {
		t.Fatalf("retry did not find the durable receipt: %s, %v, %+v", id, err, s.Stats())
	}
	if _, err := s.Record(ctx, receiptFixture(t, 2)); err != nil || s.Stats().Records != 3 {
		t.Fatalf("next quote could not append: %v, %+v", err, s.Stats())
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	resumed, err := OpenStore(ctx, root, storeLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()
	if resumed.Stats().Records != 3 {
		t.Fatalf("restart lost a receipt: %+v", resumed.Stats())
	}
	if got, err := resumed.Read(ctx, hash(expired)); err != nil || !bytes.Equal(got, expired) {
		t.Fatalf("restart could not verify the committed observation: %v", err)
	}
}

func TestVolumeStoreConcurrentOwnedReceipts(t *testing.T) {
	s := storeFixture(t, filepath.Join(t.TempDir(), "store"))
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		raw := receiptFixture(t, i)
		wg.Add(1)
		go func(raw []byte) {
			defer wg.Done()
			id, err := s.Record(context.Background(), raw)
			if err != nil {
				t.Error(err)
				return
			}
			got, err := s.Read(context.Background(), id)
			if err != nil || !bytes.Equal(got, raw) {
				t.Error("concurrent receipt mismatch", err)
			}
		}(raw)
	}
	wg.Wait()
	if s.Stats().Records != 16 {
		t.Fatal(s.Stats())
	}
}

func TestVolumeStorePatchPreservesNilEmptyRevisionAndRollingWindow(t *testing.T) {
	base := bars()
	extended := append(append([]moex.Candle(nil), base...), base[1])
	extended[2].Begin = extended[2].Begin.Add(time.Minute)
	revised := append([]moex.Candle(nil), base...)
	revised[1].Volume++
	for _, next := range [][]moex.Candle{nil, {}, base, base[1:], extended, revised} {
		got, err := applyPatch(base, makePatch(base, next))
		if err != nil || !reflect.DeepEqual(got, next) {
			t.Fatal("patch changed original observation", next, got, err)
		}
	}
	if _, err := applyPatch(base, candlePatch{Drop: -1}); err == nil {
		t.Fatal("invalid patch accepted")
	}
}

// Full-size evidence is explicit and finite; ordinary unit runs do not repeat
// thousands of fsyncs. The driver supplies the output path once per attempt.
func TestVolumeStoreResourceEvidence(t *testing.T) {
	destination := os.Getenv("TRADERTIP_VOLUME_STORE_RESOURCE_REPORT")
	if destination == "" {
		t.Skip("explicit isolated storage capacity evidence only")
	}
	ctx := context.Background()
	limits := StoreLimits{MaxBytes: 256 << 20, MaxRecords: 10000, CacheBytes: 64 << 20}
	s, err := OpenStore(ctx, filepath.Join(t.TempDir(), "store"), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const symbols = 112
	const polls = 8
	const rows = 256
	started := time.Now()
	fullBytes := int64(0)
	saved := map[string][]byte{}
	for poll := 0; poll < polls; poll++ {
		for symbol := 0; symbol < symbols; symbol++ {
			for _, minutes := range []int{1, 5} {
				ticker := fmt.Sprintf("A%d", symbol)
				input := make([]moex.Candle, rows)
				for i := range input {
					absolute := i + poll
					noise := float64((uint64(symbol+1)*uint64(absolute+7)*2654435761)%1000) / 1e6
					price := 100 + float64(symbol) + float64(absolute)/100 + noise
					if poll == polls-1 && i == 17 {
						price += .003
					}
					input[i] = moex.Candle{Begin: at.Add(time.Duration(absolute*minutes) * time.Minute), Open: price, High: price + .02, Low: price - .02, Close: price + .001, Volume: 100 + absolute, VolumeUnit: moex.VolumeLots}
				}
				// Prices change by bar; overlapping observations stay identical until
				// one explicit last-poll revision exercises a literal remainder.
				metaRaw, _ := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: ticker, Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-2 * time.Hour), EffectiveFrom: at.Add(-time.Hour), EffectiveUntil: at.AddDate(0, 0, 5)})
				meta, err := marketmeta.Declared(metaRaw, at.Add(-time.Hour))
				if err != nil {
					t.Fatal(err)
				}
				canonical, audit, err := marketmeta.NormalizeVolumes(ticker, minutes, input, []*marketmeta.Snapshot{meta})
				if err != nil {
					t.Fatal(err)
				}
				r := Receipt{Schema: Schema, Scope: "declared_sandbox_conversion_not_source_or_trading_approval", CodeID: strings.Repeat("c", 64), PolicyID: hash([]byte(meta.Info().ID)), Environment: "SANDBOX", Status: "NORMALIZED", Ticker: ticker, IntervalMinutes: minutes, From: input[0].Begin, Through: input[len(input)-1].Begin.Add(time.Duration(minutes) * time.Minute), RequestedAt: at.AddDate(0, 0, 4).Add(time.Duration(poll)), ReceivedAt: at.AddDate(0, 0, 4).Add(time.Duration(poll) + time.Second), Original: input, Canonical: canonical, Metadata: []json.RawMessage{meta.Artifact()}, Normalization: &audit}
				raw, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				literal := storedReceipt{Schema: journalSchema, ID: hash(raw), BaseOffset: -1, Header: r, Original: makePatch(nil, input), Canonical: makePatch(nil, canonical)}
				literal.Header.Original = nil
				literal.Header.Canonical = nil
				compressed, err := encodeStored(literal)
				if err != nil {
					t.Fatal(err)
				}
				fullBytes += int64(len(compressed) + 36)
				id, err := s.Record(ctx, raw)
				if err != nil {
					t.Fatal(err)
				}
				if symbol == 0 && minutes == 1 {
					saved[id] = raw
				}
			}
		}
	}
	for id, expected := range saved {
		got, err := s.Read(ctx, id)
		if err != nil || !bytes.Equal(got, expected) {
			t.Fatal("resource-run replay failed", err)
		}
	}
	stats := s.Stats()
	if stats.Records != symbols*polls*2 || stats.CacheBytes > limits.CacheBytes || stats.RetainedBytes > limits.MaxBytes {
		t.Fatal(stats)
	}
	if stats.Bytes >= fullBytes {
		t.Fatal("delta journal does not improve this overlapping-window workload", stats.Bytes, fullBytes)
	}
	report := struct {
		Schema                                        string
		Symbols, Intervals, Polls, Rows               int
		Records                                       int64
		Seconds                                       float64
		Stored, LiteralCompressedBaseline, CacheBytes int64
		Scope                                         string
	}{"sandbox-volume-storage-resource-v1", symbols, 2, polls, rows, stats.Records, time.Since(started).Seconds(), stats.RetainedBytes, fullBytes, stats.CacheBytes, "nonconstant synthetic software workload; 112 is a declared test size, not a verified runtime watchlist; no return/alpha or duration extrapolation"}
	raw, _ := json.MarshalIndent(report, "", "  ")
	if err = os.WriteFile(destination, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}
