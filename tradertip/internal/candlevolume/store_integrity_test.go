package candlevolume

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestVolumeStoreActiveJournalMutationCannotBeAcknowledged(t *testing.T) {
	for _, kind := range []string{"head", "replaced-log", "extra-tail"} {
		t.Run(kind, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "store")
			s := storeFixture(t, root)
			if _, err := s.Record(context.Background(), receiptFixture(t, 0)); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "receipts.log")
			switch kind {
			case "head":
				if err := os.WriteFile(filepath.Join(root, "head.json"), []byte("unexpected modified head"), 0600); err != nil {
					t.Fatal(err)
				}
			case "replaced-log":
				if err := os.Rename(path, filepath.Join(t.TempDir(), "retained-original.log")); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "extra-tail":
				file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
				if err != nil {
					t.Fatal(err)
				}
				file.Write([]byte("unexpected tail"))
				file.Close()
			}
			beforeLog, _ := os.ReadFile(path)
			beforeHead, _ := os.ReadFile(filepath.Join(root, "head.json"))
			if id, err := s.Record(context.Background(), receiptFixture(t, 1)); err == nil || id != "" {
				t.Fatal("changed active journal acknowledged", kind, id, err)
			}
			afterLog, _ := os.ReadFile(path)
			afterHead, _ := os.ReadFile(filepath.Join(root, "head.json"))
			if !bytes.Equal(beforeLog, afterLog) || !bytes.Equal(beforeHead, afterHead) {
				t.Fatal("unexpected external state overwritten", kind)
			}
		})
	}
}

func TestVolumeStoreForeignDirectoryPreflightDoesNotCreateFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "foreign")
	os.MkdirAll(root, 0700)
	path := filepath.Join(root, "portfolio.json")
	original := []byte(`{"synthetic":"preserve"}`)
	os.WriteFile(path, original, 0600)
	if store, err := OpenStore(context.Background(), root, storeLimits()); err == nil {
		store.Close()
		t.Fatal("foreign directory accepted")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != "portfolio.json" {
		t.Fatal("rejected directory seeded with journal files", entries, err)
	}
	actual, _ := os.ReadFile(path)
	if !bytes.Equal(actual, original) {
		t.Fatal("foreign data changed")
	}
}
