package candlevolume

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVolumeStoreSharesMetadataAcrossStreamsAndRestart(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	s := storeFixture(t, root)
	first := receiptFixture(t, 0)
	var r Receipt
	if err := json.Unmarshal(first, &r); err != nil {
		t.Fatal(err)
	}
	metadata, err := json.Marshal(r.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	record := func(raw []byte) {
		t.Helper()
		id, err := s.Record(ctx, raw)
		if err != nil || id != hash(raw) {
			t.Fatalf("record receipt: %s, %v", id, err)
		}
	}
	record(first)
	r.Ticker = "B"
	second, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	record(second)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = storeFixture(t, root)
	third := receiptFixture(t, 1)
	record(third)
	names, err := filepath.Glob(filepath.Join(root, "metadata-*.json"))
	if err != nil || len(names) != 1 || names[0] != s.metadataPath(hash(metadata)) {
		t.Fatalf("expected one shared metadata object, got %v, %v", names, err)
	}
	object, err := os.ReadFile(names[0])
	if err != nil || !bytes.Equal(object, metadata) || s.Stats().RetainedBytes < s.Stats().Bytes+int64(len(metadata)) {
		t.Fatalf("metadata bytes or accounting differ: %v", err)
	}
	for _, raw := range [][]byte{first, second, third} {
		got, err := s.Read(ctx, hash(raw))
		if err != nil || !bytes.Equal(raw, got) {
			t.Fatalf("receipt replay differs: %v", err)
		}
	}
}

func TestVolumeStoreReadsLegacyInlineAndReusedMetadata(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	s := storeFixture(t, root)
	rawFirst, rawSecond := receiptFixture(t, 0), receiptFixture(t, 1)
	var first, second Receipt
	if err := storeJSON(rawFirst, &first); err != nil {
		t.Fatal(err)
	}
	if err := storeJSON(rawSecond, &second); err != nil {
		t.Fatal(err)
	}
	literal := storedReceipt{Schema: journalSchema, ID: hash(rawFirst), BaseOffset: -1, Header: first,
		Original: makePatch(nil, first.Original), Canonical: makePatch(nil, first.Canonical)}
	delta := storedReceipt{Schema: journalSchema, ID: hash(rawSecond), BaseID: literal.ID, Depth: 1, ReuseMetadata: true, Header: second,
		Original: makePatch(first.Original, second.Original), Canonical: makePatch(first.Canonical, second.Canonical)}
	literal.Header.Original, literal.Header.Canonical = nil, nil
	delta.Header.Original, delta.Header.Canonical, delta.Header.Metadata = nil, nil, nil
	head := s.head
	for _, doc := range []storedReceipt{literal, delta} {
		payload, err := encodeStored(doc)
		if err != nil {
			t.Fatal(err)
		}
		frame := binary.BigEndian.AppendUint32(nil, uint32(len(payload)))
		frame = append(frame, payload...)
		digest := sha256.Sum256(payload)
		frame = append(frame, digest[:]...)
		if _, err := s.file.WriteAt(frame, head.Offset); err != nil {
			t.Fatal(err)
		}
		head.Offset += int64(len(frame))
		head.Records++
		head.Chain = frameChain(head.Chain, payload)
	}
	if err := s.writeHead(head); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = storeFixture(t, root)
	next := receiptFixture(t, 2)
	if _, err := s.Record(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = storeFixture(t, root)
	for _, raw := range [][]byte{rawFirst, rawSecond, next} {
		got, err := s.Read(ctx, hash(raw))
		if err != nil || !bytes.Equal(raw, got) {
			t.Fatalf("mixed journal replay differs: %v", err)
		}
	}
}

func TestVolumeStoreRefusesMissingOrCorruptReferencedMetadata(t *testing.T) {
	ctx := context.Background()
	for _, mutate := range []string{"missing", "corrupt"} {
		t.Run(mutate, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "store")
			s := storeFixture(t, root)
			raw := receiptFixture(t, 0)
			id, err := s.Record(ctx, raw)
			if err != nil {
				t.Fatal(err)
			}
			names, err := filepath.Glob(filepath.Join(root, "metadata-*.json"))
			if err != nil || len(names) != 1 {
				t.Fatalf("expected one metadata object, got %v, %v", names, err)
			}
			path := names[0]
			if mutate == "missing" {
				err = os.Remove(path)
			} else {
				err = os.WriteFile(path, []byte("[]"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Read(ctx, id); err == nil {
				t.Fatal("read accepted a damaged referenced object")
			}
			if _, err := s.Record(ctx, raw); err == nil {
				t.Fatal("idempotent write accepted a damaged referenced object")
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if reopened, err := OpenStore(ctx, root, storeLimits()); err == nil {
				reopened.Close()
				t.Fatal("reopen accepted a damaged referenced object")
			}
		})
	}
}

func TestVolumeStoreKeepsUnreferencedMetadataAfterFailedFrame(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	s := storeFixture(t, root)
	raw := receiptFixture(t, 0)
	stopped := errors.New("stop after object publication")
	s.fault = func(stage string) error {
		if stage == "after-metadata" {
			return stopped
		}
		return nil
	}
	if _, err := s.Record(ctx, raw); !errors.Is(err, stopped) || s.Stats().Records != 0 {
		t.Fatalf("publication unexpectedly acknowledged: %v", err)
	}
	before := s.Stats()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = storeFixture(t, root)
	if after := s.Stats(); after.RetainedBytes != before.RetainedBytes || after.Records != 0 {
		t.Fatalf("recovery changed unreferenced evidence: %+v -> %+v", before, after)
	}
	if id, err := s.Record(ctx, raw); err != nil || id != hash(raw) || s.Stats().Records != 1 {
		t.Fatalf("retry failed: %s, %v", id, err)
	}
}

func TestVolumeStoreIncludesMetadataInRetainedByteBudget(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "store")
	limits := storeLimits()
	limits.MaxBytes = 9 << 10
	s, err := OpenStore(ctx, root, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var r Receipt
	if err := storeJSON(receiptFixture(t, 0), &r); err != nil {
		t.Fatal(err)
	}
	r.Metadata = []json.RawMessage{json.RawMessage(`"` + strings.Repeat("x", 10<<10) + `"`)}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	before := s.Stats()
	if _, err := s.Record(ctx, raw); err == nil || s.Stats() != before {
		t.Fatalf("object bypassed capacity or changed accounting: %v", err)
	}
	names, err := filepath.Glob(filepath.Join(root, "metadata-*.json"))
	if err != nil || len(names) != 0 {
		t.Fatalf("rejected object was published: %v, %v", names, err)
	}
}
