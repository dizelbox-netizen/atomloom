package aistrat

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAccuracySafetyRejectsNullAndInvalidFiles(t *testing.T) {
	for name, raw := range map[string]string{
		"null": "null", "entry_null": `{"SBER":null}`, "negative": `{"SBER":{"hits":-1,"total":20}}`,
		"hits_above_total": `{"SBER":{"hits":21,"total":20}}`, "missing_field": `{"SBER":{"total":20}}`,
		"unknown_field": `{"SBER":{"hits":1,"total":20,"unverified":true}}`,
		"duplicate":     `{"SBER":{"hits":1,"hits":20,"total":20}}`,
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "accuracy.json")
			if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			store := NewTickerAccuracyStore(p)
			if err := store.Load(); err == nil {
				t.Fatal("invalid accuracy file was accepted")
			}
		})
	}
}

func TestAccuracySafetyNullLoadCannotPanicMerge(t *testing.T) {
	p := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.WriteFile(p, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	store := NewTickerAccuracyStore(p)
	_ = store.Load()
	var panicValue any
	func() {
		defer func() { panicValue = recover() }()
		store.Merge(map[string]TickerAccStat{"SBER": {Hits: 1, Total: 1}}, .7)
	}()
	if panicValue != nil {
		t.Fatalf("null accuracy load caused Merge panic: %v", panicValue)
	}
}

func TestAccuracySafetyFailedLoadCannotOverwriteOriginal(t *testing.T) {
	p := filepath.Join(t.TempDir(), "accuracy.json")
	original := []byte("{damaged")
	if err := os.WriteFile(p, original, 0600); err != nil {
		t.Fatal(err)
	}
	store := NewTickerAccuracyStore(p)
	if err := store.Load(); err == nil {
		t.Fatal("invalid control")
	}
	if err := store.Save(); err == nil {
		t.Fatal("Save erased a failed-load accuracy file")
	}
	after, err := os.ReadFile(p)
	if err != nil || string(after) != string(original) {
		t.Fatal("failed accuracy evidence was changed", err)
	}
}
