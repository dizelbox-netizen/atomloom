package aistrat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOfflineSnapshotCheckpointAndReceiptReuseVerifiedCopy(t *testing.T) {
	cfg, raw, receipt := snapshotReceiptFixture(t)
	id, err := saveResearchReceipt(cfg, receipt)
	if err != nil {
		t.Fatal(err)
	}
	document, err := os.ReadFile(researchInputObject(cfg, id))
	if err != nil {
		t.Fatal(err)
	}
	limits := DefaultWorkLimits()
	limits.MaxInputBytes = int64(len(raw) + len(document))
	ctx, cancel, work, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	ctx = withResearchCapture(ctx, newResearchCapture(cfg))
	if err := verifyResearchCheckpointInputsContext(ctx, cfg, receipt, id); err != nil {
		t.Fatalf("SRI1 identical checkpoint/receipt verification: usage=%+v err=%v", work.snapshot(), err)
	}
	if err := verifyResearchReceipt(ctx, cfg, id); err != nil {
		t.Fatal("validated exact receipt not acknowledged", err)
	}
	if work.snapshot().Bytes != int64(len(raw)+len(document)) {
		t.Fatal("repeated verification performed redundant I/O", work.snapshot())
	}
	// A new workflow must read the bytes again, even at the same length.
	path := researchInputObject(cfg, receipt.Entries[0].Versions[0].SHA256)
	damaged := append([]byte(nil), raw...)
	damaged[len(damaged)-3] = 'y'
	if err := os.WriteFile(path, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	fresh, release, _, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	fresh = withResearchCapture(fresh, newResearchCapture(cfg))
	if err := verifyResearchCopiesContext(fresh, cfg, receipt); err == nil {
		t.Fatal("new workflow trusted a corrupted old copy")
	}
}

func TestOfflineSnapshotInputReadsExactBytesOnceAndRejectsDamage(t *testing.T) {
	cfg, raw, _ := snapshotReceiptFixture(t)
	for call := 0; call < 2; call++ {
		limits := DefaultWorkLimits()
		limits.MaxInputBytes = int64(2 * len(raw))
		ctx, cancel, work, err := newWorkContext(context.Background(), limits)
		if err != nil {
			t.Fatal(err)
		}
		ctx = withResearchCapture(ctx, newResearchCapture(cfg))
		got, err := offlineInputContext(ctx, cfg, raw)
		cancel()
		if err != nil || !reflect.DeepEqual(got, raw) {
			t.Fatal("first/existing snapshot differs", call, err)
		}
		receipt := researchCapture(ctx).snapshot()
		path := "models/research-snapshots/" + trainingHash(raw) + ".json"
		found := false
		for _, entry := range receipt.Entries {
			if entry.Path == path {
				version := entry.Versions[len(entry.Versions)-1]
				if version.SHA256 != trainingHash(raw) || version.Bytes != len(raw) || version.Reads != 1 {
					t.Fatal("snapshot read receipt differs", entry)
				}
				found = true
			}
		}
		if !found || !receipt.Complete || work.snapshot().Bytes != int64(2*len(raw)) {
			t.Fatal("snapshot read/copy accounting differs", receipt, work.snapshot())
		}
	}
	path := filepath.Join(cfg.BaseDir(), "models", "research-snapshots", trainingHash(raw)+".json")
	damaged := append([]byte(nil), raw...)
	damaged[len(damaged)-3] = 'y'
	if err := os.WriteFile(path, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := offlineInputContext(context.Background(), cfg, raw); err == nil {
		t.Fatal("existing damaged snapshot overwritten or reused")
	}
	got, err := os.ReadFile(path)
	if err != nil || !reflect.DeepEqual(got, damaged) {
		t.Fatal("rejected snapshot evidence changed", err)
	}
}

func TestOfflineSnapshotIndependentVerificationReadsChangedBytesInSameCapture(t *testing.T) {
	cfg, raw, receipt := snapshotReceiptFixture(t)
	ctx := withResearchCapture(context.Background(), newResearchCapture(cfg))
	if err := verifyResearchCopiesContext(ctx, cfg, receipt); err != nil {
		t.Fatal(err)
	}
	path := researchInputObject(cfg, receipt.Entries[0].Versions[0].SHA256)
	raw[len(raw)-3] = 'y'
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyResearchCopiesContext(ctx, cfg, receipt); err == nil {
		t.Fatal("same-capture path/length cache hid modified evidence")
	}
}

func TestOfflineSnapshotCheckpointReceiptRejectsMissingChangedAndCanceled(t *testing.T) {
	for _, kind := range []string{"missing_receipt", "changed_receipt", "changed_prefix", "corrupt_object", "canceled", "budget"} {
		t.Run(kind, func(t *testing.T) {
			cfg, _, prefix := snapshotReceiptFixture(t)
			id, err := saveResearchReceipt(cfg, prefix)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel, _, err := newWorkContext(context.Background(), DefaultWorkLimits())
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			ctx = withResearchCapture(ctx, newResearchCapture(cfg))
			switch kind {
			case "missing_receipt":
				err = os.Remove(researchInputObject(cfg, id))
			case "changed_receipt":
				err = os.WriteFile(researchInputObject(cfg, id), []byte("{}"), 0600)
			case "changed_prefix":
				prefix.Entries[0].Versions[0].Bytes++
			case "corrupt_object":
				err = os.WriteFile(researchInputObject(cfg, prefix.Entries[0].Versions[0].SHA256), []byte("corrupt"), 0600)
			case "canceled":
				cancel()
			case "budget":
				w := workState(ctx)
				err = workSpend(ctx, "", w.limits.MaxInputBytes, 0)
			}
			if err != nil {
				t.Fatal(err)
			}
			err = verifyResearchCheckpointInputsContext(ctx, cfg, prefix, id)
			if err == nil || kind == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatal("invalid evidence admitted", err)
			}
			capture := researchCapture(ctx)
			if len(capture.verified) != 0 {
				t.Fatal("refusal acknowledged an unverified receipt")
			}
		})
	}
}
